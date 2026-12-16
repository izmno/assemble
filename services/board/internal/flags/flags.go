// Package flags keeps notices on items. A flag never blocks a claim, a
// submit, or a review. The only kind is upstream_changed: an item this one
// depends on, directly or through a chain of depends_on links, got a new
// version at the same station or was sent back. An item holds at most one
// such flag per source item.
package flags

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	// KindUpstreamChanged means an item this one depends on changed.
	KindUpstreamChanged = "upstream_changed"
	// ReasonNewVersion means the source got version 2 or later at a station.
	ReasonNewVersion = "new_version"
	// ReasonSentBack means the source was sent back to an earlier station.
	ReasonSentBack = "sent_back"
)

var (
	// ErrItemNotFound means the item does not exist.
	ErrItemNotFound = errors.New("item not found")
	// ErrNotFound means the item has no flag with that id.
	ErrNotFound = errors.New("flag not found")
	// ErrUnknownUser means accounts has no user with that id.
	ErrUnknownUser = errors.New("unknown user")
	// ErrNoUser means the user id is blank.
	ErrNoUser = errors.New("user is required")
)

// Flag is one notice on ItemID.
type Flag struct {
	ID, ItemID, Kind, Message, SourceItemID, Reason string
	At                                              time.Time
}

// Store is the persistence used by Service.
type Store interface {
	// ForItems returns the flags of each named item, oldest first. An item
	// without flags is absent.
	ForItems(ctx context.Context, ids []string) (map[string][]Flag, error)
	// Clear locks the item, deletes the flag, and posts "Cleared: " and its
	// message as a human comment by userID at the item's station, or the
	// Inbox, with one item.changed entry. A missing item is
	// ErrItemNotFound. A flag that is missing or on another item is ErrNotFound.
	Clear(ctx context.Context, itemID, flagID, userID, messageID string, at time.Time) error
}

// Users resolves accounts user ids. An id that is not a user is absent.
type Users interface {
	DisplayNames(ctx context.Context, ids []string) (map[string]string, error)
}

// Service reads and clears flags.
type Service struct {
	store Store
	users Users
	now   func() time.Time
}

// New returns a service that reads the current time.
func New(store Store, users Users) *Service {
	return &Service{store: store, users: users, now: func() time.Time { return time.Now().UTC() }}
}

// ForItems returns the flags of each item, oldest first, with an empty
// list for an item that has none.
func (s *Service) ForItems(ctx context.Context, ids []string) (map[string][]Flag, error) {
	found, err := s.store.ForItems(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[string][]Flag, len(ids))
	for _, id := range ids {
		out[id] = append([]Flag{}, found[id]...)
	}
	return out, nil
}

// Clear removes one flag and posts a comment by userID. A blank user is
// ErrNoUser and an unknown one is ErrUnknownUser.
func (s *Service) Clear(ctx context.Context, itemID, flagID, userID string) error {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return ErrNoUser
	}
	names, err := s.users.DisplayNames(ctx, []string{userID})
	if err != nil {
		return err
	}
	if _, ok := names[userID]; !ok {
		return ErrUnknownUser
	}
	return s.store.Clear(ctx, itemID, flagID, userID, uuid.NewString(), s.now().UTC().Truncate(time.Microsecond))
}
