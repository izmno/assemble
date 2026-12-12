// Package items stores board items and reads each creator's current name
// from the accounts service.
package items

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/Izmno/assemble/pkg/item" // pragma: allowlist secret
)

// MaxList is the most items a list returns. Newest items are kept.
const MaxList = 200

// ErrNotFound means the creator does not exist.
var ErrNotFound = errors.New("not found")

// Item is a board entry with the creator's display name at read time.
// CreatedBy is empty when the creator no longer exists in accounts.
type Item struct {
	ID          string
	Title       string
	Description *string
	Source      *string
	CreatedBy   string
	CreatedAt   time.Time
}

// Record is a stored row. It keeps the creator's accounts user id, not the
// display name.
type Record struct {
	ID          string
	Title       string
	Description *string
	Source      *string
	UserID      string
	CreatedAt   time.Time
}

// Store is the persistence used by Service.
type Store interface {
	Insert(ctx context.Context, rec Record) error
	// List returns the newest records, at most MaxList, newest first.
	// Records that share CreatedAt are in reverse insertion order.
	List(ctx context.Context) ([]Record, error)
}

// Users resolves accounts user ids to current display names. An id that
// does not name a user is absent from the map. The board owns no user data:
// names come from the accounts API (ADR 0001).
type Users interface {
	DisplayNames(ctx context.Context, ids []string) (map[string]string, error)
}

// Service creates and lists items.
type Service struct {
	store Store
	users Users
	now   func() time.Time
	ids   func() string
}

// New returns a service that reads the current time and mints UUIDs.
func New(store Store, users Users) *Service {
	return &Service{
		store: store,
		users: users,
		now:   func() time.Time { return time.Now().UTC() },
		ids:   uuid.NewString,
	}
}

// SetClock overrides the clock used for createdAt. Tests use it to pin time.
func (s *Service) SetClock(now func() time.Time) {
	if now != nil {
		s.now = now
	}
}

// Create validates the fields, checks with accounts that userID exists,
// stores the item, and returns it with the creator's current display name.
// An unknown user is ErrNotFound.
func (s *Service) Create(ctx context.Context, userID string, in item.Input) (Item, error) {
	if userID == "" {
		return Item{}, &item.Invalid{Message: "user is required"}
	}
	norm, err := item.Normalize(in)
	if err != nil {
		return Item{}, err
	}
	names, err := s.users.DisplayNames(ctx, []string{userID})
	if err != nil {
		return Item{}, err
	}
	name, ok := names[userID]
	if !ok {
		return Item{}, ErrNotFound
	}
	rec := Record{
		ID:          s.ids(),
		Title:       norm.Title,
		Description: norm.Description,
		Source:      norm.Source,
		UserID:      userID,
		CreatedAt:   s.now().UTC().Truncate(time.Microsecond),
	}
	if err := s.store.Insert(ctx, rec); err != nil {
		return Item{}, err
	}
	return toItem(rec, name), nil
}

// List returns the newest items, at most MaxList, newest first.
// Items that share createdAt stay in reverse insertion order.
func (s *Service) List(ctx context.Context) ([]Item, error) {
	recs, err := s.store.List(ctx)
	if err != nil {
		return nil, err
	}
	if len(recs) > MaxList {
		recs = recs[:MaxList]
	}
	out := make([]Item, 0, len(recs))
	if len(recs) == 0 {
		return out, nil
	}
	seen := make(map[string]struct{}, len(recs))
	var creators []string
	for _, rec := range recs {
		if _, ok := seen[rec.UserID]; !ok {
			seen[rec.UserID] = struct{}{}
			creators = append(creators, rec.UserID)
		}
	}
	names, err := s.users.DisplayNames(ctx, creators)
	if err != nil {
		return nil, err
	}
	for _, rec := range recs {
		out = append(out, toItem(rec, names[rec.UserID]))
	}
	return out, nil
}

func toItem(rec Record, name string) Item {
	return Item{
		ID:          rec.ID,
		Title:       rec.Title,
		Description: rec.Description,
		Source:      rec.Source,
		CreatedBy:   name,
		CreatedAt:   rec.CreatedAt,
	}
}
