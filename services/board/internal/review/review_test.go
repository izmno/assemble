package review

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/pkg/item" // pragma: allowlist secret
)

const (
	userAda   = "user-ada"
	userGrace = "user-grace"
	revItem   = "item-1"
)

var (
	stationA = "station-a"
	stationB = "station-b"
	stationC = "station-c"
)

func TestDecide(t *testing.T) {
	m := newMem()
	svc := New(m, m, m)
	long, blank, note := strings.Repeat("á", MaxComment+1), " \t ", "  ship it  "
	when := time.Date(2026, 12, 12, 8, 0, 0, 123456789, time.UTC)
	svc.SetClock(func() time.Time { return when })
	fields := []struct {
		in   Input
		want string
	}{
		{Input{}, "user is required"},
		{Input{UserID: userAda}, "decision must be approve or request_changes"},
		{Input{UserID: userAda, Decision: DecisionRequestChanges}, "comment is required"},
		{Input{UserID: userAda, Decision: DecisionRequestChanges, Comment: &blank}, "comment is required"},
		{Input{UserID: userAda, Decision: DecisionApprove, Comment: &long}, "comment must be at most 2000 characters"},
	}
	for _, tc := range fields {
		if _, err := svc.Decide(context.Background(), revItem, tc.in); invalidMessage(err) != tc.want || m.gets != 0 {
			t.Fatalf("%v gets %d", err, m.gets)
		}
	}
	approve := Input{UserID: userAda, Decision: DecisionApprove}
	if _, err := svc.Decide(context.Background(), revItem, approve); !errors.Is(err, ErrItemNotFound) || m.lookups != 0 {
		t.Fatalf("missing %v", err)
	}
	m.add(ready(1))
	if _, err := svc.Decide(context.Background(), revItem, approve); !errors.Is(err, ErrUnknownUser) || m.lines != 0 || m.decides != 0 {
		t.Fatalf("user %v", err)
	}
	m.names[userAda], m.names[userGrace] = "Ada", "Grace"
	m.userErr = errors.New("accounts down")
	if _, err := svc.Decide(context.Background(), revItem, approve); !errors.Is(err, m.userErr) || m.lines != 0 {
		t.Fatal(err)
	}
	m.userErr, m.lineErr = nil, errors.New("stations down")
	if _, err := svc.Decide(context.Background(), revItem, approve); !errors.Is(err, m.lineErr) || m.decides != 0 {
		t.Fatal(err)
	}
	if _, err := New(m, m, nil).Decide(context.Background(), revItem, approve); err == nil || errors.Is(err, ErrNotReviewable) || m.decides != 0 {
		t.Fatalf("nil line %v", err)
	}
	m.state.OpenQuestions = 2
	lines := m.lines
	got, err := svc.Decide(context.Background(), revItem, Input{UserID: userAda, Decision: DecisionRequestChanges, Comment: &note})
	if err != nil || m.lines != lines || got.Status != statusChangesRequested || m.looked[0] != userAda {
		t.Fatalf("%v %+v", err, got)
	}
	if p := last(m); p.Decision != statusChangesRequested || p.StationID != stationA || p.Body != "Requested changes on v1.\n\nship it" || p.Comment == nil || *p.Comment != "ship it" {
		t.Fatalf("%+v", p)
	}
	m.lineErr = nil
	m.line = []string{stationA, stationB}
	m.state.Status, m.state.OpenQuestions = statusAwaitingReview, 2
	if _, err = svc.Decide(context.Background(), revItem, approve); !errors.Is(err, ErrOpenQuestions) {
		t.Fatal(err)
	}
	m.add(State{ID: revItem, StationID: &stationC, Status: statusAwaitingReview, CurrentVersion: 1})
	if _, err = svc.Decide(context.Background(), revItem, Input{UserID: userAda, Decision: DecisionApprove, Comment: &note}); !errors.Is(err, ErrNotReviewable) || err.Error() != "item is not at a station on the line" {
		t.Fatal(err)
	}
	for _, st := range []State{
		{ID: revItem, Status: statusAwaitingReview, CurrentVersion: 1},
		{ID: revItem, StationID: &stationA, Status: statusInProgress, CurrentVersion: 1},
		{ID: revItem, StationID: &stationA, Status: statusAwaitingReview},
	} {
		m.add(st)
		if _, err = svc.Decide(context.Background(), revItem, approve); !errors.Is(err, ErrNotReviewable) || err.Error() != "item is not awaiting review" {
			t.Fatalf("%+v %v", st, err)
		}
	}
	m.add(ready(3))
	got, err = svc.Decide(context.Background(), revItem, Input{UserID: userAda, Decision: DecisionApprove, Comment: &note})
	if err != nil || got.CreatedBy != "Grace" || got.Status != statusInProgress || got.StationID == nil || *got.StationID != stationB || !got.StatusChangedAt.Equal(when.Truncate(time.Microsecond)) {
		t.Fatalf("%v %+v", err, got)
	}
	if p := last(m); p.Decision != decisionApproved || p.StationID != stationA || p.NextStationID != stationB || p.Body != "Approved v3.\n\nship it" || !p.At.Equal(when.Truncate(time.Microsecond)) {
		t.Fatalf("%+v", p)
	}
	m.rec.UserID = userAda
	m.looked = nil
	m.add(State{ID: revItem, StationID: &stationB, Status: statusAwaitingReview, CurrentVersion: 1})
	got, err = svc.Decide(context.Background(), revItem, Input{UserID: userAda, Decision: DecisionApprove, Comment: &blank})
	if err != nil || got.Status != statusDone || got.CreatedBy != "Ada" || got.StationID == nil || *got.StationID != stationB || len(m.looked) != 1 || last(m).Comment != nil || last(m).Body != "Approved v1." {
		t.Fatalf("%v %+v looked %v", err, got, m.looked)
	}
	m.rec.UserID = userGrace
	m.names = map[string]string{userAda: "Ada"}
	m.add(ready(1))
	got, err = svc.Decide(context.Background(), revItem, Input{UserID: userAda, Decision: DecisionApprove})
	if err != nil || got.CreatedBy != "" || got.Status != statusInProgress {
		t.Fatalf("%v %+v", err, got)
	}
}

