package claims

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/board/internal/stations" // pragma: allowlist secret
)

const (
	ada   = "user-ada"
	grace = "user-grace"
	item  = "i"
)

func TestClaimOutcomes(t *testing.T) {
	st := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	exp := time.Date(2026, 12, 13, 13, 0, 0, 0, time.UTC)
	held := Row{ItemID: item, StationID: st, Role: RoleBuilder, UserID: ada, ExpiresAt: exp}
	cases := []struct {
		name, status, role, user, id string
		station                      *string
		on, miss, noLine             bool
		lineErr                      error
		row                          *Row
		err                          error
		msg                          string
	}{
		{name: "in progress", status: "in_progress", role: RoleBuilder, user: ada, id: item, station: &st, on: true},
		{name: "changes", status: "changes_requested", role: RoleBuilder, user: ada, id: item, station: &st, on: true},
		{name: "inspecting", status: "inspecting", role: RoleInspector, user: ada, id: item, station: &st, on: true},
		{name: "awaiting", status: "awaiting_review", role: RoleInspector, user: ada, id: item, station: &st, on: true},
		{name: "other user", status: "in_progress", role: RoleBuilder, user: grace, id: item, station: &st, on: true, row: &held, err: ErrAlreadyClaimed},
		{name: "builder inspecting", status: "inspecting", role: RoleBuilder, user: ada, id: item, station: &st, on: true, err: ErrNotClaimable},
		{name: "builder awaiting", status: "awaiting_review", role: RoleBuilder, user: ada, id: item, station: &st, on: true, err: ErrNotClaimable},
		{name: "builder done", status: "done", role: RoleBuilder, user: ada, id: item, station: &st, on: true, row: &held, err: ErrNotClaimable},
		{name: "rejected", status: "rejected", role: RoleBuilder, user: ada, id: item, station: &st, on: true, err: ErrNotClaimable},
		{name: "builder inbox empty line", status: "in_progress", role: RoleBuilder, user: ada, id: item, err: ErrNoStations},
		{name: "inspector progress", status: "in_progress", role: RoleInspector, user: ada, id: item, station: &st, on: true, err: ErrNotClaimable},
		{name: "inspector changes", status: "changes_requested", role: RoleInspector, user: ada, id: item, station: &st, on: true, err: ErrNotClaimable},
		{name: "inspector inbox", status: "inspecting", role: RoleInspector, user: ada, id: item, err: ErrNotClaimable},
		{name: "inspector off", status: "inspecting", role: RoleInspector, user: ada, id: item, station: &st, err: ErrNotClaimable},
		{name: "station gone", status: "awaiting_review", role: RoleInspector, user: ada, id: item, station: &st, miss: true, err: ErrNotClaimable},
		{name: "bad role", status: "in_progress", role: "reviewer", user: ada, id: item, station: &st, on: true, msg: "role must be builder or inspector"},
		{name: "empty user", status: "in_progress", role: RoleBuilder, user: "", id: item, station: &st, on: true, msg: "user is required"},
		{name: "unknown item", status: "in_progress", role: RoleBuilder, user: ada, id: "missing", station: &st, on: true, err: ErrNotFound},
		{name: "unknown user", status: "in_progress", role: RoleBuilder, user: "user-nope", id: item, station: &st, on: true, err: ErrUnknownUser},
		{name: "stations down", status: "inspecting", role: RoleInspector, user: ada, id: item, station: &st, on: true, lineErr: errors.New("stations down"), err: errors.New("stations down")},
		{name: "no stations", status: "inspecting", role: RoleInspector, user: ada, id: item, station: &st, noLine: true, err: errors.New("stations client is not configured")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(tc.status, tc.station, tc.on, tc.miss, tc.lineErr, tc.noLine)
			if tc.row != nil {
				r.m.rows[item] = *tc.row
			}
			got, err := r.s.Claim(context.Background(), tc.id, tc.role, tc.user, nil)
			if tc.msg != "" {
				var inv *Invalid
				if !errors.As(err, &inv) || inv.Message != tc.msg {
					t.Fatalf("%v", err)
				}
				return
			}
			if tc.err != nil {
				if tc.lineErr != nil || tc.noLine {
					if err == nil || err.Error() != tc.err.Error() {
						t.Fatalf("%v", err)
					}
				} else if !errors.Is(err, tc.err) {
					t.Fatalf("%v", err)
				}
				if tc.row != nil && r.m.rows[item] != *tc.row {
					t.Fatalf("row changed %+v", r.m.rows[item])
				}
				return
			}
			if err != nil || got.By != "Ada" || got.Role != tc.role || got.Agent != nil || !got.ExpiresAt.Equal(r.c.t.Add(Lease)) {
				t.Fatalf("%v %+v", err, got)
			}
		})
	}
}

