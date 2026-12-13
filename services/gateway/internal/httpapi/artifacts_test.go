package httpapi_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/gateway/internal/accounts" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/board"    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/httpapi"  // pragma: allowlist secret
)

const artifactID = "11111111-1111-4111-8111-111111111111"

func TestSubmitArtifactCookie(t *testing.T) {
	items := &fakeBoard{}
	srv := artifactServer(t, adaUser(), items, nil)
	resp := keyCall(t, srv, http.MethodPost, artifactPath(artifactID), `{"content":"# hello","type":"text","note":"ship it"}`, "", "assemble", "sess")
	raw := readBody(t, resp)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("%d %s", resp.StatusCode, raw)
	}
	if items.submits != 1 || items.submitItem != artifactID || items.submitIn.UserID != "user-ada" || items.submitIn.Content != "# hello" {
		t.Fatalf("call %+v item %s", items.submitIn, items.submitItem)
	}
	if items.submitIn.Type == nil || *items.submitIn.Type != "text" || items.submitIn.Note == nil || *items.submitIn.Note != "ship it" {
		t.Fatalf("optional %+v", items.submitIn)
	}
	if !strings.Contains(raw, `"createdBy":"Ada Lovelace"`) || !strings.Contains(raw, `"version":1`) || !strings.Contains(raw, `"status":"current"`) {
		t.Fatalf("body %s", raw)
	}
}

func TestSubmitArtifactOptionalFieldsAndNulls(t *testing.T) {
	when := time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC)
	summary := "ship it"
	items := &fakeBoard{submitReply: &board.Artifact{
		Version: 1, StationID: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", Type: "text", Status: "current",
		Content: "# hello", CreatedBy: "Ada Lovelace", CreatedAt: when,
		Inspections: []board.Inspection{{
			By: "Grace", UserID: "user-grace", Kind: "human", Verdict: "pass", Summary: &summary, At: when,
		}},
	}}
	srv := artifactServer(t, adaUser(), items, nil)
	resp := keyCall(t, srv, http.MethodPost, artifactPath(artifactID), `{"content":"# hello"}`, "", "assemble", "sess")
	raw := readBody(t, resp)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("%d %s", resp.StatusCode, raw)
	}
	if items.submitIn.Type != nil || items.submitIn.Note != nil || items.submitIn.Content != "# hello" {
		t.Fatalf("forwarded %+v", items.submitIn)
	}
	for _, want := range []string{`"note":null`, `"inspections":[`, `"findings":[]`, `"summary":"ship it"`, `"by":"Grace"`} {
		if !strings.Contains(raw, want) {
			t.Fatalf("missing %s in %s", want, raw)
		}
	}
	if strings.Contains(raw, `"findings":null`) || strings.Contains(raw, `"inspections":null`) {
		t.Fatalf("null slice %s", raw)
	}

	items.submitReply.Inspections = nil
	items.submitReply.Note = nil
	again := keyCall(t, srv, http.MethodPost, artifactPath(artifactID), `{"content":"# hello","note":null}`, "", "assemble", "sess")
	raw = readBody(t, again)
	if again.StatusCode != http.StatusCreated || !strings.Contains(raw, `"note":null`) || !strings.Contains(raw, `"inspections":[]`) {
		t.Fatalf("%d %s", again.StatusCode, raw)
	}
	if items.submitIn.Note != nil {
		t.Fatal("null note was forwarded")
	}
}

func TestSubmitArtifactAPIKey(t *testing.T) {
	items := &fakeBoard{}
	users := keyAccounts()
	srv := keyGateway(t, users, nil, items, nil)
	for _, header := range []string{"", "nope"} {
		resp := keyCall(t, srv, http.MethodPost, artifactPath(artifactID), `{"content":"# hello"}`, bearer(apiKeySecret), header, "")
		raw := readBody(t, resp)
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("header %q %d %s", header, resp.StatusCode, raw)
		}
	}
	if users.sessions != 0 || items.submits != 2 || items.submitIn.UserID != apiOwner {
		t.Fatalf("sessions %d submits %d user %s", users.sessions, items.submits, items.submitIn.UserID)
	}
}

