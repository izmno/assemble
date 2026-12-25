package httpapi_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/gateway/internal/board"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/httpapi" // pragma: allowlist secret
)

const (
	workItemID    = "4f1c0b4e-6c2a-4f0a-9d1e-2b7a6c8d9e10"
	workStationID = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	workWriterID  = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1"
)

func TestListWork(t *testing.T) {
	when := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	exp := time.Date(2026, 12, 13, 14, 30, 0, 0, time.UTC)
	note := "keep"
	station := workStationID
	claim := &board.Claim{By: "Ada", Role: "builder", ExpiresAt: exp}
	items := &fakeBoard{workEntries: []board.WorkEntry{{
		Item: board.Item{
			ID: workItemID, Title: "Rate limit", CreatedBy: "Ada", CreatedAt: when,
			StationID: &station, Status: "in_progress", StatusChangedAt: when, Claim: claim,
		},
		Station:         board.WorkStation{ID: station, Name: "Spec", Artifact: "Spec page"},
		Instructions:    board.WorkInstructions{Guidelines: "Write the spec.", Role: "builder"},
		CurrentArtifact: &board.Artifact{Version: 1, StationID: station, Type: "text", Status: "current", Content: "# spec", Note: &note, CreatedBy: "Ada", CreatedAt: when},
		Feedback: []board.Message{{
			ID: "msg-1", StationID: &station, Kind: "comment", Role: "human", Author: "Ada", Body: "Tighten it.", CreatedAt: when,
		}},
		Claim: claim,
	}}}
	srv := keyGateway(t, adaUser(), nil, items, nil)
	resp := keyCall(t, srv, http.MethodGet, "/api/work?role=builder&stationId="+station, "", "", "", "sess")
	raw := readBody(t, resp)
	if resp.StatusCode != http.StatusOK || items.workRole != "builder" || items.workStation != station || items.workUser != "user-ada" {
		t.Fatalf("builder %d role %s station %s user %s %s", resp.StatusCode, items.workRole, items.workStation, items.workUser, raw)
	}
	var list httpapi.WorkList
	if err := json.Unmarshal([]byte(raw), &list); err != nil || len(list.Work) != 1 {
		t.Fatalf("decode %v %s", err, raw)
	}
	got := list.Work[0]
	if got.Station.Id != station || got.Station.Name != "Spec" || got.Station.Artifact != "Spec page" || got.Instructions.Guidelines != "Write the spec." || got.Instructions.Role != "builder" {
		t.Fatalf("entry %+v", got)
	}
	if got.Claim == nil || got.Item.Claim == nil || got.Claim.By != "Ada" || got.Claim.Role != httpapi.ClaimRoleBuilder || !got.Claim.ExpiresAt.Equal(exp) || got.Item.Claim.By != "Ada" || got.Item.Status == nil || *got.Item.Status != httpapi.InProgress {
		t.Fatalf("claim %+v item %+v", got.Claim, got.Item)
	}
	if got.CurrentArtifact == nil || got.CurrentArtifact.Content != "# spec" || got.CurrentArtifact.Inspections == nil || len(got.Feedback) != 1 || got.Feedback[0].Body != "Tighten it." {
		t.Fatalf("artifact %+v feedback %+v", got.CurrentArtifact, got.Feedback)
	}
	if got.Worker != nil || !strings.Contains(raw, `"worker":null`) {
		t.Fatalf("omitted worker %s", raw)
	}

	items.workEntries = []board.WorkEntry{{
		Item:         board.Item{ID: workItemID, Title: "Rate limit", CreatedBy: "Ada", CreatedAt: when, StationID: &station, Status: "inspecting", StatusChangedAt: when},
		Station:      board.WorkStation{ID: station, Name: "Spec", Artifact: "Spec page"},
		Instructions: board.WorkInstructions{Guidelines: "Check it.", Role: "inspector"},
	}}
	resp = keyCall(t, srv, http.MethodGet, "/api/work?role=inspector", "", "", "", "sess")
	raw = readBody(t, resp)
	if resp.StatusCode != http.StatusOK || items.workRole != "inspector" || items.workStation != "" || items.workUser != "user-ada" {
		t.Fatalf("inspector %d station %q %s", resp.StatusCode, items.workStation, raw)
	}
	if strings.Contains(raw, `"work":null`) || strings.Contains(raw, `"feedback":null`) || !strings.Contains(raw, `"currentArtifact":null`) || !strings.Contains(raw, `"feedback":[]`) || !strings.Contains(raw, `"claim":null`) || !strings.Contains(raw, `"worker":null`) {
		t.Fatalf("nulls %s", raw)
	}
	if json.Unmarshal([]byte(raw), &list) != nil || len(list.Work) != 1 || list.Work[0].CurrentArtifact != nil || list.Work[0].Feedback == nil || list.Work[0].Claim != nil || list.Work[0].Item.Claim != nil || list.Work[0].Item.Status == nil || *list.Work[0].Item.Status != httpapi.ItemStatus("inspecting") || !strings.Contains(raw, `"status":"inspecting"`) {
		t.Fatalf("empty %+v", list.Work)
	}
	if list.Projects == nil || strings.Contains(raw, `"projects":null`) || !strings.Contains(raw, `"projects":[]`) {
		t.Fatalf("projects %s", raw)
	}
}

