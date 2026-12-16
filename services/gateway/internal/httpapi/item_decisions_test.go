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

func decisionsBoard(pages ...board.DecisionPage) *fakeBoard {
	return &fakeBoard{
		fail:     errors.New("items exploded"),
		decPages: pages,
		getByID: map[string]board.Item{
			itemSendBackID: {ID: itemSendBackID, Title: "Rate limit", CreatedBy: "Ada Lovelace", Status: "in_progress"},
		},
	}
}

func TestListItemDecisions(t *testing.T) {
	jst := time.FixedZone("JST", 9*3600)
	tNew := time.Date(2026, 12, 12, 18, 14, 3, 0, jst)
	tOld := time.Date(2026, 12, 11, 9, 14, 3, 0, time.UTC)
	note := "Needs a test for the retry path"
	items := decisionsBoard(board.DecisionPage{Decisions: []board.Decision{
		{ItemID: itemSendBackID, Decision: "send_back", StationID: stationFrom, TargetStationID: sp(stationTo), ArtifactVersion: 3, Comment: &note, DecidedBy: "Grace Hopper", At: tNew},
		{ItemID: itemSendBackID, Decision: "approve", StationID: stationTo, ArtifactVersion: 1, DecidedBy: "", At: tOld},
	}})
	line := &fakeStations{listErr: errors.New("stations exploded")}
	srv := keyGateway(t, adaUser(), line, items, nil)
	resp := keyCall(t, srv, http.MethodGet, itemDecisionsPath(itemSendBackID), "", "", "", "sess")
	raw := readBody(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("%d %s", resp.StatusCode, raw)
	}
	var got httpapi.ItemDecisionList
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Decisions) != 2 || got.NextCursor != nil || !strings.Contains(raw, `"nextCursor":null`) || !strings.Contains(raw, `"at":"2026-12-12T09:14:03Z"`) {
		t.Fatalf("body %s", raw)
	}
	first, second := got.Decisions[0], got.Decisions[1]
	if first.Decision != httpapi.ItemDecisionDecisionSendBack || first.StationId != stationFrom || first.TargetStationId == nil || *first.TargetStationId != stationTo || first.ArtifactVersion != 3 || first.Comment == nil || *first.Comment != note || first.DecidedBy != "Grace Hopper" || !first.At.Equal(tNew) {
		t.Fatalf("first %+v", first)
	}
	if second.Decision != httpapi.ItemDecisionDecisionApprove || second.StationId != stationTo || second.TargetStationId != nil || second.ArtifactVersion != 1 || second.Comment != nil || second.DecidedBy != "" || !second.At.Equal(tOld) {
		t.Fatalf("second %+v", second)
	}
	var shape struct {
		Decisions []map[string]any `json:"decisions"`
	}
	if json.Unmarshal([]byte(raw), &shape) != nil {
		t.Fatalf("shape %s", raw)
	}
	for _, entry := range shape.Decisions {
		if len(entry) != 7 || strings.Contains(raw, "itemId") {
			t.Fatalf("entry %#v", entry)
		}
		for _, key := range []string{"decision", "stationId", "targetStationId", "artifactVersion", "comment", "decidedBy", "at"} {
			if _, ok := entry[key]; !ok {
				t.Fatalf("missing %s in %#v", key, entry)
			}
		}
	}
	if len(items.decIn) != 1 || items.decIn[0].ItemID != itemSendBackID || items.decIn[0].Cursor != nil || items.decIn[0].Decision != "" {
		t.Fatalf("calls %+v", items.decIn)
	}
	if items.gets != 1 || items.getIDs[0] != itemSendBackID || items.lists != 0 || line.listN != 0 {
		t.Fatalf("gets %v lists %d stations %d", items.getIDs, items.lists, line.listN)
	}
}

func TestListItemDecisionsEmpty(t *testing.T) {
	items := decisionsBoard()
	srv := keyGateway(t, adaUser(), &fakeStations{}, items, nil)
	resp := keyCall(t, srv, http.MethodGet, itemDecisionsPath(itemSendBackID), "", "", "", "sess")
	raw := readBody(t, resp)
	if resp.StatusCode != http.StatusOK || strings.TrimSpace(raw) != `{"decisions":[],"nextCursor":null}` {
		t.Fatalf("%d %q", resp.StatusCode, raw)
	}
}

