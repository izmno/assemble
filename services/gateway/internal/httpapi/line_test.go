package httpapi_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/gateway/internal/board"               // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/httpapi"             // pragma: allowlist secret
	gwstations "github.com/Izmno/assemble/services/gateway/internal/stations" // pragma: allowlist secret
)

const (
	stationFrom = "4f1c0000-0000-4000-8000-000000000001"
	stationMid  = "7a200000-0000-4000-8000-000000000002"
	stationTo   = "9b000000-0000-4000-8000-000000000003"
	stationGone = "11111111-1111-4111-8111-111111111111"
	daysMessage = "days must be an integer from 1 to 30"
)

func TestLineSummary(t *testing.T) {
	from, mid, to, gone := stationFrom, stationMid, stationTo, stationGone
	c2 := "c2"
	items := &fakeBoard{
		items: []board.Item{
			{StationID: &from, Status: "in_progress"},
			{StationID: &from, Status: "in_progress"},
			{StationID: &from, Status: "changes_requested"},
			{StationID: &from, Status: "archived"},
			{StationID: &to, Status: "inspecting"},
			{StationID: &to, Status: "awaiting_review"},
			{StationID: &to, Status: "awaiting_review"},
			{StationID: &to, Status: "awaiting_review"},
			{Status: "in_progress"},
			{StationID: &gone, Status: "done"},
		},
		decPages: []board.DecisionPage{
			{NextCursor: &c2, Decisions: []board.Decision{
				{Decision: "send_back", StationID: to, TargetStationID: &from},
				{Decision: "send_back", StationID: from, TargetStationID: &to},
				{Decision: "send_back", StationID: from},
				{Decision: "send_back", StationID: gone, TargetStationID: &from},
				{Decision: "send_back", StationID: to, TargetStationID: &gone},
				{Decision: "approve", StationID: mid, TargetStationID: &from},
			}},
			{Decisions: []board.Decision{
				{Decision: "send_back", StationID: to, TargetStationID: &from},
				{Decision: "send_back", StationID: from, TargetStationID: &mid},
				{Decision: "send_back", StationID: mid, TargetStationID: &from},
			}},
		},
	}
	items.userIDs = make([]string, len(items.items))
	line := &fakeStations{rows: summaryStations()}
	start := time.Now().UTC()
	srv := keyGateway(t, adaUser(), line, items, nil)
	resp := keyCall(t, srv, http.MethodGet, "/api/line/summary", "", "", "", "sess")
	raw := readBody(t, resp)
	end := time.Now().UTC()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("%d %s", resp.StatusCode, raw)
	}
	var got httpapi.LineSummary
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatal(err)
	}
	if got.Stations == nil || got.SendBacks == nil || strings.Contains(raw, `"stations":null`) || strings.Contains(raw, `"sendBacks":null`) {
		t.Fatalf("null array %s", raw)
	}
	wantCounts := []httpapi.LineCounts{
		{InProgress: 3, ChangesRequested: 1},
		{},
		{Inspecting: 1, AwaitingReview: 3},
	}
	if len(got.Stations) != 3 {
		t.Fatalf("stations %+v", got.Stations)
	}
	for i, id := range []string{from, mid, to} {
		if got.Stations[i].StationId != id || got.Stations[i].Counts != wantCounts[i] {
			t.Fatalf("station %d %+v", i, got.Stations[i])
		}
	}
	wantBacks := []httpapi.SendBackCount{
		{FromStationId: from, ToStationId: mid, Count: 1},
		{FromStationId: from, ToStationId: to, Count: 1},
		{FromStationId: mid, ToStationId: from, Count: 1},
		{FromStationId: to, ToStationId: from, Count: 2},
	}
	if len(got.SendBacks) != len(wantBacks) {
		t.Fatalf("backs %+v", got.SendBacks)
	}
	for i, want := range wantBacks {
		if got.SendBacks[i] != want {
			t.Fatalf("back %d %+v", i, got.SendBacks[i])
		}
	}
	if len(items.decIn) != 2 || items.decIn[0].Decision != "send_back" || items.decIn[0].Cursor != nil || items.decIn[1].Cursor == nil || *items.decIn[1].Cursor != c2 {
		t.Fatalf("calls %+v", items.decIn)
	}
	if !near(items.decIn[0].Since, start, end, 7) || !near(items.decIn[1].Since, start, end, 7) {
		t.Fatalf("since %s", items.decIn[0].Since)
	}
}

