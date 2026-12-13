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

	"github.com/Izmno/assemble/services/gateway/internal/board"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/httpapi" // pragma: allowlist secret
)

const arcMessage = "fromStationId and toStationId are required"

func TestListLineSendBacks(t *testing.T) {
	jst := time.FixedZone("JST", 9*3600)
	tOld := time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)
	tMid := time.Date(2026, 12, 11, 8, 0, 0, 0, time.UTC)
	tNew := time.Date(2026, 12, 12, 18, 14, 3, 0, jst)
	c2 := "page-2"
	blank := ""
	items := &fakeBoard{
		fail: errors.New("items exploded"),
		decPages: []board.DecisionPage{
			{NextCursor: &c2, Decisions: []board.Decision{
				{ItemID: "old", Decision: "send_back", StationID: stationFrom, TargetStationID: sp(stationTo), At: tOld},
				{ItemID: "tie", Decision: "send_back", StationID: stationFrom, TargetStationID: sp(stationTo), At: tOld},
				{ItemID: "other", Decision: "send_back", StationID: stationTo, TargetStationID: sp(stationFrom), At: tNew},
				{ItemID: "approved", Decision: "approve", StationID: stationFrom, TargetStationID: sp(stationTo), At: tNew},
				{ItemID: "untargeted", Decision: "send_back", StationID: stationFrom, At: tNew},
				{ItemID: "blank", Decision: "send_back", StationID: stationFrom, TargetStationID: &blank, At: tNew},
				{ItemID: "wrong-to", Decision: "send_back", StationID: stationFrom, TargetStationID: sp(stationMid), At: tNew},
				{ItemID: "wrong-from", Decision: "send_back", StationID: stationMid, TargetStationID: sp(stationTo), At: tNew},
			}},
			{Decisions: []board.Decision{
				{ItemID: "new", Decision: "send_back", StationID: stationFrom, TargetStationID: sp(stationTo), At: tNew},
				{ItemID: "mid", Decision: "send_back", StationID: stationFrom, TargetStationID: sp(stationTo), At: tMid},
			}},
		},
		getByID: map[string]board.Item{
			"old": {ID: "old", Title: "Oldest", Status: "in_progress"},
			"tie": {ID: "tie", Title: "Tied", Status: "awaiting_review"},
			"new": {ID: "new", Title: "Newest", Status: "done"},
			"mid": {ID: "mid", Title: "Middle", Status: "inspecting"},
		},
	}
	line := &fakeStations{listErr: errors.New("stations exploded")}
	start := time.Now().UTC()
	srv := keyGateway(t, adaUser(), line, items, nil)
	resp := keyCall(t, srv, http.MethodGet, sendBackPath(arcQuery(stationFrom, stationTo)), "", "", "", "sess")
	raw := readBody(t, resp)
	end := time.Now().UTC()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("%d %s", resp.StatusCode, raw)
	}
	var got httpapi.SendBackList
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatal(err)
	}
	if got.SendBacks == nil || strings.Contains(raw, `"sendBacks":null`) || !strings.Contains(raw, `"at":"2026-12-12T09:14:03Z"`) || !strings.Contains(raw, `"status":"inspecting"`) {
		t.Fatalf("body %s", raw)
	}
	want := []httpapi.SendBackEntry{
		{ItemId: "new", Title: "Newest", Status: "done", At: tNew.UTC()},
		{ItemId: "mid", Title: "Middle", Status: "inspecting", At: tMid},
		{ItemId: "old", Title: "Oldest", Status: "in_progress", At: tOld},
		{ItemId: "tie", Title: "Tied", Status: "awaiting_review", At: tOld},
	}
	if len(got.SendBacks) != len(want) {
		t.Fatalf("entries %+v", got.SendBacks)
	}
	for i, w := range want {
		g := got.SendBacks[i]
		if g.ItemId != w.ItemId || g.Title != w.Title || g.Status != w.Status || !g.At.Equal(w.At) {
			t.Fatalf("entry %d %+v", i, g)
		}
	}
	if len(items.decIn) != 2 || items.decIn[0].Decision != "send_back" || items.decIn[0].Cursor != nil || items.decIn[1].Cursor == nil || *items.decIn[1].Cursor != c2 {
		t.Fatalf("calls %+v", items.decIn)
	}
	if !near(items.decIn[0].Since, start, end, 7) || !near(items.decIn[1].Since, start, end, 7) {
		t.Fatalf("since %s", items.decIn[0].Since)
	}
	if items.lists != 0 || line.listN != 0 || !sameIDs(items.getIDs, []string{"old", "tie", "new", "mid"}) {
		t.Fatalf("lists %d stations %d gets %v", items.lists, line.listN, items.getIDs)
	}
}

