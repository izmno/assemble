package items

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Izmno/assemble/pkg/item" // pragma: allowlist secret
)

// Reject records the current status, sets status to rejected, and posts the
// reason as a human comment in the current conversation. The station stays.
// Any claim is released. An unknown user is ErrNotFound. An unknown item is
// ErrItemNotFound. An item that is already rejected is ErrAlreadyRejected.
// A missing or too long reason is *item.Invalid and changes nothing.
func (s *Service) Reject(ctx context.Context, id, userID, reason string) (Item, error) {
	userID, reason, err := rejectFields(userID, reason)
	if err != nil {
		return Item{}, err
	}
	cur, names, err := s.actor(ctx, id, userID)
	if err != nil {
		return Item{}, err
	}
	at := s.now().UTC().Truncate(time.Microsecond)
	rec, err := s.store.Reject(ctx, id, Note{
		ID: s.ids(), UserID: userID, Body: "Rejected: " + reason, At: at,
	})
	if err != nil {
		return Item{}, err
	}
	return toItem(rec, names[cur.UserID]), nil
}

// Reopen restores the status recorded by Reject and clears rejectedAt.
// The station stays. An unknown user is ErrNotFound. An unknown item is
// ErrItemNotFound. An item that is not rejected is ErrNotRejected.
func (s *Service) Reopen(ctx context.Context, id, userID string) (Item, error) {
	userID, err := actingUser(userID)
	if err != nil {
		return Item{}, err
	}
	cur, names, err := s.actor(ctx, id, userID)
	if err != nil {
		return Item{}, err
	}
	at := s.now().UTC().Truncate(time.Microsecond)
	rec, err := s.store.Reopen(ctx, id, at)
	if err != nil {
		return Item{}, err
	}
	return toItem(rec, names[cur.UserID]), nil
}

// Delete removes an item that has no artifact version, decision, or
// inspection, together with its messages, claims, and links. An unknown
// user is ErrNotFound. An unknown item is ErrItemNotFound. History is
// ErrHasHistory and removes nothing.
func (s *Service) Delete(ctx context.Context, id, userID string) error {
	userID, err := actingUser(userID)
	if err != nil {
		return err
	}
	if _, _, err := s.actor(ctx, id, userID); err != nil {
		return err
	}
	return s.store.Delete(ctx, id, s.now().UTC().Truncate(time.Microsecond))
}

// actor checks that the item and the user exist. The item is read before the
// write so an unknown item is reported even when the later lock races.
func (s *Service) actor(ctx context.Context, id, userID string) (Record, map[string]string, error) {
	cur, err := s.store.Get(ctx, id)
	if err != nil {
		return Record{}, nil, err
	}
	ids := []string{userID}
	if cur.UserID != userID {
		ids = append(ids, cur.UserID)
	}
	names, err := s.users.DisplayNames(ctx, ids)
	if err != nil {
		return Record{}, nil, err
	}
	if _, ok := names[userID]; !ok {
		return Record{}, nil, ErrNotFound
	}
	return cur, names, nil
}

func actingUser(userID string) (string, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return "", &item.Invalid{Message: "user is required"}
	}
	return userID, nil
}

func rejectFields(userID, reason string) (string, string, error) {
	userID, err := actingUser(userID)
	if err != nil {
		return "", "", err
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return "", "", &item.Invalid{Message: "reason is required"}
	}
	if utf8.RuneCountInString(reason) > maxReason {
		return "", "", &item.Invalid{Message: "reason must be at most 2000 characters"}
	}
	return userID, reason, nil
}