func TestListItemDecisionsPaging(t *testing.T) {
	base := time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)
	all := make([]board.Decision, 150)
	for i := range all {
		all[i] = board.Decision{ItemID: itemSendBackID, Decision: "request_changes", StationID: stationFrom, ArtifactVersion: 150 - i, DecidedBy: "Ada Lovelace", At: base.Add(-time.Duration(i) * time.Minute)}
	}
	next := "page/2 +x"
	items := decisionsBoard(
		board.DecisionPage{Decisions: all[:100], NextCursor: &next},
		board.DecisionPage{Decisions: all[100:]},
	)
	srv := keyGateway(t, adaUser(), &fakeStations{}, items, nil)

	resp := keyCall(t, srv, http.MethodGet, itemDecisionsPath(itemSendBackID), "", "", "", "sess")
	raw := readBody(t, resp)
	var page httpapi.ItemDecisionList
	if resp.StatusCode != http.StatusOK || json.Unmarshal([]byte(raw), &page) != nil || len(page.Decisions) != 100 || page.NextCursor == nil || *page.NextCursor != next {
		t.Fatalf("first %d %d %v", resp.StatusCode, len(page.Decisions), page.NextCursor)
	}
	if page.Decisions[0].ArtifactVersion != 150 || page.Decisions[99].ArtifactVersion != 51 {
		t.Fatalf("order %d %d", page.Decisions[0].ArtifactVersion, page.Decisions[99].ArtifactVersion)
	}

	path := itemDecisionsPath(itemSendBackID) + "?cursor=" + strings.NewReplacer("/", "%2F", " ", "%20", "+", "%2B").Replace(next)
	resp = keyCall(t, srv, http.MethodGet, path, "", "", "", "sess")
	raw = readBody(t, resp)
	page = httpapi.ItemDecisionList{}
	if resp.StatusCode != http.StatusOK || json.Unmarshal([]byte(raw), &page) != nil || len(page.Decisions) != 50 || page.NextCursor != nil || !strings.Contains(raw, `"nextCursor":null`) {
		t.Fatalf("second %d %s", resp.StatusCode, raw)
	}
	if page.Decisions[0].ArtifactVersion != 50 || page.Decisions[49].ArtifactVersion != 1 {
		t.Fatalf("order %d %d", page.Decisions[0].ArtifactVersion, page.Decisions[49].ArtifactVersion)
	}
	if len(items.decIn) != 2 || items.decIn[0].Cursor != nil || items.decIn[1].Cursor == nil || *items.decIn[1].Cursor != next || items.decIn[1].ItemID != itemSendBackID {
		t.Fatalf("calls %+v", items.decIn)
	}
}

func TestListItemDecisionsBadCursor(t *testing.T) {
	items := decisionsBoard()
	items.decErr = &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "cursor is not valid"}
	srv := keyGateway(t, adaUser(), &fakeStations{}, items, nil)
	resp := keyCall(t, srv, http.MethodGet, itemDecisionsPath(itemSendBackID)+"?cursor=nope", "", "", "", "sess")
	assertExactError(t, resp, "invalid_request", "invalid request")
	if len(items.decIn) != 1 || items.decIn[0].Cursor == nil || *items.decIn[0].Cursor != "nope" {
		t.Fatalf("calls %+v", items.decIn)
	}
	resp = keyCall(t, srv, http.MethodGet, itemDecisionsPath(itemSendBackID)+"?cursor=a&cursor=b", "", "", "", "sess")
	assertExactError(t, resp, "invalid_request", "invalid request")
	if len(items.decIn) != 1 {
		t.Fatalf("calls %+v", items.decIn)
	}
}

