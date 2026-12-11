// Package items stores board items and reads each creator's current name.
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

// ErrNotFound means the creator or the item does not exist.
var ErrNotFound = errors.New("not found")

// Item is a board entry with the creator's display name at read time.
type Item struct {
	ID          string
	Title       string
	Description *string
	Source      *string
	CreatedBy   string
	CreatedAt   time.Time
}

// Record is a row to insert. CreatedBy on Item is not part of the row.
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
	Get(ctx context.Context, id string) (Item, error)
	List(ctx context.Context) ([]Item, error)
}

// Service creates and lists items.
type Service struct {
	store Store
	now   func() time.Time
	ids   func() string
}

// New returns a service that reads the current time and mints UUIDs.
func New(store Store) *Service {
	return &Service{
		store: store,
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

// Create validates the fields, stores the item for userID, and returns it
// with the creator's current display name.
func (s *Service) Create(ctx context.Context, userID string, in item.Input) (Item, error) {
	if userID == "" {
		return Item{}, &item.Invalid{Message: "user is required"}
	}
	norm, err := item.Normalize(in)
	if err != nil {
		return Item{}, err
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
	return s.store.Get(ctx, rec.ID)
}

// List returns the newest items, at most MaxList, newest first.
// Items that share createdAt stay in reverse insertion order.
func (s *Service) List(ctx context.Context) ([]Item, error) {
	items, err := s.store.List(ctx)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []Item{}
	}
	if len(items) > MaxList {
		items = items[:MaxList]
	}
	return items, nil
}
