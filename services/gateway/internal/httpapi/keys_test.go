package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/gateway/internal/accounts" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/auth"     // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/httpapi"  // pragma: allowlist secret
)

func TestListAPIKeys(t *testing.T) {
	users := keyAccounts()
	srv := keyGateway(t, users, nil, nil, nil)
	empty := keyCall(t, srv, http.MethodGet, "/api/me/api-keys", "", "", "", "sess")
	raw, _ := io.ReadAll(empty.Body)
	empty.Body.Close()
	if empty.StatusCode != http.StatusOK || strings.TrimSpace(string(raw)) != `{"apiKeys":[]}` {
		t.Fatalf("empty %d %s", empty.StatusCode, raw)
	}

	used := time.Date(2026, 12, 9, 15, 4, 0, 0, time.UTC)
	newer := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	older := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	users.ownedKeys = map[string][]accounts.CreatedAPIKey{
		apiOwner: {
			{APIKey: accounts.APIKey{ID: "7c2f3b55-2d1b-4f4c-8a88-1d2e3f4a5b6c", Name: "newer", Prefix: "asm_bbbb", CreatedAt: newer, ExpiresAt: newer.Add(time.Hour), LastUsedAt: &used}},
			{APIKey: accounts.APIKey{ID: "6b1e2a44-1c0a-4e3b-9f77-0c1d2e3f4a5b", Name: "older", Prefix: "asm_aaaa", CreatedAt: older, ExpiresAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}},
		},
	}
	resp := keyCall(t, srv, http.MethodGet, "/api/me/api-keys", "", "", "", "sess")
	if resp.Header.Get("Cache-Control") != "" {
		resp.Body.Close()
		t.Fatalf("cache %q", resp.Header.Get("Cache-Control"))
	}
	rows := decodeKeyList(t, resp)
	if len(rows) != 2 || rows[0]["name"] != "newer" || rows[1]["name"] != "older" {
		t.Fatalf("%#v", rows)
	}
	if _, ok := rows[0]["lastUsedAt"]; !ok || rows[0]["lastUsedAt"] == nil || rows[1]["lastUsedAt"] != nil {
		t.Fatalf("lastUsed %#v %#v", rows[0]["lastUsedAt"], rows[1]["lastUsedAt"])
	}
	if _, ok := rows[1]["lastUsedAt"]; !ok || rows[1]["expiresAt"] == "" || rows[0]["secret"] != nil || rows[1]["secret"] != nil {
		t.Fatalf("%#v", rows)
	}
	if users.keyUserID != apiOwner || users.keyLists != 2 {
		t.Fatalf("user %s lists %d", users.keyUserID, users.keyLists)
	}
}

