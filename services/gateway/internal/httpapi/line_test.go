package httpapi_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/gateway/internal/auth"                // pragma: allowlist secret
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
	if got.Stations == nil || got.SendBacks == nil || strings.Contains(raw, `"stations":null`) || strings.Contains(raw, `"sendBacks":null`) || strings.Contains(raw, `"working":null`) {
		t.Fatalf("null array %s", raw)
	}
	if got.Inbox.Waiting != 1 {
		t.Fatalf("inbox %+v", got.Inbox)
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
		if got.Stations[i].StationId != id || got.Stations[i].Counts != wantCounts[i] || got.Stations[i].Working == nil || len(got.Stations[i].Working) != 0 {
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
		if resp.StatusCode != http.StatusOK || json.Unmarshal([]byte(raw), &got) != nil || len(got.Stations) != 1 || got.Stations[0].Counts != (httpapi.LineCounts{}) || got.Stations[0].Working == nil || len(got.Stations[0].Working) != 0 || got.Inbox.Waiting != 0 || got.SendBacks == nil || len(got.SendBacks) != 0 {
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
	if items.lists != 0 || len(items.decIn) != 0 || len(items.pageQueries) != 0 {
		t.Fatalf("lists %d decisions %d pages %d", items.lists, len(items.decIn), len(items.pageQueries))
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
	if resp.StatusCode != http.StatusOK || !strings.Contains(raw, `"stations":[]`) || !strings.Contains(raw, `"sendBacks":[]`) || !strings.Contains(raw, `"waiting":0`) {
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
	lists, decisions, pages := items.lists, len(items.decIn), len(items.pageQueries)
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
	if items.lists != lists || len(items.decIn) != decisions || len(items.pageQueries) != pages {
		t.Fatalf("upstream lists %d decisions %d pages %d", items.lists, len(items.decIn), len(items.pageQueries))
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
		{"inbox", &fakeStations{rows: summaryStations()}, &fakeBoard{pageErr: errors.New("inbox exploded")}, "list inbox", "exploded"},
		{"working", &fakeStations{rows: summaryStations()}, &fakeBoard{pageErr: errors.New("working exploded"), pageFail: 2}, "list working", "working"},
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

func TestLineSummaryInboxAndWorking(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	live := now.Add(20 * time.Minute)
	expired := now.Add(-time.Minute)
	from, mid, to, gone := stationFrom, stationMid, stationTo, stationGone

	t.Run("waiting pages past 200", func(t *testing.T) {
		items := &fakeBoard{}
		for i := 0; i < 205; i++ {
			items.items = append(items.items, board.Item{ID: "in-" + strconv.Itoa(i), Number: int64(i + 1), Status: "in_progress"})
		}
		rejectedAt := now
		items.items = append(items.items, board.Item{ID: "rej", Number: 300, Status: "rejected", RejectedAt: &rejectedAt})
		items.userIDs = make([]string, len(items.items))
		srv := clockGateway(t, now, adaUser(), &fakeStations{rows: summaryStations()}, items)
		got, raw := readSummary(t, srv)
		if got.Inbox.Waiting != 205 {
			t.Fatalf("waiting %d %s", got.Inbox.Waiting, raw)
		}
	})

	t.Run("claimed rejected and expired", func(t *testing.T) {
		rejectedAt := now
		items := withUsers(&fakeBoard{items: []board.Item{
			{ID: "free", Number: 1, Status: "in_progress"},
			{ID: "held", Number: 2, Status: "in_progress", Claim: &board.Claim{By: "Ada Lovelace", Role: "builder", ExpiresAt: live}},
			{ID: "stale", Number: 3, Status: "in_progress", Claim: &board.Claim{By: "Ada Lovelace", Role: "builder", ExpiresAt: expired}},
			{ID: "rej", Number: 4, Status: "rejected", RejectedAt: &rejectedAt},
		}})
		srv := clockGateway(t, now, adaUser(), &fakeStations{rows: summaryStations()[:1]}, items)
		got, raw := readSummary(t, srv)
		if got.Inbox.Waiting != 2 {
			t.Fatalf("waiting %d %s", got.Inbox.Waiting, raw)
		}
	})

	t.Run("working per station", func(t *testing.T) {
		items := withUsers(&fakeBoard{items: []board.Item{
			{ID: "a1", Number: 8, StationID: &from, Status: "in_progress", Claim: &board.Claim{By: "Ada Lovelace", Role: "builder", ExpiresAt: live}},
			{ID: "b1", Number: 9, StationID: &mid, Status: "in_progress"},
		}})
		srv := clockGateway(t, now, adaUser(), &fakeStations{rows: summaryStations()}, items)
		got, raw := readSummary(t, srv)
		if len(got.Stations) != 3 || len(got.Stations[0].Working) != 1 || got.Stations[0].Working[0].ItemId != "a1" || len(got.Stations[1].Working) != 0 || len(got.Stations[2].Working) != 0 {
			t.Fatalf("working %s", raw)
		}
		if !hasWorkingStatusQuery(items) {
			t.Fatalf("status queries %+v", items.pageQueries)
		}
	})

	t.Run("working fields and order", func(t *testing.T) {
		items := withUsers(&fakeBoard{items: []board.Item{
			{ID: "n15", Number: 15, StationID: &from, Status: "inspecting", Claim: &board.Claim{By: "Ada Lovelace", Role: "inspector", ExpiresAt: live}},
			{ID: "n4", Number: 4, StationID: &from, Status: "in_progress", Claim: &board.Claim{By: "Grace Hopper", Role: "builder", ExpiresAt: live}},
		}})
		srv := clockGateway(t, now, adaUser(), &fakeStations{rows: summaryStations()[:1]}, items)
		got, raw := readSummary(t, srv)
		if len(got.Stations[0].Working) != 2 {
			t.Fatalf("working %s", raw)
		}
		first, second := got.Stations[0].Working[0], got.Stations[0].Working[1]
		if first.ItemNumber != 4 || first.ItemId != "n4" || first.By != "Grace Hopper" || first.Role != "builder" || !first.ExpiresAt.Equal(live) {
			t.Fatalf("first %+v", first)
		}
		if second.ItemNumber != 15 || second.ItemId != "n15" || second.By != "Ada Lovelace" || second.Role != "inspector" || !second.ExpiresAt.Equal(live) {
			t.Fatalf("second %+v", second)
		}
	})

	t.Run("claimed inbox on first station", func(t *testing.T) {
		items := withUsers(&fakeBoard{items: []board.Item{
			{ID: "inbox-12", Number: 12, Status: "in_progress", Claim: &board.Claim{By: "Ada Lovelace", Role: "builder", ExpiresAt: live}},
		}})
		srv := clockGateway(t, now, adaUser(), &fakeStations{rows: summaryStations()[:1]}, items)
		got, raw := readSummary(t, srv)
		if got.Inbox.Waiting != 0 || len(got.Stations[0].Working) != 1 || got.Stations[0].Working[0].ItemNumber != 12 || got.Stations[0].Counts.InProgress != 0 {
			t.Fatalf("inbox claim %s", raw)
		}
	})

	t.Run("empty line counts claimed inbox as waiting", func(t *testing.T) {
		items := withUsers(&fakeBoard{items: []board.Item{
			{ID: "free", Number: 1, Status: "in_progress"},
			{ID: "held", Number: 2, Status: "in_progress", Claim: &board.Claim{By: "Ada Lovelace", Role: "builder", ExpiresAt: live}},
		}})
		srv := clockGateway(t, now, adaUser(), &fakeStations{rows: []gwstations.Station{}}, items)
		got, raw := readSummary(t, srv)
		if len(got.Stations) != 0 || got.Inbox.Waiting != 2 || !strings.Contains(raw, `"stations":[]`) {
			t.Fatalf("empty line %s", raw)
		}
	})

	t.Run("display names", func(t *testing.T) {
		items := withUsers(&fakeBoard{items: []board.Item{
			{ID: "u1", Number: 1, StationID: &from, Status: "in_progress", Claim: &board.Claim{By: "Ada Lovelace", Role: "builder", ExpiresAt: live}},
			{ID: "u2", Number: 2, StationID: &from, Status: "in_progress", Claim: &board.Claim{By: "", Role: "builder", ExpiresAt: live}},
		}})
		srv := clockGateway(t, now, adaUser(), &fakeStations{rows: summaryStations()[:1]}, items)
		got, raw := readSummary(t, srv)
		if len(got.Stations[0].Working) != 2 || got.Stations[0].Working[0].By != "Ada Lovelace" || got.Stations[0].Working[1].By != "" {
			t.Fatalf("names %s", raw)
		}
	})

	t.Run("expired equal now and deleted station", func(t *testing.T) {
		items := withUsers(&fakeBoard{items: []board.Item{
			{ID: "eq", Number: 1, StationID: &from, Status: "in_progress", Claim: &board.Claim{By: "Ada Lovelace", Role: "builder", ExpiresAt: now}},
			{ID: "gone", Number: 2, StationID: &gone, Status: "in_progress", Claim: &board.Claim{By: "Ada Lovelace", Role: "builder", ExpiresAt: live}},
			{ID: "old", Number: 3, Status: "in_progress", Claim: &board.Claim{By: "Ada Lovelace", Role: "builder", ExpiresAt: now}},
		}})
		srv := clockGateway(t, now, adaUser(), &fakeStations{rows: summaryStations()[:1]}, items)
		got, raw := readSummary(t, srv)
		if len(got.Stations[0].Working) != 0 || got.Inbox.Waiting != 1 {
			t.Fatalf("omitted %s", raw)
		}
	})

	t.Run("claim older than newest 200", func(t *testing.T) {
		items := &fakeBoard{}
		items.items = append(items.items, board.Item{ID: "old-claim", Number: 1, StationID: &to, Status: "in_progress", Claim: &board.Claim{By: "Ada Lovelace", Role: "builder", ExpiresAt: live}})
		for i := 0; i < 200; i++ {
			items.items = append(items.items, board.Item{ID: "new-" + strconv.Itoa(i), Number: int64(i + 2), StationID: &from, Status: "done"})
		}
		items.userIDs = make([]string, len(items.items))
		srv := clockGateway(t, now, adaUser(), &fakeStations{rows: summaryStations()}, items)
		got, raw := readSummary(t, srv)
		if len(got.Stations[2].Working) != 1 || got.Stations[2].Working[0].ItemId != "old-claim" || got.Stations[2].Counts.InProgress != 0 {
			t.Fatalf("old claim %s", raw)
		}
	})

	t.Run("inbox page failure", func(t *testing.T) {
		var logs bytes.Buffer
		items := &fakeBoard{pageErr: errors.New("inbox down")}
		srv := clockGatewayLog(t, now, adaUser(), &fakeStations{rows: summaryStations()}, items, slog.New(slog.NewTextHandler(&logs, nil)))
		resp := keyCall(t, srv, http.MethodGet, "/api/line/summary", "", "", "", "sess")
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusInternalServerError || !strings.Contains(string(body), `"internal"`) || strings.Contains(string(body), "inbox down") || !strings.Contains(logs.String(), "list inbox") {
			t.Fatalf("inbox fail %d %s log %s", resp.StatusCode, body, logs.String())
		}
	})
}

func TestLineSummaryRepeatedInboxCursor(t *testing.T) {
	same := "same"
	items := &fakeBoard{pageNext: &same}
	var logs bytes.Buffer
	srv := keyGateway(t, adaUser(), &fakeStations{rows: summaryStations()}, items, slog.New(slog.NewTextHandler(&logs, nil)))
	resp := keyCall(t, srv, http.MethodGet, "/api/line/summary", "", "", "", "sess")
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusInternalServerError || !strings.Contains(logs.String(), "repeated cursor") {
		t.Fatalf("cursor %d %s log %s", resp.StatusCode, body, logs.String())
	}
}

func readSummary(t *testing.T, srv *httptest.Server) (httpapi.LineSummary, string) {
	t.Helper()
	resp := keyCall(t, srv, http.MethodGet, "/api/line/summary", "", "", "", "sess")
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

func clockGateway(t *testing.T, now time.Time, users *fakeAccounts, line *fakeStations, items *fakeBoard) *httptest.Server {
	t.Helper()
	return clockGatewayLog(t, now, users, line, items, nil)
}

func clockGatewayLog(t *testing.T, now time.Time, users *fakeAccounts, line *fakeStations, items *fakeBoard, log *slog.Logger) *httptest.Server {
	t.Helper()
	h := httpapi.New(&fakeOIDC{}, users, line, items, auth.Cookies{
		SessionName: "assemble_session",
		TxnName:     "assemble_oidc",
		Secret:      []byte("0123456789abcdef0123456789abcdef"),
		Secure:      false,
	}, nil, log).WithClock(func() time.Time { return now })
	srv := httptest.NewServer(httpapi.Router(h))
	t.Cleanup(srv.Close)
	return srv
}

func withUsers(items *fakeBoard) *fakeBoard {
	items.userIDs = make([]string, len(items.items))
	return items
}

func hasWorkingStatusQuery(items *fakeBoard) bool {
	want := "in_progress,changes_requested,inspecting,awaiting_review"
	for _, q := range items.pageQueries {
		if q.Status != nil && *q.Status == want && q.Limit != nil && *q.Limit == "200" {
			return true
		}
	}
	return false
}

func TestGWREJ01_RejectedStationItemsOmittedFromCounts(t *testing.T) {
	from := stationFrom
	rejectedAt := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	items := withUsers(&fakeBoard{items: []board.Item{
		{ID: "p1", Number: 1, StationID: &from, Status: "in_progress"},
		{ID: "p2", Number: 2, StationID: &from, Status: "in_progress"},
		{ID: "r1", Number: 3, StationID: &from, Status: "awaiting_review"},
		{ID: "d1", Number: 4, StationID: &from, Status: "done"},
		{ID: "rej-progress", Number: 5, StationID: &from, Status: "rejected", RejectedAt: &rejectedAt},
		{ID: "rej-review", Number: 6, StationID: &from, Status: "rejected", RejectedAt: &rejectedAt},
		{ID: "rej-done", Number: 7, StationID: &from, Status: "rejected", RejectedAt: &rejectedAt},
	}})
	srv := keyGateway(t, adaUser(), &fakeStations{rows: summaryStations()[:1]}, items, nil)
	got, raw := readSummary(t, srv)
	want := httpapi.LineCounts{InProgress: 2, AwaitingReview: 1, Done: 1}
	if len(got.Stations) != 1 || got.Stations[0].Counts != want {
		t.Fatalf("GW-REJ-01 counts %+v %s", got.Stations, raw)
	}
}

func TestGWREJ02_AllRejectedStationCountsAreZero(t *testing.T) {
	from := stationFrom
	rejectedAt := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	items := withUsers(&fakeBoard{items: []board.Item{
		{ID: "rej-1", Number: 1, StationID: &from, Status: "rejected", RejectedAt: &rejectedAt},
		{ID: "rej-2", Number: 2, StationID: &from, Status: "rejected", RejectedAt: &rejectedAt},
	}})
	srv := keyGateway(t, adaUser(), &fakeStations{rows: summaryStations()[:1]}, items, nil)
	got, raw := readSummary(t, srv)
	if len(got.Stations) != 1 || got.Stations[0].Counts != (httpapi.LineCounts{}) {
		t.Fatalf("GW-REJ-02 counts %+v %s", got.Stations, raw)
	}
}

func TestGWREJ03_ReopenedItemCountedInRestoredStatus(t *testing.T) {
	from := stationFrom
	rejectedAt := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	items := withUsers(&fakeBoard{items: []board.Item{
		{ID: "review", Number: 1, StationID: &from, Status: "awaiting_review"},
		{ID: "rejected", Number: 2, StationID: &from, Status: "rejected", RejectedAt: &rejectedAt},
	}})
	srv := keyGateway(t, adaUser(), &fakeStations{rows: summaryStations()[:1]}, items, nil)
	got, raw := readSummary(t, srv)
	if len(got.Stations) != 1 || got.Stations[0].Counts.AwaitingReview != 1 || got.Stations[0].Counts.InProgress != 0 {
		t.Fatalf("GW-REJ-03 before reopen %+v %s", got.Stations, raw)
	}

	items.mu.Lock()
	for i := range items.items {
		if items.items[i].ID == "rejected" {
			items.items[i].Status = "awaiting_review"
			items.items[i].RejectedAt = nil
		}
	}
	items.mu.Unlock()

	got, raw = readSummary(t, srv)
	if len(got.Stations) != 1 || got.Stations[0].Counts.AwaitingReview != 2 || got.Stations[0].Counts.InProgress != 0 {
		t.Fatalf("GW-REJ-03 after reopen %+v %s", got.Stations, raw)
	}
}

func TestGWREJ04_UnknownStatusStillCountsAsInProgress(t *testing.T) {
	from := stationFrom
	rejectedAt := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	items := withUsers(&fakeBoard{items: []board.Item{
		{ID: "archived", Number: 1, StationID: &from, Status: "archived"},
		{ID: "rej", Number: 2, StationID: &from, Status: "rejected", RejectedAt: &rejectedAt},
	}})
	srv := keyGateway(t, adaUser(), &fakeStations{rows: summaryStations()[:1]}, items, nil)
	got, raw := readSummary(t, srv)
	want := httpapi.LineCounts{InProgress: 1}
	if len(got.Stations) != 1 || got.Stations[0].Counts != want {
		t.Fatalf("GW-REJ-04 counts %+v %s", got.Stations, raw)
	}
}

func TestGWREJ05_RejectedInboxItemsStayOutOfCountsAndWaiting(t *testing.T) {
	from := stationFrom
	rejectedAt := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	items := withUsers(&fakeBoard{items: []board.Item{
		{ID: "waiting", Number: 1, Status: "in_progress"},
		{ID: "rej-inbox", Number: 2, Status: "rejected", RejectedAt: &rejectedAt},
		{ID: "station", Number: 3, StationID: &from, Status: "in_progress"},
	}})
	srv := keyGateway(t, adaUser(), &fakeStations{rows: summaryStations()[:1]}, items, nil)
	got, raw := readSummary(t, srv)
	if got.Inbox.Waiting != 1 {
		t.Fatalf("GW-REJ-05 waiting %d %s", got.Inbox.Waiting, raw)
	}
	want := httpapi.LineCounts{InProgress: 1}
	if len(got.Stations) != 1 || got.Stations[0].Counts != want {
		t.Fatalf("GW-REJ-05 counts %+v %s", got.Stations, raw)
	}
}

func TestGWREJ06_ContractStatesRejectedItemsOmittedFromCounts(t *testing.T) {
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("caller")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", "..", "..", ".."))
	yaml, err := os.ReadFile(filepath.Join(root, "api", "gateway.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	readme, err := os.ReadFile(filepath.Join(root, "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	yamlText := string(yaml)
	if !strings.Contains(yamlText, "Rejected items are omitted from counts.") {
		t.Fatal("GW-REJ-06 api/gateway.yaml missing rejected-items sentence")
	}
	if !strings.Contains(yamlText, "other than the five known ones counts as") || !strings.Contains(yamlText, "in_progress.") {
		t.Fatal("GW-REJ-06 api/gateway.yaml missing unknown-status sentence")
	}
	if !strings.Contains(string(readme), "Rejected items are omitted from each station's counts.") {
		t.Fatal("GW-REJ-06 README.md missing rejected-items sentence")
	}
}

func TestGWREJ07_PreservedSummaryContract(t *testing.T) {
	from := stationFrom

	t.Run("GW-REJ-07 empty station counts are zero", func(t *testing.T) {
		srv := keyGateway(t, adaUser(), &fakeStations{rows: summaryStations()[:1]}, &fakeBoard{}, nil)
		got, raw := readSummary(t, srv)
		if len(got.Stations) != 1 || got.Stations[0].StationId != from || got.Stations[0].Counts != (httpapi.LineCounts{}) {
			t.Fatalf("empty station %s", raw)
		}
		if got.Stations[0].Working == nil || got.SendBacks == nil {
			t.Fatalf("null arrays %s", raw)
		}
	})

	t.Run("GW-REJ-07 rejected item outside newest 200 leaves counts unchanged", func(t *testing.T) {
		rejectedAt := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
		items := &fakeBoard{}
		items.items = append(items.items, board.Item{ID: "old-rej", Number: 1, StationID: &from, Status: "rejected", RejectedAt: &rejectedAt})
		for i := 0; i < 200; i++ {
			items.items = append(items.items, board.Item{ID: "new-" + strconv.Itoa(i), Number: int64(i + 2), StationID: &from, Status: "in_progress"})
		}
		items.userIDs = make([]string, len(items.items))
		srv := keyGateway(t, adaUser(), &fakeStations{rows: summaryStations()[:1]}, items, nil)
		got, raw := readSummary(t, srv)
		want := httpapi.LineCounts{InProgress: 200}
		if len(got.Stations) != 1 || got.Stations[0].Counts != want {
			t.Fatalf("newest 200 %s", raw)
		}
	})

	t.Run("GW-REJ-07 unauthenticated is 401", func(t *testing.T) {
		srv := keyGateway(t, keyAccounts(), &fakeStations{rows: summaryStations()[:1]}, &fakeBoard{}, nil)
		resp := keyCall(t, srv, http.MethodGet, "/api/line/summary", "", "", "", "")
		if resp.StatusCode != http.StatusUnauthorized {
			resp.Body.Close()
			t.Fatalf("status %d", resp.StatusCode)
		}
		assertExactError(t, resp, "unauthenticated", "authentication required")
	})

	t.Run("GW-REJ-07 invalid days is 400", func(t *testing.T) {
		srv := keyGateway(t, adaUser(), &fakeStations{rows: summaryStations()[:1]}, &fakeBoard{}, nil)
		for _, q := range []string{"days=0", "days=31", "days=abc", "days=1&days=2"} {
			resp := keyCall(t, srv, http.MethodGet, "/api/line/summary?"+q, "", "", "", "sess")
			if resp.StatusCode != http.StatusBadRequest {
				resp.Body.Close()
				t.Fatalf("%s %d", q, resp.StatusCode)
			}
			assertExactError(t, resp, "invalid_request", daysMessage)
		}
	})

	t.Run("GW-REJ-07 board or stations failure is 500", func(t *testing.T) {
		cases := []struct {
			name string
			line *fakeStations
			item *fakeBoard
		}{
			{"stations", &fakeStations{listErr: errors.New("stations down")}, &fakeBoard{}},
			{"board", &fakeStations{rows: summaryStations()[:1]}, &fakeBoard{fail: errors.New("items down")}},
		}
		for _, tc := range cases {
			srv := keyGateway(t, adaUser(), tc.line, tc.item, nil)
			resp := keyCall(t, srv, http.MethodGet, "/api/line/summary", "", "", "", "sess")
			if resp.StatusCode != http.StatusInternalServerError {
				resp.Body.Close()
				t.Fatalf("%s %d", tc.name, resp.StatusCode)
			}
			assertExactError(t, resp, "internal", "internal error")
		}
	})

	t.Run("GW-REJ-07 response fields days working and sendBacks stay", func(t *testing.T) {
		now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
		live := now.Add(20 * time.Minute)
		items := withUsers(&fakeBoard{
			items: []board.Item{
				{ID: "held", Number: 1, StationID: &from, Status: "in_progress", Claim: &board.Claim{By: "Ada Lovelace", Role: "builder", ExpiresAt: live}},
				{ID: "free", Number: 2, Status: "in_progress"},
			},
			decPages: []board.DecisionPage{{Decisions: []board.Decision{
				{Decision: "send_back", StationID: from, TargetStationID: sp(stationMid)},
			}}},
		})
		srv := clockGateway(t, now, adaUser(), &fakeStations{rows: summaryStations()}, items)
		resp := keyCall(t, srv, http.MethodGet, "/api/line/summary?days=1", "", "", "", "sess")
		raw := readBody(t, resp)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%d %s", resp.StatusCode, raw)
		}
		var got httpapi.LineSummary
		if err := json.Unmarshal([]byte(raw), &got); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(raw, `"inbox"`) || !strings.Contains(raw, `"stations"`) || !strings.Contains(raw, `"sendBacks"`) || !strings.Contains(raw, `"stationId"`) || !strings.Contains(raw, `"counts"`) || !strings.Contains(raw, `"working"`) {
			t.Fatalf("fields %s", raw)
		}
		if got.Inbox.Waiting != 1 || len(got.Stations) != 3 || len(got.Stations[0].Working) != 1 || got.Stations[0].Working[0].ItemId != "held" {
			t.Fatalf("preserved %s", raw)
		}
		if got.Stations[0].Counts != (httpapi.LineCounts{InProgress: 1}) {
			t.Fatalf("counts %s", raw)
		}
		resp30 := keyCall(t, srv, http.MethodGet, "/api/line/summary?days=30", "", "", "", "sess")
		raw30 := readBody(t, resp30)
		if resp30.StatusCode != http.StatusOK {
			t.Fatalf("days=30 %d %s", resp30.StatusCode, raw30)
		}
	})
}
