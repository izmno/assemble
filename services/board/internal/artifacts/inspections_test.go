package artifacts

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Izmno/assemble/services/board/internal/stations" // pragma: allowlist secret
)

func TestSubmitInspector(t *testing.T) {
	other := "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	down := errors.New("stations down")
	cases := []struct {
		name    string
		client  bool
		enabled bool
		serr    error
		inbox   bool
		useLock bool
		lock    *string
		status  string
		want    error
		calls   int
		stored  bool
	}{
		{"nil", false, false, nil, false, false, nil, "awaiting_review", nil, 0, true},
		{"disabled", true, false, nil, false, false, nil, "awaiting_review", nil, 1, true},
		{"enabled", true, true, nil, false, false, nil, StatusInspecting, nil, 1, true},
		{"404", true, true, stations.ErrNotFound, false, false, nil, "awaiting_review", nil, 1, true},
		{"error", true, true, down, false, false, nil, statusInProgress, down, 1, false},
		{"race", true, true, nil, false, true, &other, statusInProgress, ErrNotAccepting, 1, false},
		{"inbox", true, true, nil, true, false, nil, statusInProgress, ErrNoStations, 0, false},
	}
	when := time.Date(2026, 12, 13, 1, 2, 3, 4000, time.UTC)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := newMem()
			m.names[userAda] = "Ada"
			var st *string
			if !tc.inbox {
				st = &station
			}
			m.add(itemID, st, statusInProgress)
			m.inspector.Enabled = tc.enabled
			m.inspectErr = tc.serr
			m.useLock, m.lockStation = tc.useLock, tc.lock
			svc := ready(m, m)
			if tc.client {
				svc.SetStations(m)
			}
			svc.SetClock(func() time.Time { return when })
			_, err := svc.Create(context.Background(), itemID, Input{UserID: userAda, Content: "v"})
			if tc.want != nil && !errors.Is(err, tc.want) || tc.want == nil && err != nil || m.items[itemID].Status != tc.status || len(m.rows) == 0 != !tc.stored || m.inspects != tc.calls {
				t.Fatalf("%v status %s rows %d calls %d", err, m.items[itemID].Status, len(m.rows), m.inspects)
			}
			if tc.stored && !m.statusAt.Equal(when.Truncate(time.Microsecond)) || tc.calls == 1 && m.inspected != station || tc.name == "error" && m.submits != 0 {
				t.Fatalf("at %s station %s submits %d", m.statusAt, m.inspected, m.submits)
			}
		})
	}
}

func TestInspectRejects(t *testing.T) {
	long := strings.Repeat("á", maxFindingRunes+1)
	many := make([]Finding, maxFindings+1)
	for i := range many {
		many[i] = Finding{Text: "x", Severity: SeverityMinor}
	}
	blank := " \t "
	cases := []struct {
		version int
		in      InspectionInput
		want    string
	}{
		{0, InspectionInput{}, "version must be a positive integer"},
		{maxVersion + 1, InspectionInput{UserID: userAda, Kind: KindHuman, Verdict: VerdictPass}, "version must be a positive integer"},
		{1, InspectionInput{Kind: KindHuman, Verdict: VerdictPass}, "user is required"},
		{1, InspectionInput{UserID: userAda, Kind: "Human", Verdict: VerdictPass}, "kind must be human or agent"},
		{1, InspectionInput{UserID: userAda, Kind: KindAgent}, "verdict must be pass or findings"},
		{1, InspectionInput{UserID: userAda, Kind: KindHuman, Verdict: VerdictPass, Findings: many}, "findings must have at most 50 entries"},
		{1, InspectionInput{UserID: userAda, Kind: KindHuman, Verdict: VerdictPass, Findings: []Finding{{Text: "  ", Severity: SeverityMinor}}}, "finding text is required"},
		{1, InspectionInput{UserID: userAda, Kind: KindHuman, Verdict: VerdictFindings, Findings: []Finding{{Text: long}}}, "finding text must be at most 2000 characters"},
		{1, InspectionInput{UserID: userAda, Kind: KindHuman, Verdict: VerdictPass, Findings: []Finding{{Text: "x", Severity: "low"}}}, "severity must be minor or major"},
		{1, InspectionInput{UserID: userAda, Kind: KindHuman, Verdict: VerdictFindings, Findings: []Finding{}}, "a findings verdict needs at least one finding"},
		{1, InspectionInput{UserID: userAda, Kind: KindHuman, Verdict: VerdictPass, Findings: []Finding{{Text: "x", Severity: SeverityMajor}}}, "a pass cannot have a major finding"},
		{1, InspectionInput{UserID: userAda, Kind: KindHuman, Verdict: VerdictPass, Summary: &long}, "summary must be at most 2000 characters"},
		{1, InspectionInput{UserID: userAda, Kind: KindHuman, Verdict: VerdictPass, Summary: &blank, Findings: []Finding{{Text: " ", Severity: "bad"}}}, "finding text is required"},
	}
	m := newMem()
	svc := ready(m, m)
	for _, tc := range cases {
		_, err := svc.Inspect(context.Background(), "missing", tc.version, tc.in)
		if invalidMessage(err) != tc.want || m.exists != 0 || m.lookups != 0 || m.inspectCalls != 0 {
			t.Fatalf("%q -> %v exists %d", tc.want, err, m.exists)
		}
	}
}