func TestListWorkAPIKey(t *testing.T) {
	items := &fakeBoard{}
	srv := keyGateway(t, keyAccounts(), nil, items, nil)
	resp := keyCall(t, srv, http.MethodGet, "/api/work?role=inspector&stationId="+workStationID, "", bearer(apiKeySecret), "", "")
	raw := readBody(t, resp)
	if resp.StatusCode != http.StatusOK || items.workUser != apiOwner || items.workRole != "inspector" || items.workStation != workStationID || items.workProject != "" || !strings.Contains(raw, `"work":[]`) || !strings.Contains(raw, `"projects":[]`) {
		t.Fatalf("%d user %s %s", resp.StatusCode, items.workUser, raw)
	}
}

func TestListWorkWorker(t *testing.T) {
	when := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	station := workStationID
	writer := &board.WorkerRef{ID: workWriterID, Name: "Proposal writer"}
	items := &fakeBoard{workEntries: []board.WorkEntry{{
		Item: board.Item{
			ID: workItemID, Title: "Rate limit", CreatedBy: "Ada", CreatedAt: when,
			StationID: &station, Status: "in_progress", StatusChangedAt: when,
		},
		Station:      board.WorkStation{ID: station, Name: "Spec", Artifact: "Spec page"},
		Instructions: board.WorkInstructions{Guidelines: "Write the spec.", Role: "builder"},
		Worker:       writer,
	}}}
	srv := keyGateway(t, adaUser(), nil, items, nil)

	resp := keyCall(t, srv, http.MethodGet, "/api/work?role=builder", "", "", "", "sess")
	raw := readBody(t, resp)
	if resp.StatusCode != http.StatusOK || items.workRole != "builder" || items.workUser != "user-ada" {
		t.Fatalf("builder session %d %s", resp.StatusCode, raw)
	}
	assertWorkWorker(t, raw, workWriterID, "Proposal writer")

	items.workEntries[0].Worker = nil
	resp = keyCall(t, srv, http.MethodGet, "/api/work?role=builder", "", "", "", "sess")
	raw = readBody(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("unassigned %d %s", resp.StatusCode, raw)
	}
	assertWorkWorkerNull(t, raw)

	items.workEntries[0].Instructions = board.WorkInstructions{Guidelines: "Check it.", Role: "inspector"}
	items.workEntries[0].Item.Status = "inspecting"
	items.workEntries[0].Worker = nil
	resp = keyCall(t, srv, http.MethodGet, "/api/work?role=inspector", "", "", "", "sess")
	raw = readBody(t, resp)
	if resp.StatusCode != http.StatusOK || items.workRole != "inspector" {
		t.Fatalf("inspector %d %s", resp.StatusCode, raw)
	}
	assertWorkWorkerNull(t, raw)

	items.workEntries[0].Instructions = board.WorkInstructions{Guidelines: "Write the spec.", Role: "builder"}
	items.workEntries[0].Item.Status = "in_progress"
	items.workEntries[0].Worker = writer
	keySrv := keyGateway(t, keyAccounts(), nil, items, nil)
	resp = keyCall(t, keySrv, http.MethodGet, "/api/work?role=builder", "", bearer(apiKeySecret), "", "")
	raw = readBody(t, resp)
	if resp.StatusCode != http.StatusOK || items.workUser != apiOwner || items.workRole != "builder" {
		t.Fatalf("api key %d user %s %s", resp.StatusCode, items.workUser, raw)
	}
	assertWorkWorker(t, raw, workWriterID, "Proposal writer")

	resp = keyCall(t, srv, http.MethodGet, "/api/work?role=builder", "", "", "", "")
	assertExactError(t, resp, "unauthenticated", "authentication required")
}