func TestSubmitArtifactRejectsBadAPIKey(t *testing.T) {
	items := &fakeBoard{}
	users := keyAccounts()
	h := keyHandler(t, users, nil, items, nil)
	// A blank token is trimmed by the HTTP server, so the header is set on
	// the request the handler sees.
	for _, token := range []string{"", "   "} {
		req := httptest.NewRequest(http.MethodPost, artifactPath(artifactID), strings.NewReader(`{"content":"x"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		req.AddCookie(&http.Cookie{Name: "assemble_session", Value: "sess"})
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized || rec.Header().Get("WWW-Authenticate") != "Bearer" || rec.Header().Get("Set-Cookie") != "" || !strings.Contains(rec.Body.String(), `"invalid API key"`) {
			t.Fatalf("token len %d %d www %q cookie %q %s", len(token), rec.Code, rec.Header().Get("WWW-Authenticate"), rec.Header().Get("Set-Cookie"), rec.Body.String())
		}
	}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	for _, token := range []string{strings.Repeat("c", 513), "asm_" + strings.Repeat("b", 43)} {
		resp := keyCall(t, srv, http.MethodPost, artifactPath(artifactID), `{"content":"x"}`, bearer(token), "", "sess")
		if resp.StatusCode != http.StatusUnauthorized || resp.Header.Get("WWW-Authenticate") != "Bearer" || resp.Header.Get("Set-Cookie") != "" {
			b := readBody(t, resp)
			t.Fatalf("token len %d %d www %q cookie %q %s", len(token), resp.StatusCode, resp.Header.Get("WWW-Authenticate"), resp.Header.Get("Set-Cookie"), b)
		}
		assertExactError(t, resp, "unauthenticated", "invalid API key")
	}
	if items.submits != 0 || users.sessions != 0 || users.keyHits != 1 {
		t.Fatalf("submits %d sessions %d hits %d", items.submits, users.sessions, users.keyHits)
	}
}

func TestSubmitArtifactCSRFOrder(t *testing.T) {
	items := &fakeBoard{}
	users := adaUser()
	srv := artifactServer(t, users, items, nil)
	cases := []struct {
		cookie, header string
		status         int
		code, message  string
	}{
		{"sess", "", http.StatusForbidden, "forbidden", "missing X-Requested-With header"},
		{"sess", "nope", http.StatusForbidden, "forbidden", "missing X-Requested-With header"},
		{"", "", http.StatusForbidden, "forbidden", "missing X-Requested-With header"},
		{"", "assemble", http.StatusUnauthorized, "unauthenticated", "authentication required"},
	}
	for _, tc := range cases {
		resp := keyCall(t, srv, http.MethodPost, artifactPath(artifactID), `{"content":"x"}`, "", tc.header, tc.cookie)
		if resp.StatusCode != tc.status {
			t.Fatalf("cookie %q header %q status %d", tc.cookie, tc.header, resp.StatusCode)
		}
		assertExactError(t, resp, tc.code, tc.message)
	}
	if items.submits != 0 || users.sessions != 0 {
		t.Fatalf("submits %d sessions %d", items.submits, users.sessions)
	}

	users.bySession = map[string]accounts.User{}
	stale := keyCall(t, srv, http.MethodPost, artifactPath(artifactID), `{"content":"x"}`, "", "assemble", "stale")
	if stale.StatusCode != http.StatusUnauthorized || !strings.Contains(stale.Header.Get("Set-Cookie"), "assemble_session=;") {
		b := readBody(t, stale)
		t.Fatalf("%d cookie %q %s", stale.StatusCode, stale.Header.Get("Set-Cookie"), b)
	}
	assertExactError(t, stale, "unauthenticated", "authentication required")
	if items.submits != 0 {
		t.Fatalf("submits %d", items.submits)
	}
}

func TestSubmitArtifactDuplicateCSRFHeader(t *testing.T) {
	items := &fakeBoard{}
	srv := artifactServer(t, adaUser(), items, nil)
	req, err := http.NewRequest(http.MethodPost, srv.URL+artifactPath(artifactID), strings.NewReader(`{"content":"x"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Add("X-Requested-With", "assemble")
	req.Header.Add("X-Requested-With", "assemble")
	req.AddCookie(&http.Cookie{Name: "assemble_session", Value: "sess"})
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status %d", resp.StatusCode)
	}
	assertExactError(t, resp, "forbidden", "missing X-Requested-With header")
	if items.submits != 0 {
		t.Fatalf("submits %d", items.submits)
	}
}

func TestSubmitArtifactRejectsBadJSON(t *testing.T) {
	items := &fakeBoard{}
	srv := artifactServer(t, adaUser(), items, nil)
	bodies := []string{
		"not-json",
		"[]",
		`"text"`,
		"",
		`{"content":1}`,
		`{"content":"x","note":1}`,
		"true",
		`{"content":"` + strings.Repeat("a", 1<<20) + `"}`,
		`{"content":"x","link":"https://example.com/a"}`,
		`{"content":"x","userId":"user-ada"}`,
		`{"content":"x","extra":true}`,
	}
	for _, body := range bodies {
		resp := keyCall(t, srv, http.MethodPost, artifactPath(artifactID), body, "", "assemble", "sess")
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("body %s status %d", body, resp.StatusCode)
		}
		assertExactError(t, resp, "invalid_request", "invalid JSON body")
	}
	if items.submits != 0 {
		t.Fatalf("submits %d", items.submits)
	}
}

func TestSubmitArtifactBoardErrors(t *testing.T) {
	items := &fakeBoard{}
	srv := artifactServer(t, adaUser(), items, nil)
	bad := []string{
		"content is required",
		"content must be at most 100000 characters",
		"type must be text",
		"unknown user",
	}
	for _, message := range bad {
		items.submitErr = &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: message}
		resp := keyCall(t, srv, http.MethodPost, artifactPath(artifactID), `{"content":"   "}`, "", "assemble", "sess")
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("%s status %d", message, resp.StatusCode)
		}
		assertExactError(t, resp, "invalid_request", message)
	}
	if items.submitIn.Content != "   " {
		t.Fatalf("content %q", items.submitIn.Content)
	}
	items.submitErr = &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request"}
	resp := keyCall(t, srv, http.MethodPost, artifactPath("not-a-uuid"), `{}`, "", "assemble", "sess")
	if resp.StatusCode != http.StatusBadRequest || items.submitItem != "not-a-uuid" || items.submitIn.Content != "" {
		t.Fatalf("empty %d item %s content %q", resp.StatusCode, items.submitItem, items.submitIn.Content)
	}
	assertExactError(t, resp, "invalid_request", "invalid request")

	items.submitErr = &board.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "no such item"}
	missing := keyCall(t, srv, http.MethodPost, artifactPath("not-a-uuid"), `{"content":"x"}`, "", "assemble", "sess")
	if missing.StatusCode != http.StatusNotFound || items.submitItem != "not-a-uuid" {
		t.Fatalf("missing %d item %s", missing.StatusCode, items.submitItem)
	}
	assertExactError(t, missing, "not_found", "item not found")
	spaced := keyCall(t, srv, http.MethodPost, artifactPath("a%20b"), `{"content":"x"}`, "", "assemble", "sess")
	if spaced.StatusCode != http.StatusNotFound || items.submitItem != "a b" {
		t.Fatalf("spaced %d item %q", spaced.StatusCode, items.submitItem)
	}
	assertExactError(t, spaced, "not_found", "item not found")

	items.submitErr = &board.APIError{Status: http.StatusConflict, Code: "not_accepting_artifact", Message: "item is not accepting an artifact"}
	conflict := keyCall(t, srv, http.MethodPost, artifactPath(artifactID), `{"content":"x"}`, "", "assemble", "sess")
	if conflict.StatusCode != http.StatusConflict {
		t.Fatalf("conflict %d", conflict.StatusCode)
	}
	assertExactError(t, conflict, "not_accepting_artifact", "item is not accepting an artifact")
	items.submitErr = &board.APIError{Status: http.StatusConflict, Code: "not_accepting_artifact"}
	fallback := keyCall(t, srv, http.MethodPost, artifactPath(artifactID), `{"content":"x"}`, "", "assemble", "sess")
	if fallback.StatusCode != http.StatusConflict {
		t.Fatalf("fallback %d", fallback.StatusCode)
	}
	assertExactError(t, fallback, "not_accepting_artifact", "item is not accepting an artifact")

	internal := []error{
		&board.APIError{Status: http.StatusConflict, Code: "other", Message: "nope"},
		&board.APIError{Status: http.StatusInternalServerError, Code: "internal", Message: "board request failed"},
		&board.APIError{Status: http.StatusBadGateway, Code: "internal", Message: "bad gateway"},
		context.DeadlineExceeded,
		errors.New("connection refused"),
		errors.New("decode board response: invalid character"),
	}
	for _, err := range internal {
		items.submitErr = err
		resp := keyCall(t, srv, http.MethodPost, artifactPath(artifactID), `{"content":"x"}`, "", "assemble", "sess")
		if resp.StatusCode != http.StatusInternalServerError {
			t.Fatalf("%v status %d", err, resp.StatusCode)
		}
		assertExactError(t, resp, "internal", "internal error")
	}
}