func TestRenewExpiryReleaseAndReads(t *testing.T) {
	st := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	other := "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	r := newRig("in_progress", &st, true, false, nil, false)
	ctx := context.Background()
	first, err := r.s.Claim(ctx, item, RoleBuilder, ada, nil)
	if err != nil || !first.ExpiresAt.Equal(r.c.t.Add(Lease)) {
		t.Fatal(err)
	}
	r.c.t = r.c.t.Add(10 * time.Minute)
	second, err := r.s.Claim(ctx, item, RoleBuilder, ada, nil)
	if err != nil || !second.ExpiresAt.Equal(first.ExpiresAt.Add(10*time.Minute)) {
		t.Fatalf("%v %s", err, second.ExpiresAt)
	}
	r.c.t = second.ExpiresAt.Add(-time.Microsecond)
	if _, err := r.s.Claim(ctx, item, RoleBuilder, grace, nil); !errors.Is(err, ErrAlreadyClaimed) {
		t.Fatal(err)
	}
	r.c.t = second.ExpiresAt
	third, err := r.s.Claim(ctx, item, RoleBuilder, grace, nil)
	if err != nil || third.By != "Grace" || r.m.rows[item].UserID != grace {
		t.Fatalf("%v %+v", err, third)
	}
	r.m.items[item] = State{ID: item, Status: "awaiting_review", StationID: &other}
	got, err := r.s.Active(ctx, []State{r.m.items[item], {ID: "b", Status: "done"}, {ID: "c", Status: "in_progress", StationID: &st}})
	if err != nil || len(got) != 0 {
		t.Fatalf("stale %v %+v", err, got)
	}
	r.m.items[item] = State{ID: item, Status: "in_progress", StationID: &st}
	r.m.rows[item] = Row{ItemID: item, StationID: st, Role: RoleBuilder, UserID: ada, ExpiresAt: r.c.t.Add(Lease)}
	delete(r.n.m, ada)
	got, err = r.s.Active(ctx, []State{r.m.items[item]})
	if err != nil || got[item].By != "" || got[item].Role != RoleBuilder {
		t.Fatalf("name %v %+v", err, got)
	}
	r.n.m[ada] = "Ada"
	before := r.n.n
	if err := r.s.Release(ctx, item, ada); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.m.rows[item]; ok || r.n.n != before {
		t.Fatal("release")
	}
	if err := r.s.Release(ctx, item, grace); err != nil {
		t.Fatal(err)
	}
	r.m.rows[item] = Row{ItemID: item, StationID: st, Role: RoleBuilder, UserID: ada, ExpiresAt: r.c.t.Add(Lease)}
	if err := r.s.Release(ctx, item, grace); !errors.Is(err, ErrAlreadyClaimed) || r.m.rows[item].UserID != ada {
		t.Fatal(err)
	}
	r.c.t = r.m.rows[item].ExpiresAt
	if err := r.s.Release(ctx, item, grace); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.m.rows[item]; ok {
		t.Fatal("expired release")
	}
	if err := r.s.Release(ctx, "missing", ada); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if err := r.s.Release(ctx, item, ""); err == nil || err.Error() != "user is required" {
		t.Fatal(err)
	}
	r.m.err = errors.New("db down")
	if _, err := r.s.Claim(ctx, item, RoleBuilder, ada, nil); err == nil || err.Error() != "db down" {
		t.Fatal(err)
	}
	r.m.err = nil
	r.n.err = errors.New("accounts down")
	r.m.rows[item] = Row{ItemID: item, StationID: st, Role: RoleBuilder, UserID: ada, ExpiresAt: r.c.t.Add(time.Hour)}
	if _, err := r.s.Active(ctx, []State{{ID: item, Status: "in_progress", StationID: &st}}); err == nil || err.Error() != "accounts down" {
		t.Fatal(err)
	}
	r.n.err = nil
	r.m.err = errors.New("db down")
	if _, err := r.s.Active(ctx, []State{{ID: item, Status: "in_progress", StationID: &st}}); err == nil || err.Error() != "db down" {
		t.Fatal(err)
	}
}

type tick struct{ t time.Time }

type mem struct {
	items map[string]State
	rows  map[string]Row
	err   error
}

func (m *mem) Exists(_ context.Context, id string) (bool, error) {
	if m.err != nil {
		return false, m.err
	}
	_, ok := m.items[id]
	return ok, nil
}

func (m *mem) Mutate(_ context.Context, id string, apply func(State, *Row) (*Row, error)) error {
	if m.err != nil {
		return m.err
	}
	st, ok := m.items[id]
	if !ok {
		return ErrNotFound
	}
	var cur *Row
	if row, ok := m.rows[id]; ok {
		cur = &row
	}
	next, err := apply(st, cur)
	if err != nil {
		return err
	}
	if next == nil {
		delete(m.rows, id)
		return nil
	}
	m.rows[id] = *next
	return nil
}

