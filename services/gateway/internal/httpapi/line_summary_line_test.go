package httpapi_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/gateway/internal/auth"                // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/board"               // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/httpapi"             // pragma: allowlist secret
	gwstations "github.com/Izmno/assemble/services/gateway/internal/stations" // pragma: allowlist secret
)

const (
	firstLineID     = "6f1c2a90-4b8e-4d31-9c7a-1e5d8f0a2b46"
	secondLineID    = "5b7e0000-0000-4000-8000-000000000001"
	emptyStationsID = "5b7e0000-0000-4000-8000-000000000002"
	unknownSummary  = "9f9f0000-0000-4000-8000-000000000099"
	buildStation    = "5b7e0000-0000-4000-8000-000000000011"
	releaseStation  = "5b7e0000-0000-4000-8000-000000000012"
	linedProjectID  = "7a31c0b4-6c2a-4f0a-9d1e-2b7a6c8d9e10"
	firstProjectID  = "7a31c0b4-6c2a-4f0a-9d1e-2b7a6c8d9e11"
)

func TestGTW_SUM_01_SummaryOfOneLine(t *testing.T) {
	srv := twoLineSummaryGateway(t, twoLineStations(), withUsers(&fakeBoard{}), linedSummaryProjects())
	got, raw := readSummaryQuery(t, srv, "days=7&lineId="+secondLineID)
	if len(got.Stations) != 2 || got.Stations[0].StationId != buildStation || got.Stations[1].StationId != releaseStation {
		t.Fatalf("GTW-SUM-01 stations %s", raw)
	}
}

func TestGTW_SUM_02_WithoutLineUsesTheFirstLine(t *testing.T) {
	srv := twoLineSummaryGateway(t, twoLineStations(), withUsers(&fakeBoard{}), linedSummaryProjects())
	got, raw := readSummary(t, srv)
	if len(got.Stations) != 3 || got.Stations[0].StationId != stationFrom || got.Stations[1].StationId != stationMid || got.Stations[2].StationId != stationTo {
		t.Fatalf("GTW-SUM-02 stations %s", raw)
	}
}

func TestGTW_SUM_03_WaitingInboxItemsOfThisLine(t *testing.T) {
	second := secondLineID
	items := withUsers(&fakeBoard{items: []board.Item{
		{ID: "a", Number: 1, Status: "in_progress"},
		{ID: "b", Number: 2, Status: "in_progress"},
		{ID: "c", Number: 3, Status: "in_progress", Project: &board.ItemProject{ID: firstProjectID, Name: "Main"}},
		{ID: "d", Number: 4, Status: "in_progress", Project: &board.ItemProject{ID: linedProjectID, Name: "Groundwork"}},
		{ID: "e", Number: 5, Status: "in_progress", Project: &board.ItemProject{ID: linedProjectID, Name: "Groundwork"}},
	}})
	srv := twoLineSummaryGateway(t, twoLineStations(), items, linedSummaryProjects())

	got, raw := readSummaryQuery(t, srv, "lineId="+second)
	if got.Inbox.Waiting != 2 {
		t.Fatalf("GTW-SUM-03 second line waiting %d %s", got.Inbox.Waiting, raw)
	}
	got, raw = readSummary(t, srv)
	if got.Inbox.Waiting != 3 {
		t.Fatalf("GTW-SUM-03 first line waiting %d %s", got.Inbox.Waiting, raw)
	}
}

func TestGTW_SUM_04_ClaimedInboxItemOnStartLine(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	live := now.Add(20 * time.Minute)
	items := withUsers(&fakeBoard{items: []board.Item{
		{ID: "held", Number: 12, Status: "in_progress", Project: &board.ItemProject{ID: linedProjectID, Name: "Groundwork"}, Claim: &board.Claim{By: "Ada Lovelace", Role: "builder", ExpiresAt: live}},
	}})
	srv := twoLineClockGateway(t, now, twoLineStations(), items, linedSummaryProjects())

	got, raw := readSummaryQuery(t, srv, "lineId="+secondLineID)
	if len(got.Stations) != 2 || len(got.Stations[0].Working) != 1 || got.Stations[0].Working[0].ItemId != "held" || got.Stations[0].Counts.InProgress != 0 {
		t.Fatalf("GTW-SUM-04 second line %s", raw)
	}
	got, raw = readSummary(t, srv)
	if len(got.Stations) != 3 || len(got.Stations[0].Working) != 0 {
		t.Fatalf("GTW-SUM-04 first line %s", raw)
	}
}

func TestGTW_SUM_05_SendBacksOfThisLine(t *testing.T) {
	items := withUsers(&fakeBoard{
		decPages: []board.DecisionPage{{Decisions: []board.Decision{
			{Decision: "send_back", StationID: releaseStation, TargetStationID: sp(buildStation)},
			{Decision: "send_back", StationID: stationTo, TargetStationID: sp(stationFrom)},
		}}},
	})
	srv := twoLineSummaryGateway(t, twoLineStations(), items, linedSummaryProjects())

	got, raw := readSummary(t, srv)
	if len(got.SendBacks) != 1 || got.SendBacks[0].FromStationId != stationTo || got.SendBacks[0].ToStationId != stationFrom {
		t.Fatalf("GTW-SUM-05 first line %s", raw)
	}
	items.decAt = 0
	got, raw = readSummaryQuery(t, srv, "lineId="+secondLineID)
	if len(got.SendBacks) != 1 || got.SendBacks[0].FromStationId != releaseStation || got.SendBacks[0].ToStationId != buildStation {
		t.Fatalf("GTW-SUM-05 second line %s", raw)
	}
}