func TestListLineSendBacksDuplicateItem(t *testing.T) {
	early := time.Date(2026, 12, 11, 1, 0, 0, 0, time.UTC)
	late := time.Date(2026, 12, 12, 9, 14, 3, 0, time.UTC)
	c2 := "page-2"
	items := &fakeBoard{
		fail: errors.New("items exploded"),
		decPages: []board.DecisionPage{
			{NextCursor: &c2, Decisions: []board.Decision{
				{ItemID: "item-1", Decision: "send_back", StationID: stationFrom, TargetStationID: sp(stationTo), At: early},
			}},
			{Decisions: []board.Decision{
				{ItemID: "item-1", Decision: "send_back", StationID: stationFrom, TargetStationID: sp(stationTo), At: late},
			}},
		},
		getByID: map[string]board.Item{
			"item-1": {ID: "item-1", Title: "Current title", Status: "changes_requested"},
		},
	}
	line := &fakeStations{listErr: errors.New("stations exploded")}
	srv := keyGateway(t, adaUser(), line, items, nil)
	resp := keyCall(t, srv, http.MethodGet, sendBackPath(arcQuery(stationFrom, stationTo)), "", "", "", "sess")
	raw := readBody(t, resp)
	var got httpapi.SendBackList
	if resp.StatusCode != http.StatusOK || json.Unmarshal([]byte(raw), &got) != nil || len(got.SendBacks) != 2 {
		t.Fatalf("%d %s", resp.StatusCode, raw)
	}
	if got.SendBacks[0].ItemId != "item-1" || got.SendBacks[1].ItemId != "item-1" || !got.SendBacks[0].At.Equal(late) || !got.SendBacks[1].At.Equal(early) {
		t.Fatalf("entries %+v", got.SendBacks)
	}
	for _, entry := range got.SendBacks {
		if entry.Title != "Current title" || entry.Status != "changes_requested" {
			t.Fatalf("entry %+v", entry)
		}
	}
	if items.gets != 1 || len(items.getIDs) != 1 || items.getIDs[0] != "item-1" || items.lists != 0 || line.listN != 0 {
		t.Fatalf("gets %v lists %d stations %d", items.getIDs, items.lists, line.listN)
	}
}

func TestListLineSendBacksWindow(t *testing.T) {
	query := arcQuery(stationFrom, stationTo)
	for _, days := range []int{1, 30} {
		items := &fakeBoard{}
		line := &fakeStations{listErr: errors.New("stations exploded")}
		start := time.Now().UTC()
		srv := keyGateway(t, adaUser(), line, items, nil)
		resp := keyCall(t, srv, http.MethodGet, sendBackPath(query+"&days="+strconv.Itoa(days)), "", "", "", "sess")
		raw := readBody(t, resp)
		end := time.Now().UTC()
		var got httpapi.SendBackList
		if resp.StatusCode != http.StatusOK || json.Unmarshal([]byte(raw), &got) != nil || got.SendBacks == nil || len(got.SendBacks) != 0 || strings.Contains(raw, `"sendBacks":null`) {
			t.Fatalf("days %d %d %s", days, resp.StatusCode, raw)
		}
		if len(items.decIn) != 1 || items.decIn[0].Decision != "send_back" || items.decIn[0].Cursor != nil || !near(items.decIn[0].Since, start, end, days) || items.gets != 0 || items.lists != 0 || line.listN != 0 {
			t.Fatalf("days %d calls %+v gets %d", days, items.decIn, items.gets)
		}
	}

	items := &fakeBoard{}
	line := &fakeStations{}
	start := time.Now().UTC()
	srv := keyGateway(t, adaUser(), line, items, nil)
	resp := keyCall(t, srv, http.MethodGet, sendBackPath(query), "", "", "", "sess")
	raw := readBody(t, resp)
	end := time.Now().UTC()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("default %d %s", resp.StatusCode, raw)
	}
	if len(items.decIn) != 1 || !near(items.decIn[0].Since, start, end, 7) {
		t.Fatalf("default since %+v", items.decIn)
	}
}

