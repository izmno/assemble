package httpapi_test

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/gateway/internal/board"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/httpapi" // pragma: allowlist secret
)

func rejectPath(id string) string { return "/api/items/" + id + "/reject" }

func reopenPath(id string) string { return "/api/items/" + id + "/reopen" }

func itemPath(id string) string { return "/api/items/" + id }

func dispositionErr(t *testing.T, srv *httptest.Server, method, path, body string, status int, code, message string) {
	t.Helper()
	resp := keyCall(t, srv, method, path, body, "", "assemble", "sess")
	if resp.StatusCode != status {
		t.Fatalf("%s %s %d", method, path, resp.StatusCode)
	}
	assertExactError(t, resp, code, message)
}

func TestRejectReopenDelete(t *testing.T) {
	items := &fakeBoard{}
	srv := artifactServer(t, adaUser(), items, nil)
	resp := keyCall(t, srv, http.MethodPost, rejectPath(artifactID), `{"reason":"Out of scope"}`, "", "assemble", "sess")
	raw := readBody(t, resp)
	if resp.StatusCode != http.StatusOK || items.rejects != 1 || items.rejectID != artifactID || items.rejectIn.UserID != "user-ada" || items.rejectIn.Reason != "Out of scope" {
		t.Fatalf("%d %+v %s", resp.StatusCode, items.rejectIn, raw)
	}
	for _, want := range []string{`"status":"rejected"`, `"rejectedAt":"2026-12-15T12:00:00Z"`} {
		if !strings.Contains(raw, want) || strings.Contains(raw, "Out of scope") {
			t.Fatalf("missing %s in %s", want, raw)
		}
	}

	again := keyCall(t, srv, http.MethodPost, reopenPath(artifactID), "", "", "assemble", "sess")
	raw = readBody(t, again)
	if again.StatusCode != http.StatusOK || items.reopens != 1 || items.reopenID != artifactID || items.reopenUser != "user-ada" || !strings.Contains(raw, `"status":"changes_requested"`) || !strings.Contains(raw, `"rejectedAt":null`) {
		t.Fatalf("%d user %s %s", again.StatusCode, items.reopenUser, raw)
	}

	gone := keyCall(t, srv, http.MethodDelete, itemPath(artifactID), "", "", "assemble", "sess")
	body := readBody(t, gone)
	if gone.StatusCode != http.StatusNoContent || body != "" || items.deletes != 1 || items.deleteID != artifactID || items.deleteUser != "user-ada" {
		t.Fatalf("%d %q user %s deletes %d", gone.StatusCode, body, items.deleteUser, items.deletes)
	}
}

func TestRejectReopenDeleteAuth(t *testing.T) {
	items := &fakeBoard{}
	users := keyAccounts()
	srv := keyGateway(t, users, nil, items, nil)
	calls := []struct {
		method, path, body string
		status             int
	}{
		{http.MethodPost, rejectPath(artifactID), `{"reason":"Out of scope"}`, http.StatusOK},
		{http.MethodPost, reopenPath(artifactID), "", http.StatusOK},
		{http.MethodDelete, itemPath(artifactID), "", http.StatusNoContent},
	}
	for _, header := range []string{"", "assemble", "nope"} {
		for _, call := range calls {
			resp := keyCall(t, srv, call.method, call.path, call.body, bearer(apiKeySecret), header, "")
			resp.Body.Close()
			if resp.StatusCode != call.status {
				t.Fatalf("%s header %q %d", call.path, header, resp.StatusCode)
			}
		}
	}
	if items.rejectIn.UserID != apiOwner || items.reopenUser != apiOwner || items.deleteUser != apiOwner || users.sessions != 0 || items.rejects != 3 || items.reopens != 3 || items.deletes != 3 {
		t.Fatalf("reject %s reopen %s delete %s sessions %d", items.rejectIn.UserID, items.reopenUser, items.deleteUser, users.sessions)
	}

	fresh := &fakeBoard{}
	cookieSrv := artifactServer(t, adaUser(), fresh, nil)
	for _, call := range calls {
		none := keyCall(t, cookieSrv, call.method, call.path, call.body, "", "assemble", "")
		if none.StatusCode != http.StatusUnauthorized {
			t.Fatalf("none %s %d", call.path, none.StatusCode)
		}
		assertExactError(t, none, "unauthenticated", "authentication required")
		noHeader := keyCall(t, cookieSrv, call.method, call.path, call.body, "", "", "sess")
		if noHeader.StatusCode != http.StatusForbidden {
			t.Fatalf("csrf %s %d", call.path, noHeader.StatusCode)
		}
		assertExactError(t, noHeader, "forbidden", "missing X-Requested-With header")
	}
	if fresh.rejects != 0 || fresh.reopens != 0 || fresh.deletes != 0 {
		t.Fatalf("board reject %d reopen %d delete %d", fresh.rejects, fresh.reopens, fresh.deletes)
	}
}