func TestCreateAndDeleteAPIKey(t *testing.T) {
	users := keyAccounts()
	srv := keyGateway(t, users, nil, nil, nil)
	resp := keyCall(t, srv, http.MethodPost, "/api/me/api-keys", `{"name":"ci-bot"}`, "", "assemble", "sess")
	if resp.StatusCode != http.StatusCreated || resp.Header.Get("Cache-Control") != "no-store" {
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		t.Fatalf("create %d cache %q %s", resp.StatusCode, resp.Header.Get("Cache-Control"), b)
	}
	var created map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	secret, _ := created["secret"].(string)
	if created["name"] != "ci-bot" || created["lastUsedAt"] != nil || !strings.HasPrefix(secret, "asm_") || len(secret) != 47 || created["prefix"] != secret[:8] {
		t.Fatalf("%#v", created)
	}
	if _, ok := created["lastUsedAt"]; !ok || created["id"] == "" || created["expiresAt"] == "" || created["createdAt"] == "" {
		t.Fatalf("%#v", created)
	}
	if users.keyCreates != 1 || users.keyUserID != apiOwner || users.keyName != "ci-bot" {
		t.Fatalf("creates %d user %s name %s", users.keyCreates, users.keyUserID, users.keyName)
	}

	again := keyCall(t, srv, http.MethodPost, "/api/me/api-keys", `{"name":"nightly"}`, "", "assemble", "sess")
	again.Body.Close()
	if again.StatusCode != http.StatusCreated {
		t.Fatalf("second %d", again.StatusCode)
	}
	rows := decodeKeyList(t, keyCall(t, srv, http.MethodGet, "/api/me/api-keys", "", "", "", "sess"))
	if len(rows) != 2 || rows[0]["name"] != "nightly" || rows[1]["name"] != "ci-bot" || rows[0]["secret"] != nil {
		t.Fatalf("%#v", rows)
	}

	id, _ := created["id"].(string)
	deleted := keyCall(t, srv, http.MethodDelete, "/api/me/api-keys/"+id, "", "", "assemble", "sess")
	body, _ := io.ReadAll(deleted.Body)
	deleted.Body.Close()
	if deleted.StatusCode != http.StatusNoContent || len(bytes.TrimSpace(body)) != 0 || deleted.Header.Get("Cache-Control") != "" {
		t.Fatalf("delete %d cache %q %s", deleted.StatusCode, deleted.Header.Get("Cache-Control"), body)
	}
	if users.keyTarget != id || users.keyUserID != apiOwner {
		t.Fatalf("target %s user %s", users.keyTarget, users.keyUserID)
	}
	assertExactError(t, keyCall(t, srv, http.MethodDelete, "/api/me/api-keys/"+id, "", "", "assemble", "sess"), "not_found", "not found")

	const other = "8d3a4c66-3e2c-405d-9b99-2e3f4a5b6c7d"
	const foreign = "9e4b5d77-4f3d-416e-8caa-3f4a5b6c7d8e"
	users.ownedKeys[other] = []accounts.CreatedAPIKey{{APIKey: accounts.APIKey{ID: foreign, Name: "foreign"}}}
	assertExactError(t, keyCall(t, srv, http.MethodDelete, "/api/me/api-keys/"+foreign, "", "", "assemble", "sess"), "not_found", "not found")
	if len(users.ownedKeys[other]) != 1 || users.keyUserID != apiOwner {
		t.Fatal("deleted another user's key")
	}
}

func TestDeleteEscapesKeyID(t *testing.T) {
	var got string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.URL.RequestURI()
		if r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/sessions/") {
			_, _ = io.WriteString(w, `{"user":{"id":"ada/example","email":"ada@example.com","displayName":"Ada","avatarUrl":null,"createdAt":"2026-12-08T12:00:00Z"}}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"error":{"code":"not_found","message":"not found"}}`)
	}))
	t.Cleanup(upstream.Close)
	h := httpapi.New(&fakeOIDC{}, accounts.NewWithClient(upstream.URL, upstream.Client()), &fakeStations{}, &fakeBoard{}, auth.Cookies{
		SessionName: "assemble_session",
		TxnName:     "assemble_oidc",
		Secret:      []byte("0123456789abcdef0123456789abcdef"),
		Secure:      false,
	}, nil, nil)
	srv := httptest.NewServer(httpapi.Router(h))
	t.Cleanup(srv.Close)
	resp := keyCall(t, srv, http.MethodDelete, "/api/me/api-keys/"+url.PathEscape("key 1%"), "", "", "assemble", "sess")
	assertExactError(t, resp, "not_found", "not found")
	if got != "/v1/users/ada%2Fexample/api-keys/key%201%25" {
		t.Fatal(got)
	}
}

