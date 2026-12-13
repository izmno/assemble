package httpapi_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/gateway/internal/board"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/httpapi" // pragma: allowlist secret
)

const (
	itemSendBackID = "4f1c0b4e-6c2a-4f0a-9d1e-2b7a6c8d9e10"
	itemOtherID    = "8c2d1e3f-7a4b-4c5d-8e6f-1a2b3c4d5e6f"
)

func TestListItemSendBacks(t *testing.T) {
	jst := time.FixedZone("JST", 9*3600)
	tNew := time.Date(2026, 12, 12, 18, 14, 3, 0, jst)
	tMid := time.Date(2026, 12, 11, 9, 14, 3, 0, time.UTC)
	tOld := time.Date(2026, 12, 10, 9, 14, 3, 0, time.UTC)
	c2, c3 := "page-2", "page-3"
	items := &fakeBoard{
		fail: errors.New("items exploded"),
		decPages: []board.DecisionPage{
			{NextCursor: &c2, Decisions: []board.Decision{
				{ItemID: itemSendBackID, Decision: "send_back", StationID: stationFrom, TargetStationID: sp(stationTo), At: tNew},
				{ItemID: itemOtherID, Decision: "send_back", StationID: stationTo, TargetStationID: sp(stationFrom), At: tNew},
				{ItemID: itemSendBackID, Decision: "approve", StationID: stationFrom, TargetStationID: sp(stationMid), At: tNew},
				{ItemID: strings.ToUpper(itemSendBackID), Decision: "send_back", StationID: stationFrom, TargetStationID: sp(stationTo), At: tNew},
				{ItemID: itemSendBackID, Decision: "send_back", StationID: stationFrom, At: tNew},
			}},
			{NextCursor: &c3, Decisions: []board.Decision{
				{ItemID: itemSendBackID, Decision: "send_back", StationID: stationMid, TargetStationID: sp(stationFrom), At: tMid},
				{ItemID: itemOtherID, Decision: "send_back", StationID: stationMid, TargetStationID: sp(stationTo), At: tMid},
			}},
			{Decisions: []board.Decision{
				{ItemID: itemSendBackID, Decision: "send_back", StationID: stationTo, TargetStationID: sp(stationMid), At: tOld},
			}},
		},
		getByID: map[string]board.Item{
			itemSendBackID: {ID: itemSendBackID, Title: "Rate limit", CreatedBy: "Ada Lovelace", Status: "in_progress"},
		},
	}
	line := &fakeStations{listErr: errors.New("stations exploded")}
	srv := keyGateway(t, adaUser(), line, items, nil)
	resp := keyCall(t, srv, http.MethodGet, itemSendBackPath(itemSendBackID), "", "", "", "sess")
	raw := readBody(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("%d %s", resp.StatusCode, raw)
	}
	var got httpapi.ItemSendBackList
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatal(err)
	}
	want := []httpapi.ItemSendBack{
		{FromStationId: stationFrom, TargetStationId: stationTo, At: tNew.UTC()},
		{FromStationId: stationMid, TargetStationId: stationFrom, At: tMid},
		{FromStationId: stationTo, TargetStationId: stationMid, At: tOld},
	}
	if got.SendBacks == nil || len(got.SendBacks) != len(want) || strings.Contains(raw, `"sendBacks":null`) || !strings.Contains(raw, `"at":"2026-12-12T09:14:03Z"`) {
		t.Fatalf("body %s", raw)
	}
	for i, w := range want {
		g := got.SendBacks[i]
		if g.FromStationId != w.FromStationId || g.TargetStationId != w.TargetStationId || !g.At.Equal(w.At) {
			t.Fatalf("entry %d %+v", i, g)
		}
	}
	var shape struct {
		SendBacks []map[string]any `json:"sendBacks"`
	}
	if json.Unmarshal([]byte(raw), &shape) != nil {
		t.Fatalf("shape %s", raw)
	}
	for _, entry := range shape.SendBacks {
		if len(entry) != 3 || entry["fromStationId"] == nil || entry["targetStationId"] == nil || entry["at"] == nil || strings.Contains(raw, "comment") || strings.Contains(raw, "reason") || strings.Contains(raw, "decider") || strings.Contains(raw, "actor") {
			t.Fatalf("entry %#v body %s", entry, raw)
		}
	}
	since := time.Date(1000, 1, 1, 0, 0, 0, 0, time.UTC)
	cursors := []*string{nil, &c2, &c3}
	if len(items.decIn) != len(cursors) {
		t.Fatalf("calls %+v", items.decIn)
	}
	for i, call := range items.decIn {
		if call.Decision != "send_back" || !call.Since.Equal(since) {
			t.Fatalf("call %d %+v", i, call)
		}
		if cursors[i] == nil {
			if call.Cursor != nil {
				t.Fatalf("cursor %d %+v", i, call.Cursor)
			}
			continue
		}
		if call.Cursor == nil || *call.Cursor != *cursors[i] {
			t.Fatalf("cursor %d %+v", i, call.Cursor)
		}
	}
	if items.gets != 1 || len(items.getIDs) != 1 || items.getIDs[0] != itemSendBackID || items.lists != 0 || line.listN != 0 {
		t.Fatalf("gets %v lists %d stations %d", items.getIDs, items.lists, line.listN)
	}
}