func TestRejectReopenDeleteBoardErrors(t *testing.T) {
	items := &fakeBoard{}
	srv := artifactServer(t, adaUser(), items, nil)

	items.deleteErr = &board.APIError{Status: http.StatusConflict, Code: "has_history", Message: "item has history; reject it instead"}
	dispositionErr(t, srv, http.MethodDelete, itemPath(artifactID), "", http.StatusConflict, "has_history", "item has history; reject it instead")
	if items.deletes != 1 || items.deleteUser != "user-ada" {
		t.Fatalf("delete user %s n %d", items.deleteUser, items.deletes)
	}

	items.rejectErr = &board.APIError{Status: http.StatusConflict, Code: "already_rejected", Message: "item is already rejected"}
	dispositionErr(t, srv, http.MethodPost, rejectPath(artifactID), `{"reason":"Again"}`, http.StatusConflict, "already_rejected", "item is already rejected")
	items.reopenErr = &board.APIError{Status: http.StatusConflict, Code: "not_rejected", Message: "item is not rejected"}
	dispositionErr(t, srv, http.MethodPost, reopenPath(artifactID), "", http.StatusConflict, "not_rejected", "item is not rejected")

	items.rejectErr = &board.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "item not found"}
	dispositionErr(t, srv, http.MethodPost, rejectPath(artifactID), `{"reason":"Out of scope"}`, http.StatusNotFound, "not_found", "item not found")
	items.reopenErr = &board.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "no such item"}
	dispositionErr(t, srv, http.MethodPost, reopenPath(artifactID), "", http.StatusNotFound, "not_found", "no such item")
	items.deleteErr = &board.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "item not found"}
	dispositionErr(t, srv, http.MethodDelete, itemPath(artifactID), "", http.StatusNotFound, "not_found", "item not found")

	items.rejectErr = &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "reason is required"}
	before := items.rejects
	dispositionErr(t, srv, http.MethodPost, rejectPath(artifactID), `{"reason":"   "}`, http.StatusBadRequest, "invalid_request", "reason is required")
	if items.rejects != before+1 || items.rejectIn.UserID != "user-ada" || items.rejectIn.Reason != "   " {
		t.Fatalf("blank %+v rejects %d", items.rejectIn, items.rejects)
	}
	for _, body := range []string{`{"reason":""}`, `{}`} {
		dispositionErr(t, srv, http.MethodPost, rejectPath(artifactID), body, http.StatusBadRequest, "invalid_request", "reason is required")
	}
	if items.rejects != before+3 || items.rejectIn.Reason != "" {
		t.Fatalf("empty %+v rejects %d", items.rejectIn, items.rejects)
	}
	long := strings.Repeat("あ", 2001)
	items.rejectErr = &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "reason must be at most 2000 characters"}
	dispositionErr(t, srv, http.MethodPost, rejectPath(artifactID), `{"reason":"`+long+`"}`, http.StatusBadRequest, "invalid_request", "reason must be at most 2000 characters")
	if items.rejectIn.Reason != long || items.rejectIn.UserID != "user-ada" {
		t.Fatalf("long user %s len %d", items.rejectIn.UserID, len(items.rejectIn.Reason))
	}

	rejects := items.rejects
	for _, body := range []string{"", "not-json", `{"reason":"Out of scope","userId":"user-other"}`, `{"reason":1}`} {
		dispositionErr(t, srv, http.MethodPost, rejectPath(artifactID), body, http.StatusBadRequest, "invalid_request", "invalid JSON body")
	}
	if items.rejects != rejects {
		t.Fatalf("rejects %d want %d", items.rejects, rejects)
	}

	items.rejectErr = &board.APIError{Status: http.StatusConflict, Code: "other", Message: "nope"}
	dispositionErr(t, srv, http.MethodPost, rejectPath(artifactID), `{"reason":"Out of scope"}`, http.StatusInternalServerError, "internal", "internal error")
	items.reopenErr = errors.New("connection refused")
	dispositionErr(t, srv, http.MethodPost, reopenPath(artifactID), "", http.StatusInternalServerError, "internal", "internal error")
	items.deleteErr = &board.APIError{Status: http.StatusBadGateway, Code: "internal", Message: "board request failed"}
	dispositionErr(t, srv, http.MethodDelete, itemPath(artifactID), "", http.StatusInternalServerError, "internal", "internal error")
}