func assertWorkWorker(t *testing.T, raw, id, name string) {
	t.Helper()
	var listed struct {
		Work []map[string]any `json:"work"`
	}
	if err := json.Unmarshal([]byte(raw), &listed); err != nil || len(listed.Work) != 1 {
		t.Fatalf("decode %v %s", err, raw)
	}
	if _, ok := listed.Work[0]["worker"]; !ok {
		t.Fatalf("worker omitted %s", raw)
	}
	worker, ok := listed.Work[0]["worker"].(map[string]any)
	if !ok || worker["id"] != id || worker["name"] != name {
		t.Fatalf("worker %+v %s", listed.Work[0]["worker"], raw)
	}
	if !strings.Contains(raw, `"worker":{"id":"`+id+`","name":"`+name+`"}`) {
		t.Fatalf("wire %s", raw)
	}
}

func assertWorkWorkerNull(t *testing.T, raw string) {
	t.Helper()
	var listed struct {
		Work []map[string]any `json:"work"`
	}
	if err := json.Unmarshal([]byte(raw), &listed); err != nil || len(listed.Work) != 1 {
		t.Fatalf("decode %v %s", err, raw)
	}
	if _, ok := listed.Work[0]["worker"]; !ok {
		t.Fatalf("worker omitted %s", raw)
	}
	if listed.Work[0]["worker"] != nil || !strings.Contains(raw, `"worker":null`) {
		t.Fatalf("worker %+v %s", listed.Work[0]["worker"], raw)
	}
}

func TestListWorkQuery(t *testing.T) {
	items := &fakeBoard{}
	srv := keyGateway(t, adaUser(), nil, items, nil)
	cases := []struct{ query, role, station, message string }{
		{"", "", "", "role must be builder or inspector"},
		{"role=reviewer", "reviewer", "", "role must be builder or inspector"},
		{"role=builder&stationId=abc", "builder", "abc", "stationId must be a station id"},
	}
	for _, tc := range cases {
		items.workErr = &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: tc.message}
		resp := keyCall(t, srv, http.MethodGet, "/api/work?"+tc.query, "", "", "", "sess")
		if resp.StatusCode != http.StatusBadRequest || items.workRole != tc.role || items.workStation != tc.station || items.workUser != "user-ada" {
			resp.Body.Close()
			t.Fatalf("%s %d role %q station %q", tc.query, resp.StatusCode, items.workRole, items.workStation)
		}
		assertExactError(t, resp, "invalid_request", tc.message)
	}
	n := items.workN
	for _, query := range []string{"role=builder&role=inspector", "role=builder&stationId=a&stationId=b"} {
		resp := keyCall(t, srv, http.MethodGet, "/api/work?"+query, "", "", "", "sess")
		if resp.StatusCode != http.StatusBadRequest {
			resp.Body.Close()
			t.Fatalf("repeated %s %d", query, resp.StatusCode)
		}
		assertExactError(t, resp, "invalid_request", "invalid request")
	}
	if items.workN != n {
		t.Fatalf("board calls %d want %d", items.workN, n)
	}
	items.workErr = nil
	unknown := "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	resp := keyCall(t, srv, http.MethodGet, "/api/work?role=builder&stationId="+unknown, "", "", "", "sess")
	raw := readBody(t, resp)
	if resp.StatusCode != http.StatusOK || items.workStation != unknown || !strings.Contains(raw, `"work":[]`) || strings.Contains(raw, `"work":null`) || !strings.Contains(raw, `"projects":[]`) {
		t.Fatalf("unknown %d station %s %s", resp.StatusCode, items.workStation, raw)
	}
}