func TestListItemSendBacksEmpty(t *testing.T) {
	c2 := "page-2"
	items := &fakeBoard{
		fail: errors.New("items exploded"),
		decPages: []board.DecisionPage{
			{NextCursor: &c2, Decisions: []board.Decision{
				{ItemID: itemOtherID, Decision: "send_back", StationID: stationFrom, TargetStationID: sp(stationTo), At: time.Date(2026, 12, 12, 9, 14, 3, 0, time.UTC)},
			}},
			{Decisions: []board.Decision{}},
		},
		getByID: map[string]board.Item{
			itemSendBackID: {ID: itemSendBackID, Title: "Rate limit", CreatedBy: "Ada Lovelace"},
		},
	}
	line := &fakeStations{listErr: errors.New("stations exploded")}
	srv := keyGateway(t, adaUser(), line, items, nil)
	resp := keyCall(t, srv, http.MethodGet, itemSendBackPath(itemSendBackID), "", "", "", "sess")
	raw := readBody(t, resp)
	var got httpapi.ItemSendBackList
	if resp.StatusCode != http.StatusOK || json.Unmarshal([]byte(raw), &got) != nil || got.SendBacks == nil || len(got.SendBacks) != 0 || !strings.Contains(raw, `"sendBacks":[]`) || strings.Contains(raw, "null") {
		t.Fatalf("%d %s", resp.StatusCode, raw)
	}
	if items.gets != 1 || len(items.decIn) != 2 || items.lists != 0 || line.listN != 0 {
		t.Fatalf("gets %d decisions %d stations %d", items.gets, len(items.decIn), line.listN)
	}
}

func TestListItemSendBacksItemErrors(t *testing.T) {
	cases := []struct {
		name, message, code, want string
		status                    int
	}{
		{"missing", "item not found", "not_found", "item not found", http.StatusNotFound},
		{"invalid", "item id is wrong", "invalid_request", "item id is wrong", http.StatusBadRequest},
		{"invalid empty", "", "invalid_request", "invalid request", http.StatusBadRequest},
	}
	for _, tc := range cases {
		items := &fakeBoard{
			decErr: errors.New("decisions exploded"),
			getErr: &board.APIError{Status: tc.status, Code: tc.code, Message: tc.message},
			decPages: []board.DecisionPage{{Decisions: []board.Decision{
				{ItemID: itemSendBackID, Decision: "send_back", StationID: stationFrom, TargetStationID: sp(stationTo)},
			}}},
		}
		line := &fakeStations{listErr: errors.New("stations exploded")}
		srv := keyGateway(t, adaUser(), line, items, nil)
		resp := keyCall(t, srv, http.MethodGet, itemSendBackPath(itemSendBackID), "", "", "", "sess")
		if resp.StatusCode != tc.status {
			resp.Body.Close()
			t.Fatalf("%s %d", tc.name, resp.StatusCode)
		}
		assertExactError(t, resp, tc.code, tc.want)
		if items.gets != 1 || len(items.decIn) != 0 || items.lists != 0 || line.listN != 0 {
			t.Fatalf("%s gets %d decisions %d", tc.name, items.gets, len(items.decIn))
		}
	}
}

