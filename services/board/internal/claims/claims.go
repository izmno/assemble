// Package claims leases one item to one user for one role.
package claims

import (
	"context"
	"errors"
	"strings"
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
	// ErrNoStations means the assembly line has no stations.
	ErrNoStations = errors.New("the line has no stations")
	// ErrUnavailable means the stations service could not be reached.
	ErrUnavailable = errors.New("stations service is unavailable")
)

// Invalid is a parameter check the handler returns as 400.
type Invalid struct{ Message string }

func (e *Invalid) Error() string { return e.Message }

// Agent is the named agent a claim was made as. Name is the name at claim time.
type Agent struct {
	ID, Name string
}

// Claim is an active lease. By is the claimer's display name, or empty when unknown.
// Agent is nil when the claim was made without an agent.
type Claim struct {
	By, Role  string
	Agent     *Agent
	ExpiresAt time.Time
}

// State is the item row a claim is judged against. StationID is nil in the Inbox.
// ProjectID is the item's project, or nil. ProjectLineID is that project's
// stored line; nil means no project, or the project uses the first line.
type State struct {
	ID, Status    string
	StationID     *string
	ProjectID     *string
	ProjectLineID *string
}

// Row is a stored claim. UserID is the accounts user id. AgentID and AgentName
// are nil when the claim has no agent.
type Row struct {
	ItemID, StationID, Role, UserID string
	AgentID, AgentName              *string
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

// Stations reads the assembly line and whether a station's inspector is enabled.
// Line returns the first line's station ids in position order. The first id is
// the first station of that line. Stations returns every stored line.
// Agents lists named agents stored by the stations service.
type Stations interface {
	Line(ctx context.Context) ([]string, error)
	Stations(ctx context.Context) ([]stations.Station, error)
	Inspector(ctx context.Context, stationID string) (stations.Inspector, error)
	Agents(ctx context.Context) ([]stations.Agent, error)
}

// ProjectLines reads the line stored on each project. A missing or null line
// means the first line. A nil value skips the lookup and treats every Inbox
// item as starting on the first line.
type ProjectLines interface {
	LineIDs(ctx context.Context, projectIDs []string) (map[string]*string, error)
}

// Service claims, releases, and reads active claims. line may be nil.
type Service struct {
	store    Store
	users    Users
	line     Stations
	projects ProjectLines
	now      func() time.Time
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

// SetProjectLines sets the project-line lookup used for Inbox claims.
// A nil value leaves Inbox claims on the first line.
func (s *Service) SetProjectLines(lines ProjectLines) {
	s.projects = lines
}

// Claim stores or renews a lease. An unknown item is ErrNotFound.
// agent is the optional agent name. Nil means no agent.
func (s *Service) Claim(ctx context.Context, itemID, role, userID string, agent *string) (Claim, error) {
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
	resolved, err := s.resolveAgent(ctx, agent)
	if err != nil {
		return Claim{}, err
	}
	var saved Row
	err = s.store.Mutate(ctx, itemID, func(st State, cur *Row) (*Row, error) {
		row, err := s.decide(ctx, st, cur, role, userID, resolved)
		if err != nil {
			return nil, err
		}
		saved = *row
		return row, nil
	})
	if err != nil {
		return Claim{}, err
	}
	return claimOf(name, saved), nil
}

// Release deletes the stored claim unless someone else holds the active one.
func (s *Service) Release(ctx context.Context, itemID, userID string) error {
	if userID == "" {
		return &Invalid{Message: "user is required"}
	}
	return s.store.Mutate(ctx, itemID, func(st State, cur *Row) (*Row, error) {
		home, err := s.claimHome(ctx, st)
		if err != nil {
			return nil, err
		}
		if cur != nil && active(cur, home, s.now()) && cur.UserID != userID {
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
	starts, err := s.inboxStarts(ctx, states)
	if err != nil {
		return nil, err
	}
	now := s.now()
	var users []string
	var live []Row
	for _, row := range rows {
		if !active(&row, claimView(byID[row.ItemID], starts[row.ItemID]), now) {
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
		out[row.ItemID] = claimOf(names[row.UserID], row)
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

// BlocksSubmit reports an active builder claim that stops this submission.
// A different user is blocked. The same user is blocked only when the claim
// names an agent and the submission names a different agent. An agent-less
// submission from the same user is allowed, and an agent-less claim accepts
// any named agent of that user.
func BlocksSubmit(row *Row, st State, role, userID string, agentID *string, now time.Time) bool {
	if row == nil || row.Role != role || !active(row, st, now) {
		return false
	}
	if row.UserID != userID {
		return true
	}
	if agentID == nil || *agentID == "" {
		return false
	}
	if row.AgentID == nil || *row.AgentID == "" {
		return false
	}
	return *row.AgentID != *agentID
}

// BlocksInspect reports an active inspector claim that stops this inspection.
// A different user is blocked. The same user is blocked only when the claim
// names an agent and the inspection names a different agent. An agent-less
// inspection from the same user is allowed, and an agent-less claim accepts
// any named agent of that user.
func BlocksInspect(row *Row, st State, userID string, agentID *string, now time.Time) bool {
	return BlocksSubmit(row, st, RoleInspector, userID, agentID, now)
}

func (s *Service) decide(ctx context.Context, st State, cur *Row, role, userID string, agent *Agent) (*Row, error) {
	if st.StationID == nil {
		return s.decideInbox(ctx, st, cur, role, userID, agent)
	}
	now := s.now().UTC().Truncate(time.Microsecond)
	held := cur != nil && active(cur, st, now)
	if held && (cur.UserID != userID || cur.Role != role || !sameAgent(cur, agent)) {
		return nil, ErrAlreadyClaimed
	}
	if !eligible(st, role) {
		return nil, ErrNotClaimable
	}
	if role == RoleInspector {
		if err := s.inspectorOn(ctx, *st.StationID); err != nil {
			return nil, err
		}
	}
	if held {
		return renew(cur, now), nil
	}
	return newRow(st.ID, *st.StationID, role, userID, agent, now), nil
}

// decideInbox leases a builder claim for the current start station.
// The item stays in the Inbox. An inspector claim is not claimable.
func (s *Service) decideInbox(ctx context.Context, st State, cur *Row, role, userID string, agent *Agent) (*Row, error) {
	if role != RoleBuilder || (st.Status != "in_progress" && st.Status != "changes_requested") {
		return nil, ErrNotClaimable
	}
	start, err := s.startStation(ctx, st)
	if err != nil {
		return nil, err
	}
	now := s.now().UTC().Truncate(time.Microsecond)
	if cur != nil && active(cur, claimView(st, start), now) {
		if cur.UserID != userID || cur.Role != role || !sameAgent(cur, agent) {
			return nil, ErrAlreadyClaimed
		}
		return renew(cur, now), nil
	}
	return newRow(st.ID, start, role, userID, agent, now), nil
}

func (s *Service) startStation(ctx context.Context, st State) (string, error) {
	if s.line == nil {
		return "", errors.New("stations client is not configured")
	}
	lineID, err := s.lineOf(ctx, st)
	if err != nil {
		return "", err
	}
	first, err := s.line.Line(ctx)
	if err != nil {
		return "", err
	}
	var all []stations.Station
	if lineID != nil {
		all, err = s.line.Stations(ctx)
		if err != nil {
			return "", err
		}
	}
	id, ok := stations.StartStation(all, first, lineID)
	if !ok {
		return "", ErrNoStations
	}
	return id, nil
}

func (s *Service) lineOf(ctx context.Context, st State) (*string, error) {
	if st.ProjectLineID != nil {
		return st.ProjectLineID, nil
	}
	if st.ProjectID == nil || s.projects == nil {
		return nil, nil
	}
	lines, err := s.projects.LineIDs(ctx, []string{*st.ProjectID})
	if err != nil {
		return nil, err
	}
	return lines[*st.ProjectID], nil
}

// claimHome is the station a claim is judged against. An Inbox item uses the
// current start station. An empty start line leaves the item unclaimed.
func (s *Service) claimHome(ctx context.Context, st State) (State, error) {
	if st.StationID != nil || (st.Status != "in_progress" && st.Status != "changes_requested") {
		return st, nil
	}
	start, err := s.startStation(ctx, st)
	if errors.Is(err, ErrNoStations) {
		return st, nil
	}
	if err != nil {
		return State{}, err
	}
	return claimView(st, start), nil
}

func (s *Service) inboxStarts(ctx context.Context, states []State) (map[string]string, error) {
	out := map[string]string{}
	need := false
	for _, st := range states {
		if st.StationID == nil && s.line != nil {
			need = true
			break
		}
	}
	if !need {
		return out, nil
	}
	first, err := s.line.Line(ctx)
	if err != nil {
		return nil, err
	}
	var all []stations.Station
	lines := map[string]*string{}
	ids := projectIDs(states)
	if len(ids) > 0 && s.projects != nil {
		lines, err = s.projects.LineIDs(ctx, ids)
		if err != nil {
			return nil, err
		}
	}
	needAll := false
	for _, st := range states {
		if st.StationID != nil {
			continue
		}
		if lineIDOf(st, lines) != nil {
			needAll = true
			break
		}
	}
	if needAll {
		all, err = s.line.Stations(ctx)
		if err != nil {
			return nil, err
		}
	}
	for _, st := range states {
		if st.StationID != nil {
			continue
		}
		id, ok := stations.StartStation(all, first, lineIDOf(st, lines))
		if ok {
			out[st.ID] = id
		}
	}
	return out, nil
}

func projectIDs(states []State) []string {
	seen := map[string]struct{}{}
	var ids []string
	for _, st := range states {
		if st.StationID != nil || st.ProjectID == nil || *st.ProjectID == "" {
			continue
		}
		if _, ok := seen[*st.ProjectID]; ok {
			continue
		}
		seen[*st.ProjectID] = struct{}{}
		ids = append(ids, *st.ProjectID)
	}
	return ids
}

func lineIDOf(st State, lines map[string]*string) *string {
	if st.ProjectLineID != nil {
		return st.ProjectLineID
	}
	if st.ProjectID == nil {
		return nil
	}
	return lines[*st.ProjectID]
}

func claimView(st State, first string) State {
	if st.StationID != nil || first == "" {
		return st
	}
	st.StationID = &first
	return st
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

func (s *Service) resolveAgent(ctx context.Context, name *string) (*Agent, error) {
	if name == nil {
		return nil, nil
	}
	trimmed := strings.TrimSpace(*name)
	if trimmed == "" {
		return nil, &Invalid{Message: "agent name is empty"}
	}
	if s.line == nil {
		return nil, ErrUnavailable
	}
	list, err := s.line.Agents(ctx)
	if err != nil {
		return nil, ErrUnavailable
	}
	for _, agent := range list {
		if strings.EqualFold(agent.Name, trimmed) {
			return &Agent{ID: agent.ID, Name: agent.Name}, nil
		}
	}
	return nil, &Invalid{Message: "unknown agent"}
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

func sameAgent(row *Row, agent *Agent) bool {
	if row.AgentID == nil || *row.AgentID == "" {
		return agent == nil
	}
	return agent != nil && agent.ID == *row.AgentID
}

func newRow(itemID, stationID, role, userID string, agent *Agent, now time.Time) *Row {
	row := &Row{
		ItemID: itemID, StationID: stationID, Role: role, UserID: userID,
		ClaimedAt: now, ExpiresAt: now.Add(Lease),
	}
	if agent != nil {
		id, name := agent.ID, agent.Name
		row.AgentID, row.AgentName = &id, &name
	}
	return row
}

func renew(cur *Row, now time.Time) *Row {
	next := *cur
	next.ClaimedAt = now
	next.ExpiresAt = now.Add(Lease)
	return &next
}

func claimOf(by string, row Row) Claim {
	out := Claim{By: by, Role: row.Role, ExpiresAt: row.ExpiresAt.UTC()}
	if row.AgentID != nil && *row.AgentID != "" && row.AgentName != nil {
		out.Agent = &Agent{ID: *row.AgentID, Name: *row.AgentName}
	}
	return out
}