func TestListLineSendBacksQuery(t *testing.T) {
	items := &fakeBoard{
		fail:     errors.New("items exploded"),
		decErr:   errors.New("decisions exploded"),
		getErr:   errors.New("get exploded"),
		decPages: []board.DecisionPage{{Decisions: []board.Decision{{ItemID: "item-1", Decision: "send_back", StationID: stationFrom, TargetStationID: sp(stationTo)}}}},
	}
	line := &fakeStations{listErr: errors.New("stations exploded")}
	srv := keyGateway(t, adaUser(), line, items, nil)
	stations := []string{
		"",
		"fromStationId=",
		"toStationId=",
		"fromStationId=" + stationFrom,
		"toStationId=" + stationTo,
		"fromStationId=&toStationId=" + stationTo,
		"fromStationId=" + stationFrom + "&toStationId=",
		"fromStationId=" + stationFrom + "&fromStationId=" + stationMid + "&toStationId=" + stationTo,
		"fromStationId=" + stationFrom + "&toStationId=" + stationTo + "&toStationId=" + stationMid,
		"fromStationId=" + stationFrom + "&fromStationId=" + stationFrom + "&toStationId=" + stationTo,
	}
	for _, q := range stations {
		resp := keyCall(t, srv, http.MethodGet, sendBackPath(q), "", "", "", "sess")
		if resp.StatusCode != http.StatusBadRequest {
			resp.Body.Close()
			t.Fatalf("%s %d", q, resp.StatusCode)
		}
		assertExactError(t, resp, "invalid_request", arcMessage)
	}
	base := arcQuery(stationFrom, stationTo)
	for _, q := range []string{"days=0", "days=31", "days=-1", "days=abc", "days=1.5", "days=", "days=1&days=2"} {
		resp := keyCall(t, srv, http.MethodGet, sendBackPath(base+"&"+q), "", "", "", "sess")
		if resp.StatusCode != http.StatusBadRequest {
			resp.Body.Close()
			t.Fatalf("%s %d", q, resp.StatusCode)
		}
		assertExactError(t, resp, "invalid_request", daysMessage)
	}
	if items.lists != 0 || items.gets != 0 || len(items.decIn) != 0 || line.listN != 0 {
		t.Fatalf("lists %d gets %d decisions %d stations %d", items.lists, items.gets, len(items.decIn), line.listN)
	}
}

func TestListLineSendBacksAuth(t *testing.T) {
	items := &fakeBoard{fail: errors.New("items exploded")}
	line := &fakeStations{listErr: errors.New("stations exploded")}
	srv := keyGateway(t, keyAccounts(), line, items, nil)
	ok := keyCall(t, srv, http.MethodGet, sendBackPath(arcQuery(stationFrom, stationTo)), "", bearer(apiKeySecret), "nope", "")
	raw := readBody(t, ok)
	var got httpapi.SendBackList
	if ok.StatusCode != http.StatusOK || json.Unmarshal([]byte(raw), &got) != nil || got.SendBacks == nil || len(got.SendBacks) != 0 || strings.Contains(raw, apiKeySecret) || strings.Contains(raw, `"sendBacks":null`) {
		t.Fatalf("key %d %s", ok.StatusCode, raw)
	}
	lists, gets, decisions, stations := items.lists, items.gets, len(items.decIn), line.listN
	none := keyCall(t, srv, http.MethodGet, sendBackPath(arcQuery(stationFrom, stationTo)), "", "", "", "")
	assertExactError(t, none, "unauthenticated", "authentication required")
	bad := keyCall(t, srv, http.MethodGet, sendBackPath(arcQuery(stationFrom, stationTo)), "", bearer("asm_"+strings.Repeat("b", 43)), "", "")
	if bad.Header.Get("WWW-Authenticate") != "Bearer" {
		bad.Body.Close()
		t.Fatalf("www %q", bad.Header.Get("WWW-Authenticate"))
	}
	assertExactError(t, bad, "unauthenticated", "invalid API key")
	for _, q := range []string{
		"",
		"days=abc",
		"fromStationId=&toStationId=" + stationTo,
		arcQuery(stationFrom, stationTo) + "&days=1&days=2",
		"fromStationId=" + stationFrom + "&fromStationId=" + stationMid + "&toStationId=" + stationTo,
		"days=0",
		"days=",
	} {
		resp := keyCall(t, srv, http.MethodGet, sendBackPath(q), "", "", "", "")
		if resp.StatusCode != http.StatusUnauthorized {
			resp.Body.Close()
			t.Fatalf("anon %s %d", q, resp.StatusCode)
		}
		assertExactError(t, resp, "unauthenticated", "authentication required")
		refused := keyCall(t, srv, http.MethodGet, sendBackPath(q), "", bearer("asm_"+strings.Repeat("b", 43)), "", "")
		if refused.Header.Get("WWW-Authenticate") != "Bearer" {
			refused.Body.Close()
			t.Fatalf("refused www %s %q", q, refused.Header.Get("WWW-Authenticate"))
		}
		assertExactError(t, refused, "unauthenticated", "invalid API key")
	}
	if items.lists != lists || items.gets != gets || len(items.decIn) != decisions || line.listN != stations {
		t.Fatalf("upstream lists %d gets %d decisions %d stations %d", items.lists, items.gets, len(items.decIn), line.listN)
	}
}