func TestListWorkProjectFilter(t *testing.T) {
	when := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	station := workStationID
	projectID := "7a31c0b4-6c2a-4f0a-9d1e-2b7a6c8d9e10"
	items := &fakeBoard{
		workEntries: []board.WorkEntry{{
			Item: board.Item{
				ID: workItemID, Title: "Rate limit", CreatedBy: "Ada", CreatedAt: when,
				StationID: &station, Status: "in_progress", StatusChangedAt: when,
				Project: &board.ItemProject{ID: projectID, Name: "Goblinery"},
			},
			Station:      board.WorkStation{ID: station, Name: "Spec", Artifact: "Spec page"},
			Instructions: board.WorkInstructions{Guidelines: "Write the spec.", Role: "builder"},
		}},
		workProjects: []board.WorkProject{{ID: projectID, Name: "Goblinery", Rules: "Keep it short."}},
	}
	srv := keyGateway(t, adaUser(), nil, items, nil)

	resp := keyCall(t, srv, http.MethodGet, "/api/work?role=builder&projectId="+projectID, "", "", "", "sess")
	raw := readBody(t, resp)
	var list httpapi.WorkList
	if resp.StatusCode != http.StatusOK || items.workProject != projectID || items.workRole != "builder" || json.Unmarshal([]byte(raw), &list) != nil || len(list.Work) != 1 || len(list.Projects) != 1 {
		t.Fatalf("uuid %d project %s %s", resp.StatusCode, items.workProject, raw)
	}
	if list.Projects[0].Id != projectID || list.Projects[0].Name != "Goblinery" || list.Projects[0].Rules != "Keep it short." {
		t.Fatalf("projects %+v", list.Projects)
	}

	items.workEntries = nil
	items.workProjects = nil
	resp = keyCall(t, srv, http.MethodGet, "/api/work?role=builder&projectId=none", "", "", "", "sess")
	raw = readBody(t, resp)
	if resp.StatusCode != http.StatusOK || items.workProject != "none" || !strings.Contains(raw, `"work":[]`) || !strings.Contains(raw, `"projects":[]`) {
		t.Fatalf("none %d project %s %s", resp.StatusCode, items.workProject, raw)
	}

	unknown := "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	resp = keyCall(t, srv, http.MethodGet, "/api/work?role=builder&projectId="+unknown, "", "", "", "sess")
	raw = readBody(t, resp)
	if resp.StatusCode != http.StatusOK || items.workProject != unknown || !strings.Contains(raw, `"work":[]`) || !strings.Contains(raw, `"projects":[]`) {
		t.Fatalf("unknown %d project %s %s", resp.StatusCode, items.workProject, raw)
	}

	n := items.workN
	for _, query := range []string{"role=builder&projectId=not-a-uuid", "role=builder&projectId=NONE"} {
		resp = keyCall(t, srv, http.MethodGet, "/api/work?"+query, "", "", "", "sess")
		if resp.StatusCode != http.StatusBadRequest {
			resp.Body.Close()
			t.Fatalf("%s %d", query, resp.StatusCode)
		}
		assertExactError(t, resp, "invalid_request", "invalid request")
	}
	if items.workN != n {
		t.Fatalf("board calls %d want %d", items.workN, n)
	}

	resp = keyCall(t, srv, http.MethodGet, "/api/work?role=builder&projectId="+projectID+"&projectId=none", "", "", "", "sess")
	if resp.StatusCode != http.StatusBadRequest {
		resp.Body.Close()
		t.Fatalf("repeated %d", resp.StatusCode)
	}
	assertExactError(t, resp, "invalid_request", "invalid request")
}