func TestLineSummaryDays(t *testing.T) {
	for _, days := range []int{1, 30} {
		items := &fakeBoard{}
		line := &fakeStations{rows: summaryStations()[:1]}
		start := time.Now().UTC()
		srv := keyGateway(t, adaUser(), line, items, nil)
		resp := keyCall(t, srv, http.MethodGet, "/api/line/summary?days="+strconv.Itoa(days), "", "", "", "sess")
		raw := readBody(t, resp)
		end := time.Now().UTC()
		var got httpapi.LineSummary
		if resp.StatusCode != http.StatusOK || json.Unmarshal([]byte(raw), &got) != nil || len(got.Stations) != 1 || got.Stations[0].Counts != (httpapi.LineCounts{}) || got.SendBacks == nil || len(got.SendBacks) != 0 {
			t.Fatalf("days %d %d %s", days, resp.StatusCode, raw)
		}
		if len(items.decIn) != 1 || items.decIn[0].Decision != "send_back" || items.decIn[0].Cursor != nil || !near(items.decIn[0].Since, start, end, days) {
			t.Fatalf("days %d calls %+v", days, items.decIn)
		}
	}

	items := &fakeBoard{fail: errors.New("items down"), decErr: errors.New("decisions down")}
	line := &fakeStations{listErr: errors.New("stations down")}
	srv := keyGateway(t, adaUser(), line, items, nil)
	for _, q := range []string{"days=0", "days=31", "days=-1", "days=abc", "days=1.5", "days=", "days=1&days=2"} {
		resp := keyCall(t, srv, http.MethodGet, "/api/line/summary?"+q, "", "", "", "sess")
		if resp.StatusCode != http.StatusBadRequest {
			resp.Body.Close()
			t.Fatalf("%s %d", q, resp.StatusCode)
		}
		assertExactError(t, resp, "invalid_request", daysMessage)
	}
	if items.lists != 0 || len(items.decIn) != 0 {
		t.Fatalf("lists %d decisions %d", items.lists, len(items.decIn))
	}

	line = &fakeStations{rows: []gwstations.Station{}}
	items = &fakeBoard{
		items:    []board.Item{{StationID: sp(stationFrom), Status: "done"}},
		userIDs:  []string{""},
		decPages: []board.DecisionPage{{Decisions: []board.Decision{{Decision: "send_back", StationID: stationFrom, TargetStationID: sp(stationMid)}}}},
	}
	srv = keyGateway(t, adaUser(), line, items, nil)
	resp := keyCall(t, srv, http.MethodGet, "/api/line/summary", "", "", "", "sess")
	raw := readBody(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(raw, `"stations":[]`) || !strings.Contains(raw, `"sendBacks":[]`) {
		t.Fatalf("empty %d %s", resp.StatusCode, raw)
	}
}

func TestLineSummaryAuth(t *testing.T) {
	line := &fakeStations{rows: summaryStations()[:1]}
	items := &fakeBoard{}
	srv := keyGateway(t, keyAccounts(), line, items, nil)
	ok := keyCall(t, srv, http.MethodGet, "/api/line/summary", "", bearer(apiKeySecret), "", "")
	raw := readBody(t, ok)
	if ok.StatusCode != http.StatusOK || strings.Contains(raw, apiKeySecret) {
		t.Fatalf("key %d %s", ok.StatusCode, raw)
	}
	lists, decisions := items.lists, len(items.decIn)
	line.listErr = errors.New("stations down")
	items.fail = errors.New("items down")
	none := keyCall(t, srv, http.MethodGet, "/api/line/summary", "", "", "", "")
	assertExactError(t, none, "unauthenticated", "authentication required")
	bad := keyCall(t, srv, http.MethodGet, "/api/line/summary", "", bearer("asm_"+strings.Repeat("b", 43)), "", "")
	if bad.Header.Get("WWW-Authenticate") != "Bearer" {
		bad.Body.Close()
		t.Fatalf("www %q", bad.Header.Get("WWW-Authenticate"))
	}
	assertExactError(t, bad, "unauthenticated", "invalid API key")
	for _, q := range []string{"days=abc", "days=1&days=2"} {
		resp := keyCall(t, srv, http.MethodGet, "/api/line/summary?"+q, "", "", "", "")
		if resp.StatusCode != http.StatusUnauthorized {
			resp.Body.Close()
			t.Fatalf("%s %d", q, resp.StatusCode)
		}
		assertExactError(t, resp, "unauthenticated", "authentication required")
	}
	if items.lists != lists || len(items.decIn) != decisions {
		t.Fatalf("upstream lists %d decisions %d", items.lists, len(items.decIn))
	}
}

func TestLineSummaryUpstreamErrors(t *testing.T) {
	same := "same"
	page := board.DecisionPage{
		NextCursor: &same,
		Decisions:  []board.Decision{{Decision: "send_back", StationID: stationFrom, TargetStationID: sp(stationMid)}},
	}
	cases := []struct {
		name string
		line *fakeStations
		item *fakeBoard
		op   string
		leak string
	}{
		{"stations", &fakeStations{listErr: errors.New("stations exploded")}, &fakeBoard{}, "list stations", "exploded"},
		{"items", &fakeStations{rows: summaryStations()}, &fakeBoard{fail: errors.New("items exploded")}, "list items", "exploded"},
		{"decisions", &fakeStations{rows: summaryStations()}, &fakeBoard{decErr: errors.New("decisions exploded")}, "list decisions", "exploded"},
		{"page", &fakeStations{rows: summaryStations()}, &fakeBoard{decPages: []board.DecisionPage{page}, decFail: 2, decErr: errors.New("page two down")}, "list decisions", "page two"},
		{"cursor", &fakeStations{rows: summaryStations()}, &fakeBoard{decPages: []board.DecisionPage{page, page}}, "list decisions", "repeated cursor"},
		{"bad request", &fakeStations{rows: summaryStations()}, &fakeBoard{decErr: &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "since must be an RFC 3339 timestamp"}}, "list decisions", "RFC 3339"},
	}
	for _, tc := range cases {
		var logs bytes.Buffer
		log := slog.New(slog.NewTextHandler(&logs, nil))
		srv := keyGateway(t, adaUser(), tc.line, tc.item, log)
		resp := keyCall(t, srv, http.MethodGet, "/api/line/summary", "", "", "", "sess")
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusInternalServerError || strings.Contains(string(body), tc.leak) || !strings.Contains(logs.String(), tc.op) || !strings.Contains(logs.String(), tc.leak) {
			t.Fatalf("%s %d %s log %s", tc.name, resp.StatusCode, body, logs.String())
		}
	}
}

func summaryStations() []gwstations.Station {
	when := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	ids := []string{stationFrom, stationMid, stationTo}
	out := make([]gwstations.Station, len(ids))
	for i, id := range ids {
		out[i] = gwstations.Station{ID: id, Name: "S", Position: i + 1, CreatedAt: when}
	}
	return out
}

func near(got, start, end time.Time, days int) bool {
	span := time.Duration(days) * 24 * time.Hour
	return !got.Before(start.Add(-span).Add(-time.Second)) && !got.After(end.Add(-span).Add(time.Second))
}

func sp(s string) *string { return &s }