func TestSubmitArtifactMethodAndTrailingSlash(t *testing.T) {
	items := &fakeBoard{}
	srv := artifactServer(t, adaUser(), items, nil)
	got := keyCall(t, srv, http.MethodGet, artifactPath(artifactID), "", "", "", "sess")
	if got.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("get %d", got.StatusCode)
	}
	assertExactError(t, got, "method_not_allowed", "method not allowed")
	slash := keyCall(t, srv, http.MethodPost, artifactPath(artifactID)+"/", `{"content":"x"}`, "", "assemble", "sess")
	if slash.StatusCode != http.StatusNotFound {
		t.Fatalf("slash %d", slash.StatusCode)
	}
	assertExactError(t, slash, "not_found", "not found")
	if items.submits != 0 {
		t.Fatalf("submits %d", items.submits)
	}
}

func TestSubmitArtifactLogsOmitContent(t *testing.T) {
	const sentinel = "SENTINEL-content-value"
	const noteSentinel = "SENTINEL-note-value"
	var logs bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&logs, nil))
	items := &fakeBoard{}
	users := keyAccounts()
	srv := keyGateway(t, users, nil, items, log)
	body := `{"content":"` + sentinel + `","note":"` + noteSentinel + `"}`
	ok := keyCall(t, srv, http.MethodPost, artifactPath(artifactID), body, bearer(apiKeySecret), "nope", "")
	ok.Body.Close()
	if ok.StatusCode != http.StatusCreated || strings.Contains(logs.String(), sentinel) || strings.Contains(logs.String(), noteSentinel) || strings.Contains(logs.String(), apiKeySecret) || !strings.Contains(logs.String(), apiKeyID) {
		t.Fatalf("status %d log %s", ok.StatusCode, logs.String())
	}
	logs.Reset()
	items.submitErr = errors.New("connection refused")
	bad := keyCall(t, srv, http.MethodPost, artifactPath(artifactID), body, bearer(apiKeySecret), "", "")
	if bad.StatusCode != http.StatusInternalServerError {
		bad.Body.Close()
		t.Fatalf("status %d", bad.StatusCode)
	}
	assertExactError(t, bad, "internal", "internal error")
	text := logs.String()
	if strings.Contains(text, sentinel) || strings.Contains(text, noteSentinel) || strings.Contains(text, apiKeySecret) || !strings.Contains(text, "connection refused") || !strings.Contains(text, apiKeyID) {
		t.Fatalf("log %s", text)
	}
}

func artifactServer(t *testing.T, users *fakeAccounts, items *fakeBoard, log *slog.Logger) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(httpapi.Router(newItemsHandler(t, users, items, log)))
	t.Cleanup(srv.Close)
	return srv
}

func artifactPath(id string) string {
	return "/api/items/" + id + "/artifacts"
}

func readBody(t *testing.T, resp *http.Response) string {
	t.Helper()
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body = io.NopCloser(bytes.NewReader(raw))
	return string(raw)
}