func TestAPIKeyRoutesRejectBearer(t *testing.T) {
	users := keyAccounts()
	users.bySession = map[string]accounts.User{"sess": keyOwner()}
	srv := keyGateway(t, users, nil, nil, nil)
	for _, op := range apiKeyRoutes() {
		for _, token := range []string{apiKeySecret, "asm_" + strings.Repeat("b", 43), strings.Repeat("c", 600)} {
			for _, cookie := range []string{"", "sess"} {
				resp := keyCall(t, srv, op.method, op.path, op.body, bearer(token), "assemble", cookie)
				raw, _ := io.ReadAll(resp.Body)
				resp.Body.Close()
				if resp.StatusCode != http.StatusForbidden || resp.Header.Get("WWW-Authenticate") != "" || resp.Header.Get("Set-Cookie") != "" {
					t.Fatalf("%s token %d %d %s", op.method, len(token), resp.StatusCode, raw)
				}
				if !strings.Contains(string(raw), `"session_required"`) || !strings.Contains(string(raw), "this action requires a browser session") || strings.Contains(string(raw), token) {
					t.Fatalf("%s %s", op.method, raw)
				}
			}
		}
	}
	// A blank token is "Bearer " or "Bearer" plus spaces. The wire trims
	// trailing spaces, so the header is set on the request the handler sees.
	h := keyHandler(t, users, nil, nil, nil)
	for _, op := range apiKeyRoutes() {
		for _, token := range []string{"", "   "} {
			req := httptest.NewRequest(op.method, op.path, strings.NewReader(op.body))
			req.Header.Set("Authorization", "Bearer "+token)
			req.Header.Set("X-Requested-With", "assemble")
			req.AddCookie(&http.Cookie{Name: "assemble_session", Value: "sess"})
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusForbidden || rec.Header().Get("WWW-Authenticate") != "" || strings.Contains(rec.Body.String(), token) && token != "" {
				t.Fatalf("blank %s %d %s", op.method, rec.Code, rec.Body.String())
			}
			if !strings.Contains(rec.Body.String(), `"session_required"`) {
				t.Fatalf("blank %s %s", op.method, rec.Body.String())
			}
		}
	}
	if users.keyHits != 0 || users.sessions != 0 || users.keyLists != 0 || users.keyCreates != 0 || users.keyDeletes != 0 {
		t.Fatalf("hits %d sessions %d lists %d creates %d deletes %d", users.keyHits, users.sessions, users.keyLists, users.keyCreates, users.keyDeletes)
	}
}

func TestBasicAuthorizationUsesCookie(t *testing.T) {
	users := keyAccounts()
	srv := keyGateway(t, users, nil, nil, nil)
	authz := "Basic " + apiKeySecret
	listed := keyCall(t, srv, http.MethodGet, "/api/me/api-keys", "", authz, "", "sess")
	if listed.StatusCode != http.StatusOK || listed.Header.Get("WWW-Authenticate") != "" {
		listed.Body.Close()
		t.Fatalf("list %d", listed.StatusCode)
	}
	listed.Body.Close()
	created := keyCall(t, srv, http.MethodPost, "/api/me/api-keys", `{"name":"ci-bot"}`, authz, "assemble", "sess")
	created.Body.Close()
	if created.StatusCode != http.StatusCreated || users.keyCreates != 1 || users.keyHits != 0 {
		t.Fatalf("create %d hits %d creates %d", created.StatusCode, users.keyHits, users.keyCreates)
	}
	deleted := keyCall(t, srv, http.MethodDelete, "/api/me/api-keys/6b1e2a44-1c0a-4e3b-9f77-0c1d2e3f4a5b", "", authz, "assemble", "sess")
	deleted.Body.Close()
	if deleted.StatusCode != http.StatusNoContent || users.keyHits != 0 || users.keyDeletes != 1 {
		t.Fatalf("delete %d hits %d", deleted.StatusCode, users.keyHits)
	}
}

func TestAPIKeyWriteChecksHeaderBeforeSession(t *testing.T) {
	users := keyAccounts()
	srv := keyGateway(t, users, nil, nil, nil)
	writes := apiKeyRoutes()[1:]
	for _, op := range writes {
		for _, header := range []string{"", "nope"} {
			assertExactError(t, keyCall(t, srv, op.method, op.path, op.body, "", header, "sess"), "forbidden", "missing X-Requested-With header")
		}
		assertExactError(t, keyCall(t, srv, op.method, op.path, op.body, "", "", ""), "forbidden", "missing X-Requested-With header")
		assertExactError(t, keyCall(t, srv, op.method, op.path, op.body, "", "assemble", ""), "unauthenticated", "authentication required")
	}
	assertExactError(t, keyCall(t, srv, http.MethodGet, "/api/me/api-keys", "", "", "", ""), "unauthenticated", "authentication required")
	if users.sessions != 0 || users.keyHits != 0 || users.keyLists != 0 || users.keyCreates != 0 || users.keyDeletes != 0 {
		t.Fatalf("sessions %d hits %d lists %d creates %d deletes %d", users.sessions, users.keyHits, users.keyLists, users.keyCreates, users.keyDeletes)
	}
}

