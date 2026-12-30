package review

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/pkg/item"                         // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/stations" // pragma: allowlist secret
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
		{Input{UserID: userAda}, "decision must be approve, request_changes or send_back"},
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
	if _, err := svc.Decide(context.Background(), revItem, approve); !errors.Is(err, m.lineErr) || m.decides != 0 || m.sends != 0 {
		t.Fatal(err)
	}
	if _, err := New(m, m, nil).Decide(context.Background(), revItem, approve); err == nil || errors.Is(err, ErrNotReviewable) || m.decides != 0 {
		t.Fatalf("nil line %v", err)
	}
	m.state.OpenQuestions = 2
	lines := m.lines
	got, err := svc.Decide(context.Background(), revItem, Input{UserID: userAda, Decision: DecisionRequestChanges, Comment: &note})
	if err != nil || m.lines != lines || m.sends != 0 || got.Status != statusChangesRequested || m.looked[0] != userAda {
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
		{ID: revItem, StationID: &stationA, Status: "rejected", CurrentVersion: 1},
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

func TestSendBack(t *testing.T) {
	m := newMem()
	svc := New(m, m, m)
	m.names[userAda] = "Ada"
	note, blank, empty := "  fix it  ", " \t ", ""
	long := strings.Repeat("á", MaxComment+1)
	fields := []struct {
		in   Input
		want string
	}{
		{Input{Decision: DecisionSendBack, TargetStationID: &stationA, Comment: &note}, "user is required"},
		{Input{UserID: userAda, Decision: "later", TargetStationID: &stationA, Comment: &note}, "decision must be approve, request_changes or send_back"},
		{Input{UserID: userAda, Decision: DecisionSendBack, Comment: &long}, "targetStationId is required for send_back"},
		{Input{UserID: userAda, Decision: DecisionSendBack, TargetStationID: &empty, Comment: &note}, "targetStationId is required for send_back"},
		{Input{UserID: userAda, Decision: DecisionApprove, TargetStationID: &stationA, Comment: &long}, "targetStationId is only allowed with send_back"},
		{Input{UserID: userAda, Decision: DecisionRequestChanges, TargetStationID: &blank}, "targetStationId is only allowed with send_back"},
		{Input{UserID: userAda, Decision: DecisionSendBack, TargetStationID: &stationA}, "comment is required"},
		{Input{UserID: userAda, Decision: DecisionSendBack, TargetStationID: &stationA, Comment: &blank}, "comment is required"},
		{Input{UserID: userAda, Decision: DecisionSendBack, TargetStationID: &stationA, Comment: &long}, "comment must be at most 2000 characters"},
	}
	for _, tc := range fields {
		if _, err := svc.Decide(context.Background(), revItem, tc.in); invalidMessage(err) != tc.want || m.gets != 0 || m.sends != 0 {
			t.Fatalf("%q %v gets %d sends %d", tc.want, err, m.gets, m.sends)
		}
	}
	send := func(target string) Input {
		return Input{UserID: userAda, Decision: DecisionSendBack, Comment: &note, TargetStationID: &target}
	}
	if _, err := svc.Decide(context.Background(), revItem, send(stationA)); !errors.Is(err, ErrItemNotFound) || m.sends != 0 {
		t.Fatal(err)
	}
	m.add(ready(2))
	m.line = []string{stationA, stationB, stationC}
	m.lineErr = errors.New("stations down")
	if _, err := svc.Decide(context.Background(), revItem, send(stationA)); !errors.Is(err, m.lineErr) || m.decides != 0 || m.sends != 0 {
		t.Fatal(err)
	}
	m.lineErr = nil
	if _, err := New(m, m, nil).Decide(context.Background(), revItem, send(stationA)); err == nil || errors.Is(err, ErrNotReviewable) || m.decides != 0 || m.sends != 0 {
		t.Fatalf("nil %v", err)
	}
	m.sendErr = errors.New("config down")
	if _, err := svc.Decide(context.Background(), revItem, send(stationA)); !errors.Is(err, m.sendErr) || m.decides != 0 || m.sends != 1 {
		t.Fatal(err)
	}
	m.sendErr, m.sends = stations.ErrNotFound, 0
	if _, err := svc.Decide(context.Background(), revItem, send(stationA)); !errors.Is(err, ErrNotReviewable) || err.Error() != "item is not at a station on the line" || m.sends != 1 || m.decides != 1 || m.sent != stationA {
		t.Fatal(err)
	}
	m.sendErr = nil
	lines, sends := m.lines, m.sends
	m.state.OpenQuestions = 4
	got, err := svc.Decide(context.Background(), revItem, Input{UserID: userAda, Decision: DecisionRequestChanges, Comment: &note})
	if err != nil || m.lines != lines || m.sends != sends || got.Status != statusChangesRequested {
		t.Fatalf("request_changes %v lines %d sends %d", err, m.lines, m.sends)
	}
	m.line = []string{stationB}
	m.add(ready(2))
	if _, err = svc.Decide(context.Background(), revItem, send("missing")); !errors.Is(err, ErrNotReviewable) || err.Error() != "item is not at a station on the line" || m.sends != sends {
		t.Fatal(err)
	}
	m.line = []string{stationA, stationB, stationC, "station-d"}
	m.add(ready(2))
	m.state.StationID = &stationB
	if _, err = svc.Decide(context.Background(), revItem, send("missing")); !errors.Is(err, ErrNotReviewable) || err.Error() != "item is not awaiting review" {
		t.Fatal(err)
	}
	sends = m.sends
	m.add(State{ID: revItem, Status: statusAwaitingReview, CurrentVersion: 2})
	if _, err = svc.Decide(context.Background(), revItem, send(stationA)); !errors.Is(err, ErrNotReviewable) || err.Error() != "item is not awaiting review" || m.sends != sends {
		t.Fatal(err)
	}
	m.rule = "any_earlier"
	m.add(State{ID: revItem, StationID: &stationC, Status: statusAwaitingReview})
	if _, err = svc.Decide(context.Background(), revItem, send(stationA)); !errors.Is(err, ErrNotReviewable) || err.Error() != "item is not awaiting review" {
		t.Fatal(err)
	}
	m.rule = "none"
	m.add(State{ID: revItem, StationID: &stationC, Status: statusInProgress, CurrentVersion: 2, OpenQuestions: 3})
	if _, err = svc.Decide(context.Background(), revItem, send(stationA)); !errors.Is(err, ErrNotReviewable) || err.Error() != "item is not awaiting review" {
		t.Fatal(err)
	}
	m.add(State{ID: revItem, StationID: &stationC, Status: statusAwaitingReview, CurrentVersion: 2, OpenQuestions: 3})
	for _, target := range []string{stationC, "nope", "station-d"} {
		if _, err = svc.Decide(context.Background(), revItem, send(target)); invalidMessage(err) != "target must be an earlier station on the line" {
			t.Fatalf("%s %v", target, err)
		}
	}
	cases := []struct {
		rule, target, outdate string
		err                   error
	}{
		{"any_earlier", stationA, stationB + "," + stationC + ",station-d", nil},
		{"any_earlier", stationB, stationC + ",station-d", nil},
		{"previous_only", stationB, stationC + ",station-d", nil},
		{"previous_only", stationA, "", ErrSendBackNotAllowed},
		{"none", stationB, "", ErrSendBackNotAllowed},
		{"sideways", stationB, "", ErrSendBackNotAllowed},
	}
	for _, tc := range cases {
		m.rule = tc.rule
		m.add(State{ID: revItem, StationID: &stationC, Status: statusAwaitingReview, CurrentVersion: 2, OpenQuestions: 3})
		got, err = svc.Decide(context.Background(), revItem, send(tc.target))
		if tc.err != nil {
			if err == nil || !errors.Is(err, tc.err) {
				t.Fatalf("%s %s %v", tc.rule, tc.target, err)
			}
			continue
		}
		p := last(m)
		if err != nil || got.Status != statusChangesRequested || got.StationID == nil || *got.StationID != tc.target || m.sent != stationC || p.Decision != decisionSentBack || p.StationID != stationC || p.MessageStationID != tc.target || p.TargetStationID == nil || *p.TargetStationID != tc.target || strings.Join(p.Outdate, ",") != tc.outdate || p.NextStationID != tc.target || p.NextStatus != statusChangesRequested || p.Body != "Sent back from station "+stationC+" after v2.\n\nfix it" {
			t.Fatalf("%s %v %+v", tc.rule, err, p)
		}
	}
	sends, lines = m.sends, m.lines
	m.line = []string{stationA, stationB}
	m.add(ready(1))
	if _, err = svc.Decide(context.Background(), revItem, Input{UserID: userAda, Decision: DecisionApprove}); err != nil || m.sends != sends || m.lines != lines+1 || last(m).MessageStationID != stationA || last(m).Outdate != nil || last(m).TargetStationID != nil || last(m).Decision != decisionApproved {
		t.Fatalf("approve %v %+v", err, last(m))
	}
}

func TestApproveAndSendBackStayOnOwnLine(t *testing.T) {
	const (
		mainLine   = "main"
		groundLine = "ground"
		spec       = "station-spec"
		proposal   = "station-proposal"
		build      = "station-build"
		release    = "station-release"
	)
	m := newMem()
	m.names[userAda] = "Ada"
	m.catalog = []stations.Station{
		{ID: spec, LineID: mainLine, Position: 1},
		{ID: proposal, LineID: mainLine, Position: 2},
		{ID: build, LineID: groundLine, Position: 1},
		{ID: release, LineID: groundLine, Position: 2},
	}
	svc := New(m, m, m)
	note := "fix it"

	m.add(State{ID: revItem, StationID: ptr(build), Status: statusAwaitingReview, CurrentVersion: 1})
	got, err := svc.Decide(context.Background(), revItem, Input{UserID: userAda, Decision: DecisionApprove})
	if err != nil || got.Status != statusInProgress || got.StationID == nil || *got.StationID != release {
		t.Fatalf("approve build %v %+v", err, got)
	}

	m.add(State{ID: revItem, StationID: ptr(release), Status: statusAwaitingReview, CurrentVersion: 1})
	got, err = svc.Decide(context.Background(), revItem, Input{UserID: userAda, Decision: DecisionApprove})
	if err != nil || got.Status != statusDone || got.StationID == nil || *got.StationID != release {
		t.Fatalf("approve release %v %+v", err, got)
	}

	m.rule = "any_earlier"
	m.add(State{ID: revItem, StationID: ptr(release), Status: statusAwaitingReview, CurrentVersion: 1})
	if _, err = svc.Decide(context.Background(), revItem, Input{UserID: userAda, Decision: DecisionSendBack, Comment: &note, TargetStationID: ptr(proposal)}); !errors.Is(err, ErrSendBackNotAllowed) {
		t.Fatalf("other line %v", err)
	}
	got, err = svc.Decide(context.Background(), revItem, Input{UserID: userAda, Decision: DecisionSendBack, Comment: &note, TargetStationID: ptr(build)})
	if err != nil || got.Status != statusChangesRequested || got.StationID == nil || *got.StationID != build {
		t.Fatalf("same line %v %+v", err, got)
	}
	if p := last(m); strings.Join(p.Outdate, ",") != release {
		t.Fatalf("outdate %+v", p)
	}

	m.add(State{ID: revItem, StationID: ptr(release), Status: statusAwaitingReview, CurrentVersion: 1})
	if _, err = svc.Decide(context.Background(), revItem, Input{UserID: userAda, Decision: DecisionSendBack, Comment: &note, TargetStationID: ptr(release)}); invalidMessage(err) != "target must be an earlier station on the line" {
		t.Fatalf("same station %v", err)
	}

	m.add(State{ID: revItem, StationID: ptr(spec), Status: statusAwaitingReview, CurrentVersion: 1})
	got, err = svc.Decide(context.Background(), revItem, Input{UserID: userAda, Decision: DecisionApprove})
	if err != nil || got.Status != statusInProgress || got.StationID == nil || *got.StationID != proposal {
		t.Fatalf("first line %v %+v", err, got)
	}
}

func TestApproveIgnoresProjectLine(t *testing.T) {
	m := newMem()
	m.names[userAda] = "Ada"
	m.catalog = []stations.Station{
		{ID: "station-spec", LineID: "main", Position: 1},
		{ID: "station-build", LineID: "ground", Position: 1},
		{ID: "station-release", LineID: "ground", Position: 2},
	}
	svc := New(m, m, m)
	build := "station-build"
	m.add(State{ID: revItem, StationID: &build, Status: statusAwaitingReview, CurrentVersion: 1})
	m.rec.Project = nil
	got, err := svc.Decide(context.Background(), revItem, Input{UserID: userAda, Decision: DecisionApprove})
	if err != nil || got.StationID == nil || *got.StationID != "station-release" || got.Status != statusInProgress {
		t.Fatalf("%v %+v", err, got)
	}
}

func ptr(s string) *string { return &s }

func TestInspectionGate(t *testing.T) {
	note := "fix"
	blocking := stations.Inspector{Enabled: true, BlocksApproval: true}
	cases := []struct {
		name            string
		in              Input
		open, majors    int
		insp            stations.Inspector
		inspErr         error
		want            error
		status, station string
		at              string
		called          bool
	}{
		{"major", Input{UserID: userAda, Decision: DecisionApprove}, 0, 2, blocking, nil, ErrInspectionBlocking, "", stationA, stationA, true},
		{"minor", Input{UserID: userAda, Decision: DecisionApprove}, 0, 0, blocking, nil, nil, statusInProgress, stationB, stationA, true},
		{"blocks off", Input{UserID: userAda, Decision: DecisionApprove}, 0, 4, stations.Inspector{Enabled: true}, nil, nil, statusInProgress, stationB, stationA, true},
		{"disabled", Input{UserID: userAda, Decision: DecisionApprove}, 0, 4, stations.Inspector{}, nil, nil, statusInProgress, stationB, stationA, true},
		{"404", Input{UserID: userAda, Decision: DecisionApprove}, 0, 4, blocking, stations.ErrNotFound, nil, statusInProgress, stationB, stationA, true},
		{"down", Input{UserID: userAda, Decision: DecisionApprove}, 0, 4, blocking, errors.New("down"), nil, "", "", "", true},
		{"questions", Input{UserID: userAda, Decision: DecisionApprove}, 3, 4, blocking, nil, ErrOpenQuestions, "", stationA, stationA, true},
		{"request", Input{UserID: userAda, Decision: DecisionRequestChanges, Comment: &note}, 3, 4, blocking, nil, nil, statusChangesRequested, stationA, "", false},
		{"send", Input{UserID: userAda, Decision: DecisionSendBack, Comment: &note, TargetStationID: &stationA}, 3, 4, blocking, nil, nil, statusChangesRequested, stationA, stationB, false},
	}
	m := newMem()
	m.names[userAda] = "Ada"
	m.line = []string{stationA, stationB}
	svc := New(m, m, m)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st := ready(1)
			st.OpenQuestions, st.BlockingInspections = tc.open, tc.majors
			if tc.at != "" {
				st.StationID = &tc.at
			}
			m.add(st)
			m.inspector, m.inspectErr = tc.insp, tc.inspErr
			before, decides := m.inspects, m.decides
			got, err := svc.Decide(context.Background(), revItem, tc.in)
			if tc.called != (m.inspects == before+1) {
				t.Fatalf("calls %d", m.inspects-before)
			}
			if tc.inspErr != nil && !errors.Is(tc.inspErr, stations.ErrNotFound) {
				if !errors.Is(err, tc.inspErr) || m.decides != decides {
					t.Fatal(err)
				}
				return
			}
			if tc.want != nil {
				if !errors.Is(err, tc.want) {
					t.Fatal(err)
				}
				return
			}
			if err != nil || got.Status != tc.status || got.StationID == nil || *got.StationID != tc.station {
				t.Fatalf("%v %+v", err, got)
			}
		})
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
	sendErr              error
	rule, sent           string
	line                 []string
	catalog              []stations.Station
	gets, lookups, lines int
	decides, sends       int
	plans                []Plan
	looked               []string
	inspector            stations.Inspector
	inspectErr           error
	inspects             int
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
	list, err := m.Stations(context.Background())
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(list))
	for i, station := range list {
		ids[i] = station.ID
	}
	return ids, nil
}

func (m *mem) Stations(context.Context) ([]stations.Station, error) {
	m.lines++
	if m.lineErr != nil {
		return nil, m.lineErr
	}
	if m.catalog != nil {
		return append([]stations.Station{}, m.catalog...), nil
	}
	out := make([]stations.Station, len(m.line))
	for i, id := range m.line {
		out[i] = stations.Station{ID: id, Position: i + 1}
	}
	return out, nil
}

func (m *mem) Inspector(context.Context, string) (stations.Inspector, error) {
	m.inspects++
	if m.inspectErr != nil {
		return stations.Inspector{}, m.inspectErr
	}
	return m.inspector, nil
}

func (m *mem) SendBack(_ context.Context, id string) (string, error) {
	m.sends++
	m.sent = id
	if m.sendErr != nil {
		return "", m.sendErr
	}
	if m.rule == "" {
		return "any_earlier", nil
	}
	return m.rule, nil
}