func TestClaimAndReleaseWork(t *testing.T) {
	exp := time.Date(2026, 12, 13, 14, 30, 0, 0, time.UTC)
	items := &fakeBoard{claimReply: board.Claim{By: "Ada", Role: "builder", ExpiresAt: exp}}
	srv := keyGateway(t, adaUser(), nil, items, nil)
	path := "/api/work/" + workItemID + "/claim"
	for range 2 {
		resp := keyCall(t, srv, http.MethodPost, path, `{"role":"builder"}`, "", "assemble", "sess")
		raw := readBody(t, resp)
		var body httpapi.ClaimResponse
		if resp.StatusCode != http.StatusOK || json.Unmarshal([]byte(raw), &body) != nil || body.Claim.By != "Ada" || body.Claim.Role != httpapi.ClaimRoleBuilder || !body.Claim.ExpiresAt.Equal(exp) {
			t.Fatalf("claim %d %s", resp.StatusCode, raw)
		}
	}
	if items.claimN != 2 || items.claimItem != workItemID || items.claimRole != "builder" || items.claimUser != "user-ada" {
		t.Fatalf("recorded n %d item %s role %s user %s", items.claimN, items.claimItem, items.claimRole, items.claimUser)
	}
	cases := []struct {
		err       error
		status    int
		code, msg string
	}{
		{&board.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "gone"}, http.StatusNotFound, "not_found", "item not found"},
		{&board.APIError{Status: http.StatusConflict, Code: "already_claimed", Message: "item is claimed by someone else"}, http.StatusConflict, "already_claimed", "item is claimed by someone else"},
		{&board.APIError{Status: http.StatusConflict, Code: "not_claimable", Message: "item has no work for that role"}, http.StatusConflict, "not_claimable", "item has no work for that role"},
		{&board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "role must be builder or inspector"}, http.StatusBadRequest, "invalid_request", "role must be builder or inspector"},
	}
	for _, tc := range cases {
		items.claimErr = tc.err
		resp := keyCall(t, srv, http.MethodPost, path, `{"role":"reviewer"}`, "", "assemble", "sess")
		if resp.StatusCode != tc.status || items.claimRole != "reviewer" {
			resp.Body.Close()
			t.Fatalf("%s %d role %s", tc.code, resp.StatusCode, items.claimRole)
		}
		assertExactError(t, resp, tc.code, tc.msg)
	}
	n := items.claimN
	for _, body := range []string{`not-json`, `{"role":"builder","userId":"user-ada"}`} {
		resp := keyCall(t, srv, http.MethodPost, path, body, "", "assemble", "sess")
		if resp.StatusCode != http.StatusBadRequest {
			resp.Body.Close()
			t.Fatalf("body %s %d", body, resp.StatusCode)
		}
		assertExactError(t, resp, "invalid_request", "invalid JSON body")
	}
	if items.claimN != n {
		t.Fatalf("claim calls %d want %d", items.claimN, n)
	}

	items.claimErr = nil
	resp := keyCall(t, srv, http.MethodDelete, path, "", "", "assemble", "sess")
	if raw := readBody(t, resp); resp.StatusCode != http.StatusNoContent || raw != "" || items.releaseItem != workItemID || items.releaseUser != "user-ada" {
		t.Fatalf("release %d %q user %s", resp.StatusCode, raw, items.releaseUser)
	}
	items.releaseErr = &board.APIError{Status: http.StatusConflict, Code: "already_claimed", Message: "item is claimed by someone else"}
	resp = keyCall(t, srv, http.MethodDelete, path, "", "", "assemble", "sess")
	assertExactError(t, resp, "already_claimed", "item is claimed by someone else")
	items.releaseErr = &board.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "missing"}
	resp = keyCall(t, srv, http.MethodDelete, path, "", "", "assemble", "sess")
	assertExactError(t, resp, "not_found", "item not found")
}

func TestWorkAuth(t *testing.T) {
	items := &fakeBoard{claimReply: board.Claim{By: "Ada", Role: "inspector", ExpiresAt: time.Date(2026, 12, 13, 14, 30, 0, 0, time.UTC)}}
	srv := keyGateway(t, keyAccounts(), nil, items, nil)
	path := "/api/work/" + workItemID + "/claim"
	for _, call := range []struct{ method, p, body string }{
		{http.MethodPost, path, `{"role":"inspector"}`},
		{http.MethodDelete, path, ""},
	} {
		resp := keyCall(t, srv, call.method, call.p, call.body, "", "", "sess")
		if resp.StatusCode != http.StatusForbidden {
			resp.Body.Close()
			t.Fatalf("csrf %s %d", call.method, resp.StatusCode)
		}
		assertExactError(t, resp, "forbidden", "missing X-Requested-With header")
	}
	if items.claimN != 0 || items.releaseN != 0 {
		t.Fatalf("csrf calls claim %d release %d", items.claimN, items.releaseN)
	}
	resp := keyCall(t, srv, http.MethodPost, path, `{"role":"inspector"}`, bearer(apiKeySecret), "", "")
	if resp.StatusCode != http.StatusOK || items.claimUser != apiOwner {
		raw := readBody(t, resp)
		t.Fatalf("key claim %d user %s %s", resp.StatusCode, items.claimUser, raw)
	}
	resp.Body.Close()
	resp = keyCall(t, srv, http.MethodDelete, path, "", bearer(apiKeySecret), "", "")
	if raw := readBody(t, resp); resp.StatusCode != http.StatusNoContent || raw != "" || items.releaseUser != apiOwner {
		t.Fatalf("key release %d user %s %q", resp.StatusCode, items.releaseUser, raw)
	}
	for _, call := range []struct{ method, p, body string }{
		{http.MethodGet, "/api/work?role=builder", ""},
		{http.MethodPost, path, `{"role":"builder"}`},
		{http.MethodDelete, path, ""},
	} {
		resp = keyCall(t, srv, call.method, call.p, call.body, "", "assemble", "")
		assertExactError(t, resp, "unauthenticated", "authentication required")
		resp = keyCall(t, srv, call.method, call.p, call.body, bearer("asm_"+strings.Repeat("b", 43)), "assemble", "")
		if resp.Header.Get("WWW-Authenticate") != "Bearer" {
			resp.Body.Close()
			t.Fatalf("www %s %q", call.method, resp.Header.Get("WWW-Authenticate"))
		}
		assertExactError(t, resp, "unauthenticated", "invalid API key")
	}
	n := items.workN
	resp = keyCall(t, srv, http.MethodGet, "/api/work?role=builder&role=builder", "", "", "", "")
	assertExactError(t, resp, "unauthenticated", "authentication required")
	if items.workN != n {
		t.Fatalf("unauthenticated list called the board")
	}
}