func TestStaleCookieOnAPIKeyRoutes(t *testing.T) {
	users := keyAccounts()
	users.bySession = map[string]accounts.User{}
	srv := keyGateway(t, users, nil, nil, nil)
	for _, op := range apiKeyRoutes() {
		resp := keyCall(t, srv, op.method, op.path, op.body, "", "assemble", "stale")
		if resp.StatusCode != http.StatusUnauthorized || !strings.Contains(resp.Header.Get("Set-Cookie"), "assemble_session=;") {
			b, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			t.Fatalf("%s %d cookie %q %s", op.method, resp.StatusCode, resp.Header.Get("Set-Cookie"), b)
		}
		assertExactError(t, resp, "unauthenticated", "authentication required")
	}
	if users.keyLists != 0 || users.keyCreates != 0 || users.keyDeletes != 0 || users.sessions != 3 {
		t.Fatalf("lists %d creates %d deletes %d sessions %d", users.keyLists, users.keyCreates, users.keyDeletes, users.sessions)
	}
}

func TestDuplicateCSRFOnAPIKeyRoutes(t *testing.T) {
	users := keyAccounts()
	srv := keyGateway(t, users, nil, nil, nil)
	for _, op := range apiKeyRoutes()[1:] {
		req, err := http.NewRequest(op.method, srv.URL+op.path, strings.NewReader(op.body))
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
		assertExactError(t, resp, "forbidden", "missing X-Requested-With header")
	}
	if users.sessions != 0 || users.keyCreates != 0 || users.keyDeletes != 0 {
		t.Fatalf("sessions %d creates %d deletes %d", users.sessions, users.keyCreates, users.keyDeletes)
	}
}

func TestCreateAPIKeyRejectsBadJSON(t *testing.T) {
	users := keyAccounts()
	srv := keyGateway(t, users, nil, nil, nil)
	bodies := []string{
		"not-json",
		"[]",
		`"ci-bot"`,
		"",
		`{"name":"ci-bot","extra":true}`,
		`{"name":5}`,
		`{"name":"` + strings.Repeat("n", 1<<20) + `"}`,
	}
	for _, body := range bodies {
		assertExactError(t, keyCall(t, srv, http.MethodPost, "/api/me/api-keys", body, "", "assemble", "sess"), "invalid_request", "invalid JSON body")
	}
	if users.keyCreates != 0 || users.sessions == 0 {
		t.Fatalf("creates %d sessions %d", users.keyCreates, users.sessions)
	}
}

func TestAPIKeyAccountErrors(t *testing.T) {
	users := keyAccounts()
	users.keyCreateErr = &accounts.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "invalid request"}
	srv := keyGateway(t, users, nil, nil, nil)
	for _, name := range []string{"   ", strings.Repeat("n", 65)} {
		assertExactError(t, keyCall(t, srv, http.MethodPost, "/api/me/api-keys", `{"name":"`+name+`"}`, "", "assemble", "sess"), "invalid_request", "invalid request")
		if users.keyName != name {
			t.Fatalf("forwarded %q", users.keyName)
		}
	}
	users.keyCreateErr = &accounts.APIError{Status: http.StatusConflict, Code: "limit_reached", Message: "active api key limit reached"}
	assertExactError(t, keyCall(t, srv, http.MethodPost, "/api/me/api-keys", `{"name":"ci-bot"}`, "", "assemble", "sess"), "limit_reached", "active api key limit reached")
	users.keyCreateErr = &accounts.APIError{Status: http.StatusConflict, Code: "limit_reached"}
	assertExactError(t, keyCall(t, srv, http.MethodPost, "/api/me/api-keys", `{"name":"ci-bot"}`, "", "assemble", "sess"), "limit_reached", "active API key limit reached")
	users.keyCreateErr = &accounts.APIError{Status: http.StatusConflict, Code: "elsewhere", Message: "nope"}
	assertExactError(t, keyCall(t, srv, http.MethodPost, "/api/me/api-keys", `{"name":"ci-bot"}`, "", "assemble", "sess"), "internal", "internal error")

	missing := &accounts.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "not found"}
	users.keyListErr = missing
	users.keyCreateErr = missing
	assertExactError(t, keyCall(t, srv, http.MethodGet, "/api/me/api-keys", "", "", "", "sess"), "not_found", "not found")
	assertExactError(t, keyCall(t, srv, http.MethodPost, "/api/me/api-keys", `{"name":"ci-bot"}`, "", "assemble", "sess"), "not_found", "not found")

	for _, callErr := range []error{
		&accounts.APIError{Status: http.StatusInternalServerError, Code: "internal", Message: "unavailable"},
		&accounts.APIError{Status: http.StatusTeapot, Code: "nope", Message: "nope"},
		errors.New("connection refused"),
		errors.New("decode accounts response: invalid character"),
		context.DeadlineExceeded,
	} {
		failed := keyAccounts()
		failed.keyListErr = callErr
		failed.keyCreateErr = callErr
		failed.keyDeleteErr = callErr
		up := keyGateway(t, failed, nil, nil, nil)
		for _, op := range apiKeyRoutes() {
			assertExactError(t, keyCall(t, up, op.method, op.path, op.body, "", "assemble", "sess"), "internal", "internal error")
		}
	}
}