func (m *mem) List(context.Context, []string) ([]Row, error) {
	if m.err != nil {
		return nil, m.err
	}
	var out []Row
	for _, row := range m.rows {
		out = append(out, row)
	}
	return out, nil
}

type names struct {
	m   map[string]string
	err error
	n   int
}

func (n *names) DisplayNames(_ context.Context, ids []string) (map[string]string, error) {
	n.n++
	if n.err != nil {
		return nil, n.err
	}
	out := map[string]string{}
	for _, id := range ids {
		if name, ok := n.m[id]; ok {
			out[id] = name
		}
	}
	return out, nil
}

type line struct {
	on        map[string]bool
	ids       []string
	stations  []stations.Station
	miss      bool
	err       error
	lineErr   error
	agents    []stations.Agent
	agentsErr error
}

func (l *line) Line(context.Context) ([]string, error) {
	if l.lineErr != nil {
		return nil, l.lineErr
	}
	return append([]string(nil), l.ids...), nil
}

func (l *line) Stations(context.Context) ([]stations.Station, error) {
	if l.lineErr != nil {
		return nil, l.lineErr
	}
	if len(l.stations) > 0 {
		return append([]stations.Station(nil), l.stations...), nil
	}
	out := make([]stations.Station, len(l.ids))
	for i, id := range l.ids {
		out[i] = stations.Station{ID: id, Position: i + 1}
	}
	return out, nil
}

func (l *line) Agents(context.Context) ([]stations.Agent, error) {
	if l.agentsErr != nil {
		return nil, l.agentsErr
	}
	return append([]stations.Agent(nil), l.agents...), nil
}

func (l *line) Inspector(_ context.Context, id string) (stations.Inspector, error) {
	if l.err != nil {
		return stations.Inspector{}, l.err
	}
	if l.miss {
		return stations.Inspector{}, stations.ErrNotFound
	}
	return stations.Inspector{Enabled: l.on[id]}, nil
}

type rig struct {
	m *mem
	n *names
	c *tick
	s *Service
	l *line
}

func newRig(status string, station *string, on, miss bool, lineErr error, noLine bool) *rig {
	r := &rig{
		m: &mem{items: map[string]State{item: {ID: item, Status: status, StationID: station}}, rows: map[string]Row{}},
		n: &names{m: map[string]string{ada: "Ada", grace: "Grace"}},
		c: &tick{t: time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)},
	}
	var gates Stations
	if !noLine {
		enabled := map[string]bool{}
		var ids []string
		if station != nil {
			enabled[*station] = on
			ids = []string{*station}
		}
		r.l = &line{on: enabled, ids: ids, miss: miss, err: lineErr}
		gates = r.l
	}
	r.s = New(r.m, r.n, gates)
	r.s.SetClock(func() time.Time { return r.c.t })
	return r
}

func TestInboxClaim(t *testing.T) {
	s1 := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	s2 := "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	r := newRig("in_progress", nil, false, false, nil, false)
	r.l.ids = []string{s1, s2}
	ctx := context.Background()
	got, err := r.s.Claim(ctx, item, RoleBuilder, ada, nil)
	if err != nil || got.By != "Ada" || got.Role != RoleBuilder || got.Agent != nil || !got.ExpiresAt.Equal(r.c.t.Add(Lease)) {
		t.Fatalf("%v %+v", err, got)
	}
	if r.m.rows[item].StationID != s1 || r.m.rows[item].UserID != ada || r.m.items[item].StationID != nil {
		t.Fatalf("stored %+v item %+v", r.m.rows[item], r.m.items[item])
	}
	if _, err := r.s.Claim(ctx, item, RoleInspector, ada, nil); !errors.Is(err, ErrNotClaimable) || r.m.rows[item].Role != RoleBuilder {
		t.Fatal(err)
	}
	if _, err := r.s.Claim(ctx, item, RoleBuilder, grace, nil); !errors.Is(err, ErrAlreadyClaimed) {
		t.Fatal(err)
	}
	if err := r.s.Release(ctx, item, grace); !errors.Is(err, ErrAlreadyClaimed) {
		t.Fatal(err)
	}
	r.l.ids = []string{s2, s1}
	second, err := r.s.Claim(ctx, item, RoleBuilder, grace, nil)
	if err != nil || second.By != "Grace" || r.m.rows[item].StationID != s2 || r.m.items[item].StationID != nil {
		t.Fatalf("%v %+v station %s", err, second, r.m.rows[item].StationID)
	}
	r.l.ids = nil
	if _, err := r.s.Claim(ctx, item, RoleBuilder, ada, nil); !errors.Is(err, ErrNoStations) || err.Error() != "the line has no stations" || r.m.rows[item].StationID != s2 {
		t.Fatal(err)
	}
}