func TestWorkBoardFailure(t *testing.T) {
	var logs bytes.Buffer
	items := &fakeBoard{
		workErr:    errors.New("list down"),
		claimErr:   errors.New("claim down"),
		releaseErr: errors.New("release down"),
	}
	srv := keyGateway(t, adaUser(), nil, items, slog.New(slog.NewTextHandler(&logs, nil)))
	path := "/api/work/" + workItemID + "/claim"
	for _, call := range []struct{ method, p, body, op, secret string }{
		{http.MethodGet, "/api/work?role=builder", "", "list work", "list down"},
		{http.MethodPost, path, `{"role":"builder"}`, "claim work", "claim down"},
		{http.MethodDelete, path, "", "release work", "release down"},
	} {
		resp := keyCall(t, srv, call.method, call.p, call.body, "", "assemble", "sess")
		raw := readBody(t, resp)
		if resp.StatusCode != http.StatusInternalServerError || strings.Contains(raw, call.secret) || !strings.Contains(logs.String(), call.op) || !strings.Contains(logs.String(), call.secret) {
			t.Fatalf("%s %d %s log %s", call.op, resp.StatusCode, raw, logs.String())
		}
	}
}

func TestItemClaimField(t *testing.T) {
	when := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	exp := time.Date(2026, 12, 13, 14, 30, 0, 0, time.UTC)
	station := workStationID
	claimed := board.Item{
		ID: "claimed", Title: "Claimed", CreatedBy: "Ada", CreatedAt: when, StationID: &station,
		Status: "in_progress", StatusChangedAt: when, Claim: &board.Claim{By: "Ada", Role: "builder", ExpiresAt: exp},
	}
	open := board.Item{ID: "open", Title: "Open", CreatedBy: "Ada", CreatedAt: when, Status: "done", StatusChangedAt: when}
	items := &fakeBoard{items: []board.Item{claimed, open}, userIDs: []string{"user-ada", "user-ada"}, getReply: &claimed}
	srv := keyGateway(t, adaUser(), nil, items, nil)
	resp := keyCall(t, srv, http.MethodGet, "/api/items", "", "", "", "sess")
	raw := readBody(t, resp)
	var list httpapi.ItemList
	if resp.StatusCode != http.StatusOK || json.Unmarshal([]byte(raw), &list) != nil || len(list.Items) != 2 {
		t.Fatalf("list %d %s", resp.StatusCode, raw)
	}
	if list.Items[0].Id != "open" || list.Items[0].Claim != nil || !strings.Contains(raw, `"claim":null`) {
		t.Fatalf("open %+v", list.Items[0])
	}
	if list.Items[1].Id != "claimed" || list.Items[1].Claim == nil || list.Items[1].Claim.By != "Ada" || !list.Items[1].Claim.ExpiresAt.Equal(exp) {
		t.Fatalf("claimed %+v", list.Items[1].Claim)
	}
	resp = keyCall(t, srv, http.MethodGet, "/api/items/claimed", "", "", "", "sess")
	raw = readBody(t, resp)
	var item httpapi.Item
	if resp.StatusCode != http.StatusOK || json.Unmarshal([]byte(raw), &item) != nil || item.Claim == nil || item.Claim.Role != httpapi.ClaimRoleBuilder || item.Claim.By != "Ada" {
		t.Fatalf("detail %d %s", resp.StatusCode, raw)
	}
}