func TestListLineSendBacksEmpty(t *testing.T) {
	for _, q := range []string{arcQuery(stationFrom, stationTo), arcQuery("no-such-from", "no-such-to")} {
		c2 := "page-2"
		items := &fakeBoard{
			fail: errors.New("items exploded"),
			decPages: []board.DecisionPage{
				{NextCursor: &c2, Decisions: []board.Decision{
					{ItemID: "other", Decision: "send_back", StationID: stationTo, TargetStationID: sp(stationFrom), At: time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)},
				}},
				{Decisions: []board.Decision{}},
			},
			getByID: map[string]board.Item{"other": {ID: "other", Title: "Other", Status: "done"}},
		}
		line := &fakeStations{rows: summaryStations(), listErr: errors.New("stations exploded")}
		srv := keyGateway(t, adaUser(), line, items, nil)
		resp := keyCall(t, srv, http.MethodGet, sendBackPath(q), "", "", "", "sess")
		raw := readBody(t, resp)
		var got httpapi.SendBackList
		if resp.StatusCode != http.StatusOK || json.Unmarshal([]byte(raw), &got) != nil || got.SendBacks == nil || len(got.SendBacks) != 0 || !strings.Contains(raw, `"sendBacks":[]`) {
			t.Fatalf("%s %d %s", q, resp.StatusCode, raw)
		}
		if items.gets != 0 || items.lists != 0 || line.listN != 0 || len(items.decIn) != 2 {
			t.Fatalf("%s gets %d lists %d stations %d decisions %d", q, items.gets, items.lists, line.listN, len(items.decIn))
		}
	}
}

func TestListLineSendBacksMissingItem(t *testing.T) {
	tNew := time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)
	tOld := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	items := &fakeBoard{
		fail: errors.New("items exploded"),
		decPages: []board.DecisionPage{{Decisions: []board.Decision{
			{ItemID: "gone", Decision: "send_back", StationID: stationFrom, TargetStationID: sp(stationTo), At: tNew},
			{ItemID: "keep", Decision: "send_back", StationID: stationFrom, TargetStationID: sp(stationTo), At: tOld},
			{ItemID: "gone", Decision: "send_back", StationID: stationFrom, TargetStationID: sp(stationTo), At: tOld},
		}}},
		getByID: map[string]board.Item{"keep": {ID: "keep", Title: "Kept", Status: "done"}},
		getErrBy: map[string]error{
			"gone": &board.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "item not found"},
		},
	}
	line := &fakeStations{listErr: errors.New("stations exploded")}
	srv := keyGateway(t, adaUser(), line, items, nil)
	resp := keyCall(t, srv, http.MethodGet, sendBackPath(arcQuery(stationFrom, stationTo)), "", "", "", "sess")
	raw := readBody(t, resp)
	var got httpapi.SendBackList
	if resp.StatusCode != http.StatusOK || json.Unmarshal([]byte(raw), &got) != nil || len(got.SendBacks) != 1 || strings.Contains(raw, "item not found") || strings.Contains(raw, `"itemId":"gone"`) {
		t.Fatalf("%d %s", resp.StatusCode, raw)
	}
	if got.SendBacks[0].ItemId != "keep" || got.SendBacks[0].Title != "Kept" || got.SendBacks[0].Status != "done" || !got.SendBacks[0].At.Equal(tOld) {
		t.Fatalf("entry %+v", got.SendBacks[0])
	}
	if !sameIDs(items.getIDs, []string{"gone", "keep"}) || items.lists != 0 || line.listN != 0 {
		t.Fatalf("gets %v lists %d stations %d", items.getIDs, items.lists, line.listN)
	}

	only := &fakeBoard{
		decPages: []board.DecisionPage{{Decisions: []board.Decision{
			{ItemID: "gone", Decision: "send_back", StationID: stationFrom, TargetStationID: sp(stationTo), At: tNew},
		}}},
		getErrBy: map[string]error{
			"gone": &board.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "item not found"},
		},
	}
	srv = keyGateway(t, adaUser(), &fakeStations{listErr: errors.New("stations exploded")}, only, nil)
	resp = keyCall(t, srv, http.MethodGet, sendBackPath(arcQuery(stationFrom, stationTo)), "", "", "", "sess")
	raw = readBody(t, resp)
	got = httpapi.SendBackList{}
	if resp.StatusCode != http.StatusOK || json.Unmarshal([]byte(raw), &got) != nil || got.SendBacks == nil || len(got.SendBacks) != 0 || !strings.Contains(raw, `"sendBacks":[]`) || strings.Contains(raw, "item not found") {
		t.Fatalf("only missing %d %s", resp.StatusCode, raw)
	}
}