func TestAPIKeyRoutesDoNotLeakSecretOrName(t *testing.T) {
	var logs bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&logs, nil))
	users := keyAccounts()
	srv := keyGateway(t, users, nil, nil, log)
	const name = "nightly-bot"
	resp := keyCall(t, srv, http.MethodPost, "/api/me/api-keys", `{"name":"`+name+`"}`, "", "assemble", "sess")
	var created map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	secret, _ := created["secret"].(string)
	if secret == "" || strings.Contains(logs.String(), secret) || strings.Contains(logs.String(), name) {
		t.Fatalf("log %s", logs.String())
	}
	logs.Reset()
	listed := keyCall(t, srv, http.MethodGet, "/api/me/api-keys", "", "", "", "sess")
	raw, _ := io.ReadAll(listed.Body)
	listed.Body.Close()
	if strings.Contains(string(raw), secret) || strings.Contains(logs.String(), secret) || strings.Contains(logs.String(), name) {
		t.Fatalf("list log %s", logs.String())
	}
	logs.Reset()
	users.keyCreateErr = errors.New("connection refused")
	bad := keyCall(t, srv, http.MethodPost, "/api/me/api-keys", `{"name":"`+name+`"}`, "", "assemble", "sess")
	errBody, _ := io.ReadAll(bad.Body)
	bad.Body.Close()
	if bad.StatusCode != http.StatusInternalServerError || strings.Contains(string(errBody), secret) || strings.Contains(string(errBody), name) || strings.Contains(logs.String(), secret) || strings.Contains(logs.String(), name) {
		t.Fatalf("err %d %s log %s", bad.StatusCode, errBody, logs.String())
	}
}

func TestAPIKeyRouteMethodAndTrailingSlash(t *testing.T) {
	srv := keyGateway(t, keyAccounts(), nil, nil, nil)
	for _, op := range []struct{ method, path string }{
		{http.MethodPut, "/api/me/api-keys"},
		{http.MethodPatch, "/api/me/api-keys"},
		{http.MethodGet, "/api/me/api-keys/6b1e2a44-1c0a-4e3b-9f77-0c1d2e3f4a5b"},
	} {
		assertExactError(t, keyCall(t, srv, op.method, op.path, "", "", "assemble", "sess"), "method_not_allowed", "method not allowed")
	}
	for _, path := range []string{"/api/me/api-keys/", "/api/me/api-keys/6b1e2a44-1c0a-4e3b-9f77-0c1d2e3f4a5b/"} {
		assertExactError(t, keyCall(t, srv, http.MethodGet, path, "", "", "", "sess"), "not_found", "not found")
	}
}

func apiKeyRoutes() []struct{ method, path, body string } {
	return []struct{ method, path, body string }{
		{http.MethodGet, "/api/me/api-keys", ""},
		{http.MethodPost, "/api/me/api-keys", `{"name":"ci-bot"}`},
		{http.MethodDelete, "/api/me/api-keys/6b1e2a44-1c0a-4e3b-9f77-0c1d2e3f4a5b", ""},
	}
}

func decodeKeyList(t *testing.T, resp *http.Response) []map[string]any {
	t.Helper()
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("list %d %s", resp.StatusCode, b)
	}
	var body struct {
		APIKeys []map[string]any `json:"apiKeys"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	return body.APIKeys
}