func TestInspectStores(t *testing.T) {
	const grace = "user-grace"
	m := newMem()
	m.names[userAda], m.names[grace] = "Ada", "Grace"
	m.add(itemID, &station, statusInProgress)
	docs := &stubDocs{}
	m.rows = []Record{referencedRow(Record{ItemID: itemID, StationID: station, Version: 1, Type: TypeText, Status: StatusCurrent, Content: "body", UserID: userAda}, docs)}
	svc := New(m, m)
	svc.SetDocs(docs)
	when := time.Date(2026, 12, 13, 4, 5, 6, 0, time.UTC)
	var n int
	svc.SetClock(func() time.Time {
		n++
		return when.Add(time.Duration(n) * time.Millisecond)
	})
	pass := InspectionInput{UserID: userAda, Kind: KindHuman, Verdict: VerdictPass}
	for _, closed := range []struct {
		station *string
		status  string
	}{{&station, statusInProgress}, {&station, "done"}, {&station, "rejected"}, {nil, StatusInspecting}} {
		m.add(itemID, closed.station, closed.status)
		if _, err := svc.Inspect(context.Background(), itemID, 1, pass); !errors.Is(err, ErrNotInspectable) || err.Error() != "item is not open for inspection" || len(m.bodies) != 0 {
			t.Fatalf("%s %v", closed.status, err)
		}
	}
	m.add(itemID, &station, StatusInspecting)
	if _, err := svc.Inspect(context.Background(), itemID, 2, pass); !errors.Is(err, ErrNotFound) || len(m.bodies) != 0 {
		t.Fatal(err)
	}
	m.rows[0].Status = StatusSuperseded
	if _, err := svc.Inspect(context.Background(), itemID, 1, pass); !errors.Is(err, ErrNotInspectable) || err.Error() != "only the current version can be inspected" || len(m.bodies) != 0 {
		t.Fatal(err)
	}
	m.rows[0].Status = StatusCurrent
	summary := "  ship it  "
	findings := []Finding{{Text: " leak ", Severity: SeverityMajor}, {Text: " nit ", Severity: SeverityMinor}}
	got, err := svc.Inspect(context.Background(), itemID, 1, InspectionInput{UserID: userAda, Kind: KindHuman, Verdict: VerdictFindings, Findings: findings, Summary: &summary})
	firstAt := when.Add(time.Millisecond)
	if err != nil || got.CreatedBy != "Ada" || len(got.Inspections) != 1 || got.Inspections[0].Summary == nil || *got.Inspections[0].Summary != "ship it" || got.Inspections[0].Findings[0].Text != "leak" || m.items[itemID].Status != statusAwaitingReview || !m.statusAt.Equal(firstAt) || m.bodies[0] != "Inspection of v1 (human): findings.\n\nship it\n\n- major: leak\n- minor: nit" {
		t.Fatalf("%v %+v %q", err, got, m.bodies)
	}
	blank := " \t "
	second, err := svc.Inspect(context.Background(), itemID, 1, InspectionInput{UserID: grace, Kind: KindAgent, Verdict: VerdictPass, Findings: []Finding{{Text: "nit", Severity: SeverityMinor}}, Summary: &blank})
	if err != nil || !m.statusAt.Equal(firstAt) || len(second.Inspections) != 2 || second.Inspections[1].Summary != nil || m.bodies[1] != "Inspection of v1 (agent): pass.\n\n- minor: nit" {
		t.Fatal(err)
	}
	third, err := svc.Inspect(context.Background(), itemID, 1, pass)
	if err != nil || third.Inspections[0].UserID != grace || len(m.kept) != 3 || m.bodies[2] != "Inspection of v1 (human): pass." {
		t.Fatal(err)
	}
	read, err := svc.Get(context.Background(), itemID, station, 1)
	if err != nil || read.Inspections[0].By != "Grace" || read.Inspections[1].By != "Ada" || len(m.asked) != 2 {
		t.Fatalf("%v %v", err, m.asked)
	}
	m.failNamesAfter = m.lookups + 2
	degraded, err := svc.Inspect(context.Background(), itemID, 1, pass)
	m.failNamesAfter = 0
	if err != nil || degraded.CreatedBy != "" || degraded.Inspections[0].By != "" {
		t.Fatal(err)
	}
	huge := strings.Repeat("á", maxFindingRunes)
	big := make([]Finding, 6)
	for i := range big {
		big[i] = Finding{Text: huge, Severity: SeverityMinor}
	}
	if _, err = svc.Inspect(context.Background(), itemID, 1, InspectionInput{UserID: grace, Kind: KindHuman, Verdict: VerdictFindings, Findings: big}); err != nil || utf8.RuneCountInString(m.bodies[len(m.bodies)-1]) != maxBodyRunes || !strings.HasSuffix(m.bodies[len(m.bodies)-1], "…(truncated)") {
		t.Fatal(err)
	}
}