func invalidMessage(err error) string {
	var inv *item.Invalid
	if !errors.As(err, &inv) || inv == nil {
		return ""
	}
	return inv.Message
}

func ready(version int) State {
	return State{ID: revItem, StationID: &stationA, Status: statusAwaitingReview, CurrentVersion: version}
}

func last(m *mem) Plan { return m.plans[len(m.plans)-1] }

type mem struct {
	rec                  ItemRecord
	has                  bool
	state                State
	names                map[string]string
	userErr, lineErr     error
	line                 []string
	gets, lookups, lines int
	decides              int
	plans                []Plan
	looked               []string
}

func newMem() *mem { return &mem{names: map[string]string{}} }

func (m *mem) add(st State) {
	m.has, m.state = true, st
	if m.rec.ID == "" {
		m.rec = ItemRecord{ID: st.ID, Title: "Dark mode", UserID: userGrace, StationID: st.StationID, Status: st.Status}
		return
	}
	m.rec.StationID, m.rec.Status = st.StationID, st.Status
}

func (m *mem) GetItem(_ context.Context, id string) (ItemRecord, error) {
	m.gets++
	if !m.has || id != m.rec.ID {
		return ItemRecord{}, ErrItemNotFound
	}
	return m.rec, nil
}

func (m *mem) Decide(_ context.Context, _ string, build func(State) (Plan, error)) (ItemRecord, error) {
	m.decides++
	plan, err := build(m.state)
	if err != nil {
		return ItemRecord{}, err
	}
	m.plans = append(m.plans, plan)
	next := plan.NextStationID
	m.rec.StationID, m.rec.Status, m.rec.StatusChangedAt = &next, plan.NextStatus, plan.At
	m.state.StationID, m.state.Status, m.state.OpenQuestions = m.rec.StationID, m.rec.Status, 0
	return m.rec, nil
}

func (m *mem) DisplayNames(_ context.Context, ids []string) (map[string]string, error) {
	m.lookups++
	m.looked = append([]string{}, ids...)
	if m.userErr != nil {
		return nil, m.userErr
	}
	out := map[string]string{}
	for _, id := range ids {
		if name, ok := m.names[id]; ok {
			out[id] = name
		}
	}
	return out, nil
}

func (m *mem) Line(context.Context) ([]string, error) {
	m.lines++
	if m.lineErr != nil {
		return nil, m.lineErr
	}
	return append([]string{}, m.line...), nil
}
