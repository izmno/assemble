// Package claims leases one item to one user for one role.
package claims

import (
	"context"
	"errors"
	"time"

	"github.com/Izmno/assemble/services/board/internal/stations" // pragma: allowlist secret
)

const (
	// RoleBuilder is a claim for in_progress or changes_requested.
	RoleBuilder = "builder"
	// RoleInspector is a claim for inspecting or awaiting_review.
	RoleInspector = "inspector"
	// Lease is how long a new or renewed claim lasts.
	Lease = 30 * time.Minute
)

var (
	// ErrNotFound means the item does not exist.
	ErrNotFound = errors.New("item not found")
	// ErrUnknownUser means accounts has no user with that id.
	ErrUnknownUser = errors.New("unknown user")
	// ErrAlreadyClaimed means another user holds the active claim.
	ErrAlreadyClaimed = errors.New("item is claimed by someone else")
	// ErrNotClaimable means the item has no work for the requested role.
	ErrNotClaimable = errors.New("item has no work for that role")
)

// Invalid is a parameter check the handler returns as 400.
type Invalid struct{ Message string }

func (e *Invalid) Error() string { return e.Message }

// Claim is an active lease. By is the claimer's display name, or empty when unknown.
type Claim struct {
	By, Role  string
	ExpiresAt time.Time
}

// State is the item row a claim is judged against. StationID is nil in the Inbox.
type State struct {
	ID, Status string
	StationID  *string
}

// Row is a stored claim. UserID is the accounts user id.
type Row struct {
	ItemID, StationID, Role, UserID string
	ClaimedAt, ExpiresAt            time.Time
}

// Store locks the item while apply runs. A nil row deletes the claim.
type Store interface {
	Exists(ctx context.Context, itemID string) (bool, error)
	Mutate(ctx context.Context, itemID string, apply func(State, *Row) (*Row, error)) error
	List(ctx context.Context, ids []string) ([]Row, error)
}

// Users resolves accounts user ids to display names. An unknown id is absent.
type Users interface {
	DisplayNames(ctx context.Context, ids []string) (map[string]string, error)
}

// Stations reads whether a station's inspector is enabled.
type Stations interface {
	Inspector(ctx context.Context, stationID string) (stations.Inspector, error)
}

// Service claims, releases, and reads active claims. line may be nil.
type Service struct {
	store Store
	users Users
	line  Stations
	now   func() time.Time
}

// New returns a service. line may be nil; an inspector claim then fails.
func New(store Store, users Users, line Stations) *Service {
	return &Service{store: store, users: users, line: line, now: func() time.Time { return time.Now().UTC() }}
}

// SetClock overrides the clock. Tests use it to pin expiry.
func (s *Service) SetClock(now func() time.Time) {
	if now != nil {
		s.now = now
	}
}

// Claim stores or renews a lease. An unknown item is ErrNotFound.
func (s *Service) Claim(ctx context.Context, itemID, role, userID string) (Claim, error) {
	if role != RoleBuilder && role != RoleInspector {
		return Claim{}, &Invalid{Message: "role must be builder or inspector"}
	}
	if userID == "" {
		return Claim{}, &Invalid{Message: "user is required"}
	}
	ok, err := s.store.Exists(ctx, itemID)
	if err != nil {
		return Claim{}, err
	}
	if !ok {
		return Claim{}, ErrNotFound
	}
	name, err := s.userName(ctx, userID)
	if err != nil {
		return Claim{}, err
	}
	var saved Row
	err = s.store.Mutate(ctx, itemID, func(st State, cur *Row) (*Row, error) {
		row, err := s.decide(ctx, st, cur, role, userID)
		if err != nil {
			return nil, err
		}
		saved = *row
		return row, nil
	})
	if err != nil {
		return Claim{}, err
	}
	return Claim{By: name, Role: saved.Role, ExpiresAt: saved.ExpiresAt}, nil
}

