package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/gateway/internal/accounts" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/board"    // pragma: allowlist secret
)

func TestReadItemAndVersions(t *testing.T) {
	when := time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC)
	desc := "Limit login attempts"
	src := "https://example.com/spec"
	station := stationA
	note := "keep"
	summary := "ship it"
	items := &fakeBoard{
		getReply: &board.Item{
			ID: artifactID, Title: "Rate limit", Description: &desc, Source: &src,
			CreatedBy: "Ada Lovelace", CreatedAt: when, StationID: &station,
			Status: "in_progress", StatusChangedAt: when,
		},
		artList: []board.ArtifactSummary{
			{Version: 2, StationID: stationA, Type: "text", Status: "current", CreatedBy: "Ada", CreatedAt: when},
			{Version: 1, StationID: "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb", Type: "text", Status: "superseded", Note: &note, CreatedBy: "Grace", CreatedAt: when},
		},
		artReply: &board.Artifact{
			Version: 2, StationID: stationA, Type: "text", Status: "current", Content: "# hello",
			CreatedBy: "Ada Lovelace", CreatedAt: when,
			Inspections: []board.Inspection{{
				By: "Grace", UserID: "user-grace", Kind: "human", Verdict: "findings", Summary: &summary, At: when,
			}},
		},
	}
	srv := artifactServer(t, adaUser(), items, nil)
	itemResp := keyCall(t, srv, http.MethodGet, itemReadPath(artifactID), "", "", "", "sess")
	var item itemJSON
	if err := json.NewDecoder(itemResp.Body).Decode(&item); err != nil {
		t.Fatal(err)
	}
	itemResp.Body.Close()
	if itemResp.StatusCode != http.StatusOK || item.ID != artifactID || item.Title != "Rate limit" || item.Description == nil || *item.Description != desc || item.Source == nil || *item.Source != src || item.CreatedBy != "Ada Lovelace" || item.StationID == nil || *item.StationID != stationA || item.Status != "in_progress" || item.StatusChangedAt == "" || items.getItem != artifactID {
		t.Fatalf("%d %+v item %s", itemResp.StatusCode, item, items.getItem)
	}

	listResp := keyCall(t, srv, http.MethodGet, artifactPath(artifactID), "", "", "nope", "sess")
	raw := readBody(t, listResp)
	if listResp.StatusCode != http.StatusOK || strings.Contains(raw, `"content"`) || strings.Contains(raw, `"inspections"`) || strings.Contains(raw, `"link"`) {
		t.Fatalf("list %d %s", listResp.StatusCode, raw)
	}
	var listed struct {
		Artifacts []struct {
			Version int     `json:"version"`
			Status  string  `json:"status"`
			Note    *string `json:"note"`
		} `json:"artifacts"`
	}
	if err := json.Unmarshal([]byte(raw), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Artifacts) != 2 || listed.Artifacts[0].Version != 2 || listed.Artifacts[0].Note != nil || listed.Artifacts[0].Status != "current" || listed.Artifacts[1].Version != 1 || listed.Artifacts[1].Note == nil || *listed.Artifacts[1].Note != "keep" || !strings.Contains(raw, `"note":null`) {
		t.Fatalf("order %+v %s", listed.Artifacts, raw)
	}

	empty := &fakeBoard{}
	emptySrv := artifactServer(t, adaUser(), empty, nil)
	none := keyCall(t, emptySrv, http.MethodGet, artifactPath(artifactID), "", "", "", "sess")
	if strings.TrimSpace(readBody(t, none)) != `{"artifacts":[]}` || none.StatusCode != http.StatusOK {
		t.Fatalf("empty %d", none.StatusCode)
	}

	one := keyCall(t, srv, http.MethodGet, versionPath(artifactID, "2", "stationId="+stationA), "", "", "", "sess")
	body := readBody(t, one)
	if one.StatusCode != http.StatusOK || items.artVersion != 2 || items.artStation != stationA || items.artGetID != artifactID {
		t.Fatalf("%d version %d station %s %s", one.StatusCode, items.artVersion, items.artStation, body)
	}
	for _, want := range []string{`"content":"# hello"`, `"note":null`, `"inspections":[`, `"findings":[]`, `"summary":"ship it"`, `"status":"current"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing %s in %s", want, body)
		}
	}
	if strings.Contains(body, `"findings":null`) || strings.Contains(body, `"inspections":null`) {
		t.Fatalf("null slice %s", body)
	}

	for _, status := range []string{"superseded", "outdated"} {
		items.artReply.Status = status
		resp := keyCall(t, srv, http.MethodGet, versionPath(artifactID, "2", "stationId="+stationA), "", "", "", "sess")
		text := readBody(t, resp)
		if resp.StatusCode != http.StatusOK || !strings.Contains(text, `"status":"`+status+`"`) {
			t.Fatalf("%s %d %s", status, resp.StatusCode, text)
		}
	}
}

func TestReadWithAPIKey(t *testing.T) {
	items := &fakeBoard{}
	users := keyAccounts()
	srv := keyGateway(t, users, nil, items, nil)
	for _, path := range readPaths(artifactID) {
		resp := keyCall(t, srv, http.MethodGet, path, "", bearer(apiKeySecret), "nope", "")
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s %d %s", path, resp.StatusCode, readBody(t, resp))
		}
		resp.Body.Close()
	}
	if users.sessions != 0 || items.gets != 1 || items.artLists != 1 || items.artGets != 1 || items.artStation != stationA || items.artVersion != 1 {
		t.Fatalf("sessions %d gets %d lists %d ones %d station %s version %d", users.sessions, items.gets, items.artLists, items.artGets, items.artStation, items.artVersion)
	}
}

func TestReadUnauthenticated(t *testing.T) {
	items := &fakeBoard{}
	srv := artifactServer(t, adaUser(), items, nil)
	for _, path := range readPaths(artifactID) {
		assertExactError(t, keyCall(t, srv, http.MethodGet, path, "", "", "", ""), "unauthenticated", "authentication required")
	}
	assertExactError(t, keyCall(t, srv, http.MethodGet, itemReadPath(artifactID), "", bearer("asm_"+strings.Repeat("b", 43)), "", ""), "unauthenticated", "invalid API key")
	if items.gets+items.artLists+items.artGets != 0 {
		t.Fatal("board called")
	}

	users := adaUser()
	users.bySession = map[string]accounts.User{}
	staleSrv := artifactServer(t, users, items, nil)
	for _, path := range readPaths(artifactID) {
		resp := keyCall(t, staleSrv, http.MethodGet, path, "", "", "", "stale")
		if !strings.Contains(resp.Header.Get("Set-Cookie"), "assemble_session=;") {
			resp.Body.Close()
			t.Fatalf("cookie %q", resp.Header.Get("Set-Cookie"))
		}
		assertExactError(t, resp, "unauthenticated", "authentication required")
	}
	if items.gets+items.artLists+items.artGets != 0 {
		t.Fatal("board called after stale cookie")
	}
}

func TestReadBinderRejectsBeforeBoard(t *testing.T) {
	items := &fakeBoard{}
	srv := artifactServer(t, adaUser(), items, nil)
	paths := []string{
		artifactPath(artifactID) + "/1",
		artifactPath(artifactID) + "/1?stationId=" + stationA + "&stationId=" + stationA,
		artifactPath(artifactID) + "/nope?stationId=" + stationA,
		artifactPath(artifactID) + "/1.5?stationId=" + stationA,
		artifactPath(artifactID) + "/9223372036854775808?stationId=" + stationA,
	}
	for _, path := range paths {
		assertExactError(t, keyCall(t, srv, http.MethodGet, path, "", "", "", "sess"), "invalid_request", "invalid request")
	}
	if items.artGets != 0 || items.gets != 0 || items.artLists != 0 {
		t.Fatalf("board gets %d lists %d ones %d", items.gets, items.artLists, items.artGets)
	}
}

func TestReadBoardErrors(t *testing.T) {
	items := &fakeBoard{}
	srv := artifactServer(t, adaUser(), items, nil)
	forwarded := []struct {
		version int
		query   string
		message string
	}{
		{0, "stationId=not-a-uuid", "stationId must be a station id"},
		{0, "stationId=" + stationA, "version must be a positive integer"},
		{-1, "stationId=" + stationA, "version must be a positive integer"},
		{4294967296, "stationId=" + stationA, "version must be a positive integer"},
	}
	for _, tc := range forwarded {
		items.artGetErr = &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: tc.message}
		path := versionPath(artifactID, strconv.Itoa(tc.version), tc.query)
		assertExactError(t, keyCall(t, srv, http.MethodGet, path, "", "", "", "sess"), "invalid_request", tc.message)
		if items.artVersion != tc.version || items.artStation != strings.TrimPrefix(tc.query, "stationId=") {
			t.Fatalf("version %d station %s", items.artVersion, items.artStation)
		}
	}
	items.artGetErr = &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request"}
	assertExactError(t, keyCall(t, srv, http.MethodGet, versionPath(artifactID, "1", "stationId="+stationA), "", "", "", "sess"), "invalid_request", "invalid request")

	items.getErr = &board.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "item not found"}
	items.artListErr = items.getErr
	items.artGetErr = items.getErr
	for _, path := range []string{itemReadPath("not-a-uuid"), artifactPath("not-a-uuid"), versionPath("not-a-uuid", "1", "stationId="+stationA)} {
		assertExactError(t, keyCall(t, srv, http.MethodGet, path, "", "", "", "sess"), "not_found", "item not found")
	}
	if items.getItem != "not-a-uuid" || items.artListID != "not-a-uuid" || items.artGetID != "not-a-uuid" {
		t.Fatalf("ids %s %s %s", items.getItem, items.artListID, items.artGetID)
	}
	items.getErr = &board.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "gone"}
	assertExactError(t, keyCall(t, srv, http.MethodGet, itemReadPath(artifactID), "", "", "", "sess"), "not_found", "item not found")
	items.artGetErr = &board.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "artifact not found"}
	assertExactError(t, keyCall(t, srv, http.MethodGet, versionPath(artifactID, "9", "stationId="+stationA), "", "", "", "sess"), "not_found", "artifact not found")

	slash := url.PathEscape("a/b")
	items.getErr = &board.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "item not found"}
	assertExactError(t, keyCall(t, srv, http.MethodGet, "/api/items/"+slash, "", "", "", "sess"), "not_found", "item not found")
	if items.getItem != "a/b" {
		t.Fatalf("escaped item %q", items.getItem)
	}

	internal := []error{
		&board.APIError{Status: http.StatusInternalServerError, Code: "internal", Message: "board request failed"},
		&board.APIError{Status: http.StatusBadGateway, Code: "internal", Message: "bad gateway"},
		&board.APIError{Status: http.StatusConflict, Code: "other", Message: "nope"},
		context.DeadlineExceeded,
		errors.New("connection refused"),
		errors.New("decode board response: invalid character"),
	}
	for _, err := range internal {
		items.getErr, items.artListErr, items.artGetErr = err, err, err
		for _, path := range readPaths(artifactID) {
			resp := keyCall(t, srv, http.MethodGet, path, "", "", "", "sess")
			if resp.StatusCode != http.StatusInternalServerError {
				t.Fatalf("%v %s %d", err, path, resp.StatusCode)
			}
			assertExactError(t, resp, "internal", "internal error")
		}
	}
}

func TestReadMethodsAndTrailingSlash(t *testing.T) {
	items := &fakeBoard{}
	srv := artifactServer(t, adaUser(), items, nil)
	put := keyCall(t, srv, http.MethodPut, itemReadPath(artifactID), "", "", "", "sess")
	if put.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("PUT %d", put.StatusCode)
	}
	assertExactError(t, put, "method_not_allowed", "method not allowed")
	// DELETE is the item delete route. A cookie without the CSRF header is
	// refused before the board is called.
	del := keyCall(t, srv, http.MethodDelete, itemReadPath(artifactID), "", "", "", "sess")
	if del.StatusCode != http.StatusForbidden {
		t.Fatalf("DELETE %d", del.StatusCode)
	}
	assertExactError(t, del, "forbidden", "missing X-Requested-With header")
	for _, path := range []string{itemReadPath(artifactID) + "/", artifactPath(artifactID) + "/", artifactPath(artifactID) + "/1/"} {
		resp := keyCall(t, srv, http.MethodGet, path, "", "", "", "sess")
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("%s %d", path, resp.StatusCode)
		}
		assertExactError(t, resp, "not_found", "not found")
	}
	if items.gets+items.artLists+items.artGets+items.deletes != 0 {
		t.Fatal("board called")
	}
}

func TestReadLogsOmitContent(t *testing.T) {
	const content = "SENTINEL-content-value"
	const noteText = "SENTINEL-note-value"
	note := noteText
	var logs bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&logs, nil))
	when := time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC)
	items := &fakeBoard{artReply: &board.Artifact{
		Version: 1, StationID: stationA, Type: "text", Status: "current",
		Content: content, Note: &note, CreatedBy: "Ada", CreatedAt: when,
		Inspections: []board.Inspection{},
	}}
	srv := artifactServer(t, adaUser(), items, log)
	ok := keyCall(t, srv, http.MethodGet, versionPath(artifactID, "1", "stationId="+stationA), "", "", "", "sess")
	raw := readBody(t, ok)
	if ok.StatusCode != http.StatusOK || !strings.Contains(raw, content) || strings.Contains(logs.String(), content) || strings.Contains(logs.String(), noteText) {
		t.Fatalf("status %d log %s", ok.StatusCode, logs.String())
	}
	logs.Reset()
	items.artGetErr = errors.New("connection refused")
	bad := keyCall(t, srv, http.MethodGet, versionPath(artifactID, "1", "stationId="+stationA), "", "", "", "sess")
	assertExactError(t, bad, "internal", "internal error")
	text := logs.String()
	if strings.Contains(text, content) || strings.Contains(text, noteText) || !strings.Contains(text, "connection refused") {
		t.Fatalf("log %s", text)
	}
}

func itemReadPath(id string) string { return "/api/items/" + id }

func versionPath(id, version, query string) string {
	path := artifactPath(id) + "/" + version
	if query != "" {
		path += "?" + query
	}
	return path
}

func readPaths(id string) []string {
	return []string{itemReadPath(id), artifactPath(id), versionPath(id, "1", "stationId="+stationA)}
}