func TestListItemDecisionsItemErrors(t *testing.T) {
	cases := []struct {
		name, message, code, want string
		status                    int
	}{
		{"missing", "item not found", "not_found", "item not found", http.StatusNotFound},
		{"invalid", "item id is wrong", "invalid_request", "item id is wrong", http.StatusBadRequest},
	}
	for _, tc := range cases {
		items := decisionsBoard(board.DecisionPage{Decisions: []board.Decision{{ItemID: itemSendBackID, Decision: "approve", StationID: stationFrom}}})
		items.getErr = &board.APIError{Status: tc.status, Code: tc.code, Message: tc.message}
		srv := keyGateway(t, adaUser(), &fakeStations{}, items, nil)
		resp := keyCall(t, srv, http.MethodGet, itemDecisionsPath(itemSendBackID), "", "", "", "sess")
		if resp.StatusCode != tc.status {
			resp.Body.Close()
			t.Fatalf("%s %d", tc.name, resp.StatusCode)
		}
		assertExactError(t, resp, tc.code, tc.want)
		if items.gets != 1 || len(items.decIn) != 0 {
			t.Fatalf("%s gets %d decisions %d", tc.name, items.gets, len(items.decIn))
		}
	}
}

func TestListItemDecisionsAuth(t *testing.T) {
	items := decisionsBoard()
	items.getErr = errors.New("get exploded")
	items.decErr = errors.New("decisions exploded")
	srv := keyGateway(t, keyAccounts(), &fakeStations{}, items, nil)
	path := itemDecisionsPath(itemSendBackID)
	badKey := "asm_" + strings.Repeat("b", 43)
	for _, tc := range []struct {
		auth, cookie, message, www string
	}{
		{"", "", "authentication required", ""},
		{bearer(badKey), "", "invalid API key", "Bearer"},
	} {
		resp := keyCall(t, srv, http.MethodGet, path, "", tc.auth, "", tc.cookie)
		if resp.StatusCode != http.StatusUnauthorized || tc.www != "" && resp.Header.Get("WWW-Authenticate") != tc.www {
			resp.Body.Close()
			t.Fatalf("%d www %q", resp.StatusCode, resp.Header.Get("WWW-Authenticate"))
		}
		assertExactError(t, resp, "unauthenticated", tc.message)
	}
	if items.gets != 0 || len(items.decIn) != 0 {
		t.Fatalf("upstream gets %d decisions %d", items.gets, len(items.decIn))
	}
	items.getErr, items.decErr = nil, nil
	for name, resp := range map[string]*http.Response{
		"key":    keyCall(t, srv, http.MethodGet, path, "", bearer(apiKeySecret), "", ""),
		"cookie": keyCall(t, srv, http.MethodGet, path, "", "", "", "sess"),
	} {
		raw := readBody(t, resp)
		if resp.StatusCode != http.StatusOK || !strings.Contains(raw, `"decisions":[]`) || strings.Contains(raw, apiKeySecret) {
			t.Fatalf("%s %d %s", name, resp.StatusCode, raw)
		}
	}
}

func TestListItemDecisionsUpstreamErrors(t *testing.T) {
	cases := []struct {
		name, op, leak string
		err            error
		dec            int
	}{
		{"plain", "list item decisions", "decisions exploded", errors.New("decisions exploded"), 1},
		{"board 503", "list item decisions", "board unavailable", &board.APIError{Status: http.StatusServiceUnavailable, Code: "unavailable", Message: "board unavailable"}, 1},
		{"board 404", "list item decisions", "gone away", &board.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "gone away"}, 1},
	}
	for _, tc := range cases {
		items := decisionsBoard()
		items.decErr = tc.err
		var logs bytes.Buffer
		srv := keyGateway(t, keyAccounts(), &fakeStations{}, items, slog.New(slog.NewTextHandler(&logs, nil)))
		resp := keyCall(t, srv, http.MethodGet, itemDecisionsPath(itemSendBackID), "", bearer(apiKeySecret), "", "")
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		text := logs.String()
		if resp.StatusCode != http.StatusInternalServerError || strings.Contains(string(body), tc.leak) || !strings.Contains(text, tc.op) || !strings.Contains(text, tc.leak) || strings.Contains(text, apiKeySecret) || len(items.decIn) != tc.dec {
			t.Fatalf("%s %d %s log %s", tc.name, resp.StatusCode, body, text)
		}
		if strings.TrimSpace(string(body)) != `{"error":{"code":"internal","message":"internal error"}}` {
			t.Fatalf("%s body %s", tc.name, body)
		}
	}
}

func itemDecisionsPath(id string) string {
	return "/api/items/" + id + "/decisions"
}
