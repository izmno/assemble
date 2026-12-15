// Package links stores depends_on and derived_from edges between items.
// depends_on points at the item that comes first and must not form a cycle.
// derived_from points at the single item this one came from. Each edge is
// listed on both items.
package links

import (
	"context"
	"errors"
	"strings"
	"time"
)

const (
	// TypeDependsOn means the item depends on the target.
	TypeDependsOn = "depends_on"
	// TypeDerivedFrom means the item was derived from the target.
	TypeDerivedFrom = "derived_from"
)

var (
	// ErrItemNotFound means the item does not exist.
	ErrItemNotFound = errors.New("item not found")
	// ErrTargetNotFound means the target item does not exist.
	ErrTargetNotFound = errors.New("target not found")
	// ErrMissing means the link is not stored.
	ErrMissing = errors.New("link not found")
	// ErrCycle means the depends_on link would make a cycle.
	ErrCycle = errors.New("link would create a cycle")
	// ErrExists means this link is already stored.
	ErrExists = errors.New("link exists")
	// ErrParent means the item already derives from another item.
	ErrParent = errors.New("item already derives from another item")
	// ErrUnknownUser means accounts has no user with that id.
	ErrUnknownUser = errors.New("unknown user")
)

// Invalid is a failed check. The handler returns it as 400.
type Invalid struct{ Message string }

func (e *Invalid) Error() string { return e.Message }

// Link is one stored edge, from the item that owns it to TargetID.
type Link struct {
	Type      string
	TargetID  string
	CreatedAt time.Time
}

// Lists is the four directions of an item's links. Each slice is oldest
// first and empty, not nil, when there are none.
type Lists struct {
	DependsOn    []string
	DependedOnBy []string
	DerivedFrom  []string
	DerivedInto  []string
}

// Edge is one stored link. ItemID depends on, or was derived from, TargetID.
type Edge struct {
	ItemID, Type, TargetID string
	CreatedAt              time.Time
}

// Input is a request to add one link.
type Input struct {
	UserID, Type, TargetID string
}

// Empty is four empty lists.
func Empty() Lists {
	return Lists{
		DependsOn:    []string{},
		DependedOnBy: []string{},
		DerivedFrom:  []string{},
		DerivedInto:  []string{},
	}
}

// Check reports whether itemID may gain an edge of typ to targetID.
// A duplicate is ErrExists. A second derived_from parent is ErrParent.
// A depends_on path from the target back to the item is ErrCycle.
func Check(edges []Edge, itemID, typ, targetID string) error {
	if typ != TypeDependsOn && typ != TypeDerivedFrom {
		return &Invalid{Message: "unknown link type"}
	}
	for _, edge := range edges {
		if edge.ItemID == itemID && edge.Type == typ && edge.TargetID == targetID {
			return ErrExists
		}
	}
	if typ == TypeDerivedFrom {
		for _, edge := range edges {
			if edge.ItemID == itemID && edge.Type == TypeDerivedFrom {
				return ErrParent
			}
		}
		return nil
	}
	if cycle(edges, itemID, targetID) {
		return ErrCycle
	}
	return nil
}

// Group splits edges that touch itemID into the four lists. edges is oldest first.
func Group(itemID string, edges []Edge) Lists {
	out := Empty()
	for _, edge := range edges {
		switch {
		case edge.ItemID == itemID && edge.Type == TypeDependsOn:
			out.DependsOn = append(out.DependsOn, edge.TargetID)
		case edge.TargetID == itemID && edge.Type == TypeDependsOn:
			out.DependedOnBy = append(out.DependedOnBy, edge.ItemID)
		case edge.ItemID == itemID && edge.Type == TypeDerivedFrom:
			out.DerivedFrom = append(out.DerivedFrom, edge.TargetID)
		case edge.TargetID == itemID && edge.Type == TypeDerivedFrom:
			out.DerivedInto = append(out.DerivedInto, edge.ItemID)
		}
	}
	return out
}