// Release deletes the stored claim unless someone else holds the active one.
func (s *Service) Release(ctx context.Context, itemID, userID string) error {
	if userID == "" {
		return &Invalid{Message: "user is required"}
	}
	return s.store.Mutate(ctx, itemID, func(st State, cur *Row) (*Row, error) {
		if cur != nil && active(cur, st, s.now()) && cur.UserID != userID {
			return nil, ErrAlreadyClaimed
		}
		return nil, nil
	})
}

// Active returns each item's active claim. A query or name failure is returned.
func (s *Service) Active(ctx context.Context, states []State) (map[string]Claim, error) {
	out := map[string]Claim{}
	if len(states) == 0 {
		return out, nil
	}
	ids := make([]string, len(states))
	byID := make(map[string]State, len(states))
	for i, st := range states {
		ids[i] = st.ID
		byID[st.ID] = st
	}
	rows, err := s.store.List(ctx, ids)
	if err != nil {
		return nil, err
	}
	now := s.now()
	var users []string
	var live []Row
	for _, row := range rows {
		if !active(&row, byID[row.ItemID], now) {
			continue
		}
		live = append(live, row)
		users = append(users, row.UserID)
	}
	if len(live) == 0 {
		return out, nil
	}
	names, err := s.users.DisplayNames(ctx, users)
	if err != nil {
		return nil, err
	}
	for _, row := range live {
		out[row.ItemID] = Claim{By: names[row.UserID], Role: row.Role, ExpiresAt: row.ExpiresAt.UTC()}
	}
	return out, nil
}

// HeldByOther reports an active claim for role held by a different user.
func HeldByOther(row *Row, st State, role, userID string, now time.Time) bool {
	if row == nil || row.Role != role || row.UserID == userID {
		return false
	}
	return active(row, st, now)
}

func (s *Service) decide(ctx context.Context, st State, cur *Row, role, userID string) (*Row, error) {
	if !eligible(st, role) {
		return nil, ErrNotClaimable
	}
	if role == RoleInspector {
		if err := s.inspectorOn(ctx, *st.StationID); err != nil {
			return nil, err
		}
	}
	now := s.now().UTC().Truncate(time.Microsecond)
	if cur != nil && active(cur, st, now) && (cur.UserID != userID || cur.Role != role) {
		return nil, ErrAlreadyClaimed
	}
	return &Row{
		ItemID: st.ID, StationID: *st.StationID, Role: role, UserID: userID,
		ClaimedAt: now, ExpiresAt: now.Add(Lease),
	}, nil
}

func (s *Service) inspectorOn(ctx context.Context, stationID string) error {
	if s.line == nil {
		return errors.New("stations client is not configured")
	}
	cfg, err := s.line.Inspector(ctx, stationID)
	if errors.Is(err, stations.ErrNotFound) {
		return ErrNotClaimable
	}
	if err != nil {
		return err
	}
	if !cfg.Enabled {
		return ErrNotClaimable
	}
	return nil
}

func (s *Service) userName(ctx context.Context, id string) (string, error) {
	names, err := s.users.DisplayNames(ctx, []string{id})
	if err != nil {
		return "", err
	}
	name, ok := names[id]
	if !ok {
		return "", ErrUnknownUser
	}
	return name, nil
}

func eligible(st State, role string) bool {
	if st.StationID == nil {
		return false
	}
	switch role {
	case RoleBuilder:
		return st.Status == "in_progress" || st.Status == "changes_requested"
	case RoleInspector:
		return st.Status == "inspecting" || st.Status == "awaiting_review"
	default:
		return false
	}
}

func active(row *Row, st State, now time.Time) bool {
	now = now.UTC().Truncate(time.Microsecond)
	if row == nil || st.StationID == nil || row.StationID != *st.StationID || !row.ExpiresAt.UTC().Truncate(time.Microsecond).After(now) {
		return false
	}
	return eligible(st, row.Role)
}