func TestGTW_SUM_06_UnknownLine(t *testing.T) {
	srv := twoLineSummaryGateway(t, twoLineStations(), withUsers(&fakeBoard{}), linedSummaryProjects())
	resp := keyCall(t, srv, http.MethodGet, "/api/line/summary?lineId="+unknownSummary, "", "", "", "sess")
	if resp.StatusCode != http.StatusNotFound {
		resp.Body.Close()
		t.Fatalf("GTW-SUM-06 status %d", resp.StatusCode)
	}
	assertExactError(t, resp, "not_found", "line not found")
}

func TestGTW_SUM_07_LineWithoutStations(t *testing.T) {
	line := twoLineStations()
	line.lines = append(line.lines, gwstations.Line{ID: emptyStationsID, Name: "Empty", CreatedAt: time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)})
	line.lineRows[emptyStationsID] = []gwstations.Station{}
	emptyProject := "7a31c0b4-6c2a-4f0a-9d1e-2b7a6c8d9e12"
	emptyLine := emptyStationsID
	projects := linedSummaryProjects()
	projects.list = append(projects.list, board.Project{ID: emptyProject, Name: "Empty", LineID: &emptyLine, CreatedAt: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)})
	items := withUsers(&fakeBoard{items: []board.Item{
		{ID: "wait", Number: 1, Status: "in_progress", Project: &board.ItemProject{ID: emptyProject, Name: "Empty"}},
		{ID: "other", Number: 2, Status: "in_progress"},
	}})
	srv := twoLineSummaryGateway(t, line, items, projects)
	got, raw := readSummaryQuery(t, srv, "lineId="+emptyStationsID)
	if len(got.Stations) != 0 || len(got.SendBacks) != 0 || got.Inbox.Waiting != 1 {
		t.Fatalf("GTW-SUM-07 %s", raw)
	}
}

func TestGTW_SUM_08_DaysAndFieldsStay(t *testing.T) {
	srv := twoLineSummaryGateway(t, twoLineStations(), withUsers(&fakeBoard{}), linedSummaryProjects())
	resp := keyCall(t, srv, http.MethodGet, "/api/line/summary?days=31&lineId="+secondLineID, "", "", "", "sess")
	if resp.StatusCode != http.StatusBadRequest {
		resp.Body.Close()
		t.Fatalf("GTW-SUM-08 status %d", resp.StatusCode)
	}
	assertExactError(t, resp, "invalid_request", daysMessage)

	got, raw := readSummaryQuery(t, srv, "days=7&lineId="+secondLineID)
	if got.Stations == nil || got.SendBacks == nil || got.Inbox.Waiting != 0 {
		t.Fatalf("GTW-SUM-08 fields %s", raw)
	}
	if len(got.Stations) != 2 || got.Stations[0].Working == nil {
		t.Fatalf("GTW-SUM-08 station fields %s", raw)
	}
}

func twoLineStations() *fakeStations {
	when := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	first := summaryStations()
	for i := range first {
		first[i].LineID = firstLineID
	}
	second := []gwstations.Station{
		{ID: buildStation, LineID: secondLineID, Name: "Build", Position: 1, CreatedAt: when},
		{ID: releaseStation, LineID: secondLineID, Name: "Release", Position: 2, CreatedAt: when},
	}
	return &fakeStations{
		rows: first,
		lines: []gwstations.Line{
			{ID: firstLineID, Name: "Main line", CreatedAt: when},
			{ID: secondLineID, Name: "Groundwork line", CreatedAt: when},
		},
		lineRows: map[string][]gwstations.Station{
			firstLineID:  first,
			secondLineID: second,
		},
	}
}

func linedSummaryProjects() *fakeProjects {
	line := secondLineID
	return &fakeProjects{list: []board.Project{
		{ID: linedProjectID, Name: "Groundwork", LineID: &line, CreatedAt: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)},
		{ID: firstProjectID, Name: "Main", CreatedAt: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)},
	}}
}

func twoLineSummaryGateway(t *testing.T, line *fakeStations, items *fakeBoard, projects *fakeProjects) *httptest.Server {
	t.Helper()
	h := httpapi.New(&fakeOIDC{}, adaUser(), line, items, auth.Cookies{
		SessionName: "assemble_session",
		TxnName:     "assemble_oidc",
		Secret:      []byte("0123456789abcdef0123456789abcdef"),
		Secure:      false,
	}, nil, nil).WithProjects(projects)
	srv := httptest.NewServer(httpapi.Router(h))
	t.Cleanup(srv.Close)
	return srv
}

func twoLineClockGateway(t *testing.T, now time.Time, line *fakeStations, items *fakeBoard, projects *fakeProjects) *httptest.Server {
	t.Helper()
	h := httpapi.New(&fakeOIDC{}, adaUser(), line, items, auth.Cookies{
		SessionName: "assemble_session",
		TxnName:     "assemble_oidc",
		Secret:      []byte("0123456789abcdef0123456789abcdef"),
		Secure:      false,
	}, nil, nil).WithProjects(projects).WithClock(func() time.Time { return now })
	srv := httptest.NewServer(httpapi.Router(h))
	t.Cleanup(srv.Close)
	return srv
}

func readSummaryQuery(t *testing.T, srv *httptest.Server, query string) (httpapi.LineSummary, string) {
	t.Helper()
	resp := keyCall(t, srv, http.MethodGet, "/api/line/summary?"+query, "", "", "", "sess")
	raw := readBody(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("%d %s", resp.StatusCode, raw)
	}
	var got httpapi.LineSummary
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatal(err)
	}
	return got, raw
}