// cycle reports whether a depends_on edge from itemID to targetID would
// close a path that already leads from the target back to the item.
func cycle(edges []Edge, itemID, targetID string) bool {
	next := map[string][]string{}
	for _, edge := range edges {
		if edge.Type == TypeDependsOn {
			next[edge.ItemID] = append(next[edge.ItemID], edge.TargetID)
		}
	}
	seen := map[string]bool{}
	stack := []string{targetID}
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if cur == itemID {
			return true
		}
		if seen[cur] {
			continue
		}
		seen[cur] = true
		stack = append(stack, next[cur]...)
	}
	return false
}

// Store is the persistence used by Service.
type Store interface {
	// Add stores the edge. The cycle check and the insert commit together.
	// A missing item is ErrItemNotFound. A missing target is ErrTargetNotFound.
	// A duplicate is ErrExists. A second derived_from parent is ErrParent.
	// A cycle is ErrCycle and stores nothing. One item.changed entry is
	// written for each of the two items.
	Add(ctx context.Context, itemID, targetID, typ, userID string, at time.Time) (Link, error)
	// Remove deletes the edge. A missing item is ErrItemNotFound. A missing
	// target is ErrTargetNotFound. A missing edge is ErrMissing. One
	// item.changed entry is written for each of the two items.
	Remove(ctx context.Context, itemID, typ, targetID string, at time.Time) error
	// Lists returns the four directions for itemID, oldest first.
	Lists(ctx context.Context, itemID string) (Lists, error)
}

// Users resolves accounts user ids. An id that is not a user is absent.
type Users interface {
	DisplayNames(ctx context.Context, ids []string) (map[string]string, error)
}

// Service adds, removes, and reads links.
type Service struct {
	store Store
	users Users
	now   func() time.Time
}

// New returns a service that reads the current time.
func New(store Store, users Users) *Service {
	return &Service{store: store, users: users, now: func() time.Time { return time.Now().UTC() }}
}

// SetClock overrides the clock used for createdAt. Tests use it to pin time.
func (s *Service) SetClock(now func() time.Time) {
	if now != nil {
		s.now = now
	}
}

// Add stores one link. An unknown user is ErrUnknownUser. A blank user or
// target, an unknown type, or a link to the item itself is *Invalid.
func (s *Service) Add(ctx context.Context, itemID string, in Input) (Link, error) {
	userID, typ, targetID, err := validate(itemID, in.UserID, in.Type, in.TargetID)
	if err != nil {
		return Link{}, err
	}
	if err := s.known(ctx, userID); err != nil {
		return Link{}, err
	}
	return s.store.Add(ctx, itemID, targetID, typ, userID, s.now().UTC().Truncate(time.Microsecond))
}

// Remove deletes one link. An unknown user is ErrUnknownUser. A blank user
// or target, an unknown type, or a link to the item itself is *Invalid.
func (s *Service) Remove(ctx context.Context, itemID, typ, targetID, userID string) error {
	userID, typ, targetID, err := validate(itemID, userID, typ, targetID)
	if err != nil {
		return err
	}
	if err := s.known(ctx, userID); err != nil {
		return err
	}
	return s.store.Remove(ctx, itemID, typ, targetID, s.now().UTC().Truncate(time.Microsecond))
}

// For reads the four lists. Each is empty when the item has no links of that kind.
func (s *Service) For(ctx context.Context, itemID string) (Lists, error) {
	return s.store.Lists(ctx, itemID)
}

func (s *Service) known(ctx context.Context, userID string) error {
	names, err := s.users.DisplayNames(ctx, []string{userID})
	if err != nil {
		return err
	}
	if _, ok := names[userID]; !ok {
		return ErrUnknownUser
	}
	return nil
}

func validate(itemID, userID, typ, targetID string) (string, string, string, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return "", "", "", &Invalid{Message: "user is required"}
	}
	typ = strings.TrimSpace(typ)
	if typ != TypeDependsOn && typ != TypeDerivedFrom {
		return "", "", "", &Invalid{Message: "unknown link type"}
	}
	targetID = strings.TrimSpace(targetID)
	if targetID == "" {
		return "", "", "", &Invalid{Message: "target is required"}
	}
	if targetID == itemID {
		return "", "", "", &Invalid{Message: "item cannot link to itself"}
	}
	return userID, typ, targetID, nil
}