func TestListItemSendBacksAuth(t *testing.T) {
	items := &fakeBoard{
		fail:   errors.New("items exploded"),
		decErr: errors.New("decisions exploded"),
		getErr: errors.New("get exploded"),
	}
	line := &fakeStations{listErr: errors.New("stations exploded")}
	srv := keyGateway(t, keyAccounts(), line, items, nil)
	path := itemSendBackPath(itemSendBackID)
	badKey := "asm_" + strings.Repeat("b", 43)
	for _, tc := range []struct {
		auth, cookie, message, www string
	}{
		{"", "", "authentication required", ""},
		{bearer(badKey), "", "invalid API key", "Bearer"},
		{bearer(badKey), "sess", "invalid API key", "Bearer"},
	} {
		resp := keyCall(t, srv, http.MethodGet, path, "", tc.auth, "", tc.cookie)
		if tc.www != "" && resp.Header.Get("WWW-Authenticate") != tc.www {
			resp.Body.Close()
			t.Fatalf("www %q", resp.Header.Get("WWW-Authenticate"))
		}
		assertExactError(t, resp, "unauthenticated", tc.message)
	}
	if items.gets != 0 || len(items.decIn) != 0 || items.lists != 0 || line.listN != 0 {
		t.Fatalf("upstream gets %d decisions %d", items.gets, len(items.decIn))
	}
	items.getErr, items.decErr = nil, nil
	ok := keyCall(t, srv, http.MethodGet, path, "", bearer(apiKeySecret), "nope", "")
	raw := readBody(t, ok)
	var got httpapi.ItemSendBackList
	if ok.StatusCode != http.StatusOK || json.Unmarshal([]byte(raw), &got) != nil || got.SendBacks == nil || len(got.SendBacks) != 0 || strings.Contains(raw, apiKeySecret) || strings.Contains(raw, `"sendBacks":null`) {
		t.Fatalf("key %d %s", ok.StatusCode, raw)
	}
	cookie := keyCall(t, srv, http.MethodGet, path, "", "", "", "sess")
	raw = readBody(t, cookie)
	got = httpapi.ItemSendBackList{}
	if cookie.StatusCode != http.StatusOK || json.Unmarshal([]byte(raw), &got) != nil || got.SendBacks == nil || len(got.SendBacks) != 0 || strings.Contains(raw, `"sendBacks":null`) {
		t.Fatalf("cookie %d %s", cookie.StatusCode, raw)
	}
}

func TestListItemSendBacksUpstreamErrors(t *testing.T) {
	same := "same"
	page := board.DecisionPage{
		NextCursor: &same,
		Decisions: []board.Decision{{
			ItemID: itemSendBackID, Decision: "send_back", StationID: stationFrom, TargetStationID: sp(stationTo),
			At: time.Date(2026, 12, 12, 9, 14, 3, 0, time.UTC),
		}},
	}
	cases := []struct {
		name, op, leak string
		item           *fakeBoard
		gets, dec      int
	}{
		{"item", "board read", "item exploded", &fakeBoard{getErr: errors.New("item exploded")}, 1, 0},
		{"page", "list decisions", "page two", &fakeBoard{decPages: []board.DecisionPage{page}, decFail: 2, decErr: errors.New("page two down")}, 1, 2},
		{"cursor", "list decisions", "repeated cursor", &fakeBoard{decPages: []board.DecisionPage{page, page}}, 1, 2},
	}
	for _, tc := range cases {
		tc.item.fail = errors.New("items exploded")
		line := &fakeStations{listErr: errors.New("stations exploded")}
		var logs bytes.Buffer
		log := slog.New(slog.NewTextHandler(&logs, nil))
		srv := keyGateway(t, keyAccounts(), line, tc.item, log)
		resp := keyCall(t, srv, http.MethodGet, itemSendBackPath(itemSendBackID), "", bearer(apiKeySecret), "", "")
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		text := logs.String()
		if resp.StatusCode != http.StatusInternalServerError || strings.Contains(string(body), tc.leak) || strings.Contains(string(body), "stations exploded") || strings.Contains(string(body), "items exploded") || strings.Contains(string(body), apiKeySecret) || !strings.Contains(text, tc.op) || !strings.Contains(text, tc.leak) || strings.Contains(text, apiKeySecret) || strings.Contains(text, "stations exploded") || strings.Contains(text, "items exploded") || tc.item.gets != tc.gets || len(tc.item.decIn) != tc.dec || tc.item.lists != 0 || line.listN != 0 {
			t.Fatalf("%s %d %s gets %d decisions %d log %s", tc.name, resp.StatusCode, body, tc.item.gets, len(tc.item.decIn), text)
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

func itemSendBackPath(id string) string {
	return "/api/items/" + id + "/send-backs"
}