func TestListLineSendBacksUpstreamErrors(t *testing.T) {
	same := "same"
	page := board.DecisionPage{
		NextCursor: &same,
		Decisions: []board.Decision{{
			ItemID: "item-1", Decision: "send_back", StationID: stationFrom, TargetStationID: sp(stationTo),
			At: time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC),
		}},
	}
	match := []board.DecisionPage{{Decisions: []board.Decision{{
		ItemID: "item-1", Decision: "send_back", StationID: stationFrom, TargetStationID: sp(stationTo),
		At: time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC),
	}}}}
	cases := []struct {
		name string
		item *fakeBoard
		op   string
		leak string
		gets int
	}{
		{"decisions", &fakeBoard{decErr: errors.New("decisions exploded")}, "list decisions", "exploded", 0},
		{"page", &fakeBoard{decPages: []board.DecisionPage{page}, decFail: 2, decErr: errors.New("page two down")}, "list decisions", "page two", 0},
		{"cursor", &fakeBoard{decPages: []board.DecisionPage{page, page}}, "list decisions", "repeated cursor", 0},
		{"bad request", &fakeBoard{decErr: &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "since must be an RFC 3339 timestamp"}}, "list decisions", "RFC 3339", 0},
		{"get 500", &fakeBoard{decPages: match, getErr: &board.APIError{Status: http.StatusInternalServerError, Code: "internal", Message: "get exploded"}}, "get item", "get exploded", 1},
		{"get 400", &fakeBoard{decPages: match, getErr: &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "item id is wrong"}}, "get item", "item id is wrong", 1},
	}
	for _, tc := range cases {
		tc.item.fail = errors.New("items exploded")
		line := &fakeStations{listErr: errors.New("stations exploded")}
		var logs bytes.Buffer
		log := slog.New(slog.NewTextHandler(&logs, nil))
		srv := keyGateway(t, adaUser(), line, tc.item, log)
		resp := keyCall(t, srv, http.MethodGet, sendBackPath(arcQuery(stationFrom, stationTo)), "", "", "", "sess")
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		text := logs.String()
		if resp.StatusCode != http.StatusInternalServerError || strings.Contains(string(body), tc.leak) || strings.Contains(string(body), "stations exploded") || strings.Contains(string(body), "items exploded") || !strings.Contains(text, tc.op) || !strings.Contains(text, tc.leak) || strings.Contains(text, "stations exploded") || strings.Contains(text, "items exploded") || tc.item.gets != tc.gets || tc.item.lists != 0 || line.listN != 0 {
			t.Fatalf("%s %d %s gets %d log %s", tc.name, resp.StatusCode, body, tc.item.gets, text)
		}
		var parsed struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(body, &parsed) != nil || parsed.Error.Code != "internal" || parsed.Error.Message != "internal error" {
			t.Fatalf("%s body %s", tc.name, body)
		}
	}
}

func arcQuery(from, to string) string {
	return "fromStationId=" + from + "&toStationId=" + to
}

func sendBackPath(query string) string {
	if query == "" {
		return "/api/line/send-backs"
	}
	return "/api/line/send-backs?" + query
}

func sameIDs(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	seen := map[string]int{}
	for _, id := range got {
		seen[id]++
	}
	for _, id := range want {
		seen[id]--
		if seen[id] < 0 {
			return false
		}
	}
	for _, n := range seen {
		if n != 0 {
			return false
		}
	}
	return true
}