func TestRejectReopenDeleteLog(t *testing.T) {
	const sentinel = "SENTINEL-reject-reason"
	var logs bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&logs, nil))
	items := &fakeBoard{rejectErr: errors.New("connection refused")}
	srv := keyGateway(t, keyAccounts(), nil, items, log)
	resp := keyCall(t, srv, http.MethodPost, rejectPath(artifactID), `{"reason":"`+sentinel+`"}`, bearer(apiKeySecret), "", "")
	resp.Body.Close()
	text := logs.String()
	if resp.StatusCode != http.StatusInternalServerError || !strings.Contains(text, "reject item") || !strings.Contains(text, "connection refused") || strings.Contains(text, sentinel) || strings.Contains(text, apiKeySecret) {
		t.Fatalf("status %d log %s", resp.StatusCode, text)
	}
	if items.rejectIn.UserID != apiOwner || items.rejectIn.Reason != sentinel {
		t.Fatalf("forwarded %+v", items.rejectIn)
	}
}

func TestRejectedStatusOnGet(t *testing.T) {
	if !httpapi.ItemStatus("rejected").Valid() || httpapi.ItemStatus("nope").Valid() {
		t.Fatal("rejected status")
	}
	when := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	rejectedAt := when
	const neverID = "55555555-5555-4555-8555-555555555555"
	items := &fakeBoard{getByID: map[string]board.Item{
		artifactID: {
			ID: artifactID, Title: "Rate limit", CreatedBy: "Ada Lovelace", CreatedAt: when,
			Status: "rejected", StatusChangedAt: when, RejectedAt: &rejectedAt,
		},
		neverID: {
			ID: neverID, Title: "Keep", CreatedBy: "Ada Lovelace", CreatedAt: when,
			Status: "in_progress", StatusChangedAt: when,
		},
	}}
	srv := artifactServer(t, adaUser(), items, nil)
	rejected := keyCall(t, srv, http.MethodGet, itemPath(artifactID), "", "", "", "sess")
	raw := readBody(t, rejected)
	if rejected.StatusCode != http.StatusOK || !strings.Contains(raw, `"status":"rejected"`) || !strings.Contains(raw, `"rejectedAt":"2026-12-15T12:00:00Z"`) {
		t.Fatalf("%d %s", rejected.StatusCode, raw)
	}
	never := keyCall(t, srv, http.MethodGet, itemPath(neverID), "", "", "", "sess")
	raw = readBody(t, never)
	if never.StatusCode != http.StatusOK || !strings.Contains(raw, `"status":"in_progress"`) || !strings.Contains(raw, `"rejectedAt":null`) {
		t.Fatalf("%d %s", never.StatusCode, raw)
	}
}
