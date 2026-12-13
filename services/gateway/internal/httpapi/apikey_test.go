package httpapi_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/gateway/internal/accounts" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/auth"     // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/httpapi"  // pragma: allowlist secret
)

const (
	apiKeyID = "11111111-1111-4111-8111-111111111111"
	apiOwner = "22222222-2222-4222-8222-222222222222"
	stationA = "33333333-3333-4333-8333-333333333333"
)

func TestAPIKeyReads(t *testing.T) {
	users := keyAccounts()
	line := &fakeStations{}
	line.configFn = func(string, int) (json.RawMessage, error) {
		return json.RawMessage(`{"revision":1}`), nil
	}
	srv := keyGateway(t, users, line, &fakeBoard{}, nil)
	for _, path := range []string{
		"/api/me",
		"/api/stations",
		"/api/items",
		"/api/stations/" + stationA + "/config",
		"/api/stations/" + stationA + "/config/history",
		"/api/stations/" + stationA + "/config/history/1",
	} {
		resp := keyCall(t, srv, http.MethodGet, path, "", bearer(apiKeySecret), "", "")
		if resp.StatusCode != http.StatusOK {
			b, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			t.Fatalf("%s %d %s", path, resp.StatusCode, b)
		}
		resp.Body.Close()
	}
	if users.sessions != 0 || users.keyHits != 6 || users.lastKey != apiKeySecret {
		t.Fatalf("sessions %d hits %d", users.sessions, users.keyHits)
	}
}

func TestAPIKeyWritesIgnoreCSRFAndForwardOwner(t *testing.T) {
	users := keyAccounts()
	line := &fakeStations{}
	items := &fakeBoard{}
	srv := keyGateway(t, users, line, items, nil)
	writes := []struct {
		method, path, body string
		want               int
	}{
		{http.MethodPatch, "/api/me", `{"displayName":"Ada King"}`, http.StatusOK},
		{http.MethodPost, "/api/stations", `{"name":"Input","artifact":"entry"}`, http.StatusCreated},
		{http.MethodPatch, "/api/stations/" + stationA, `{"name":"Review"}`, http.StatusOK},
		{http.MethodPut, "/api/stations/" + stationA + "/config", `{"revision":0}`, http.StatusOK},
		{http.MethodPost, "/api/items", `{"title":"Widget"}`, http.StatusCreated},
		{http.MethodDelete, "/api/stations/" + stationA, "", http.StatusNoContent},
	}
	for _, header := range []string{"", "nope"} {
		for _, op := range writes {
			resp := keyCall(t, srv, op.method, op.path, op.body, bearer(apiKeySecret), header, "")
			raw, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if resp.StatusCode != op.want {
				t.Fatalf("%s %s header %q %d %s", op.method, op.path, header, resp.StatusCode, raw)
			}
			if strings.Contains(string(raw), apiKeySecret) {
				t.Fatal("response contains the key")
			}
		}
	}
	if users.sessions != 0 || line.putUser != apiOwner || line.putN != 2 {
		t.Fatalf("sessions %d saver %q puts %d", users.sessions, line.putUser, line.putN)
	}
	if len(items.userIDs) != 2 {
		t.Fatalf("creators %#v", items.userIDs)
	}
	for _, id := range items.userIDs {
		if id != apiOwner {
			t.Fatalf("creator %s", id)
		}
	}
}

func TestAPIKeyDoesNotFallBackToCookie(t *testing.T) {
	users := keyAccounts()
	users.bySession = map[string]accounts.User{"sess": keyOwner()}
	srv := keyGateway(t, users, nil, nil, nil)
	unknown := keyCall(t, srv, http.MethodGet, "/api/me", "", bearer("asm_"+strings.Repeat("b", 43)), "", "sess")
	if unknown.Header.Get("WWW-Authenticate") != "Bearer" || len(unknown.Header.Values("Set-Cookie")) != 0 {
		unknown.Body.Close()
		t.Fatalf("www %q cookie %q", unknown.Header.Get("WWW-Authenticate"), unknown.Header.Values("Set-Cookie"))
	}
	assertExactError(t, unknown, "unauthenticated", "invalid API key")

	users.keyErr = &accounts.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "invalid request"}
	refused := keyCall(t, srv, http.MethodGet, "/api/me", "", bearer(apiKeySecret), "", "sess")
	if refused.Header.Get("WWW-Authenticate") != "Bearer" || len(refused.Header.Values("Set-Cookie")) != 0 {
		refused.Body.Close()
		t.Fatalf("www %q cookie %q", refused.Header.Get("WWW-Authenticate"), refused.Header.Values("Set-Cookie"))
	}
	assertExactError(t, refused, "unauthenticated", "invalid API key")
	if users.sessions != 0 {
		t.Fatalf("session lookups %d", users.sessions)
	}
}

func TestValidKeyIgnoresStaleCookie(t *testing.T) {
	users := keyAccounts()
	users.bySession = map[string]accounts.User{}
	srv := keyGateway(t, users, nil, nil, nil)
	resp := keyCall(t, srv, http.MethodGet, "/api/me", "", bearer(apiKeySecret), "", "stale")
	if resp.StatusCode != http.StatusOK || len(resp.Header.Values("Set-Cookie")) != 0 {
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		t.Fatalf("%d cookie %q %s", resp.StatusCode, resp.Header.Values("Set-Cookie"), b)
	}
	var body struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if body.ID != apiOwner || users.sessions != 0 {
		t.Fatalf("id %s sessions %d", body.ID, users.sessions)
	}
}

func TestAPIKeyRefusedBeforeVerify(t *testing.T) {
	users := keyAccounts()
	h := keyHandler(t, users, nil, nil, nil)
	// The header is set on the request. A token of only spaces would be
	// trimmed away if it traveled over the wire.
	for _, token := range []string{"", "   ", strings.Repeat("c", 600)} {
		req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Header().Get("WWW-Authenticate") != "Bearer" || rec.Header().Get("Set-Cookie") != "" {
			t.Fatalf("token len %d www %q cookie %q body %s", len(token), rec.Header().Get("WWW-Authenticate"), rec.Header().Get("Set-Cookie"), rec.Body.String())
		}
		if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), `"invalid API key"`) || (token != "" && strings.Contains(rec.Body.String(), token)) {
			t.Fatalf("token len %d %d %s", len(token), rec.Code, rec.Body.String())
		}
	}
	if users.keyHits != 0 {
		t.Fatalf("hits %d", users.keyHits)
	}
}

func TestAPIKeyVerifyFailureIsInternal(t *testing.T) {
	secret := apiKeySecret
	var logs bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&logs, nil))
	errs := []error{
		&accounts.APIError{Status: http.StatusInternalServerError, Code: "internal", Message: "unavailable"},
		&accounts.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "missing"},
		errors.New("accounts verify: empty user id"),
		errors.New("decode accounts response: invalid character"),
		errors.New("connection refused"),
	}
	for _, verifyErr := range errs {
		users := keyAccounts()
		users.keyErr = verifyErr
		line := &fakeStations{}
		items := &fakeBoard{}
		srv := keyGateway(t, users, line, items, log)
		for _, path := range []string{"/api/items", "/api/stations/" + stationA + "/config/history"} {
			resp := keyCall(t, srv, http.MethodGet, path, "", bearer(secret), "", "")
			raw, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if resp.StatusCode != http.StatusInternalServerError || resp.Header.Get("WWW-Authenticate") != "" {
				t.Fatalf("%s %d %s", path, resp.StatusCode, raw)
			}
			if strings.Contains(string(raw), secret) || strings.Contains(logs.String(), secret) {
				t.Fatal("key leaked")
			}
			assertExactError(t, &http.Response{Body: io.NopCloser(bytes.NewReader(raw)), Header: resp.Header}, "internal", "internal error")
		}
		put := keyCall(t, srv, http.MethodPut, "/api/stations/"+stationA+"/config", `{"revision":0}`, bearer(secret), "", "")
		put.Body.Close()
		if put.StatusCode != http.StatusInternalServerError || items.lists != 0 || items.creates != 0 || line.historyN != 0 || line.putN != 0 {
			t.Fatalf("status %d lists %d history %d puts %d", put.StatusCode, items.lists, line.historyN, line.putN)
		}
	}
}

func TestIgnoredCredentialsAreNotKeys(t *testing.T) {
	users := keyAccounts()
	srv := keyGateway(t, users, nil, nil, nil)
	basic := keyCall(t, srv, http.MethodGet, "/api/me", "", "Basic "+apiKeySecret, "", "")
	if basic.Header.Get("WWW-Authenticate") != "" {
		basic.Body.Close()
		t.Fatal("basic set www-authenticate")
	}
	assertExactError(t, basic, "unauthenticated", "authentication required")
	query := keyCall(t, srv, http.MethodGet, "/api/me?key="+apiKeySecret, "", "", "", "")
	assertExactError(t, query, "unauthenticated", "authentication required")
	if users.keyHits != 0 || users.sessions != 0 {
		t.Fatalf("hits %d sessions %d", users.keyHits, users.sessions)
	}
}

func TestAuthRoutesIgnoreAPIKeys(t *testing.T) {
	users := keyAccounts()
	srv := keyGateway(t, users, nil, nil, nil)
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	login, err := http.NewRequest(http.MethodGet, srv.URL+"/auth/login", nil)
	if err != nil {
		t.Fatal(err)
	}
	login.Header.Set("Authorization", bearer(apiKeySecret))
	resp, err := client.Do(login)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusFound || resp.Header.Get("Location") == "" || users.keyHits != 0 {
		t.Fatalf("login %d %q hits %d", resp.StatusCode, resp.Header.Get("Location"), users.keyHits)
	}
	noHeader := keyCall(t, srv, http.MethodPost, "/auth/logout", "", bearer(apiKeySecret), "", "sess-1")
	assertExactError(t, noHeader, "forbidden", "missing X-Requested-With header")
	cleared := keyCall(t, srv, http.MethodPost, "/auth/logout", "", bearer(apiKeySecret), "assemble", "sess-1")
	raw, _ := io.ReadAll(cleared.Body)
	cleared.Body.Close()
	if cleared.StatusCode != http.StatusNoContent || users.deleted != "sess-1" || !strings.Contains(cleared.Header.Get("Set-Cookie"), "assemble_session=") || users.keyHits != 0 {
		t.Fatalf("logout %d %q deleted %q hits %d %s", cleared.StatusCode, cleared.Header.Get("Set-Cookie"), users.deleted, users.keyHits, raw)
	}
}

func TestCookieCSRFOrderUnchanged(t *testing.T) {
	users := &fakeAccounts{
		user:      keyOwner(),
		bySession: map[string]accounts.User{"sess": keyOwner()},
	}
	srv := keyGateway(t, users, &fakeStations{}, &fakeBoard{}, nil)
	headerFirst := []struct{ method, path, body string }{
		{http.MethodPatch, "/api/me", `{"displayName":"Ada"}`},
		{http.MethodPut, "/api/stations/" + stationA + "/config", `{"revision":0}`},
		{http.MethodPost, "/api/items", `{"title":"Widget"}`},
	}
	for _, op := range headerFirst {
		for _, cookie := range []string{"", "sess"} {
			resp := keyCall(t, srv, op.method, op.path, op.body, "", "", cookie)
			assertExactError(t, resp, "forbidden", "missing X-Requested-With header")
		}
		wrong := keyCall(t, srv, op.method, op.path, op.body, "", "nope", "sess")
		assertExactError(t, wrong, "forbidden", "missing X-Requested-With header")
		noSession := keyCall(t, srv, op.method, op.path, op.body, "", "assemble", "")
		assertExactError(t, noSession, "unauthenticated", "authentication required")
	}
	sessionFirst := []struct{ method, path, body string }{
		{http.MethodPost, "/api/stations", `{"name":"Input","artifact":"entry"}`},
		{http.MethodPatch, "/api/stations/" + stationA, `{"name":"Review"}`},
		{http.MethodDelete, "/api/stations/" + stationA, ""},
	}
	for _, op := range sessionFirst {
		for _, header := range []string{"", "assemble", "nope"} {
			resp := keyCall(t, srv, op.method, op.path, op.body, "", header, "")
			assertExactError(t, resp, "unauthenticated", "authentication required")
		}
		for _, header := range []string{"", "nope"} {
			resp := keyCall(t, srv, op.method, op.path, op.body, "", header, "sess")
			assertExactError(t, resp, "forbidden", "missing X-Requested-With header")
		}
	}
	if users.keyHits != 0 {
		t.Fatalf("hits %d", users.keyHits)
	}
}

func TestDuplicateCSRFHeaderStillForbidden(t *testing.T) {
	users := &fakeAccounts{user: keyOwner(), bySession: map[string]accounts.User{"sess": keyOwner()}}
	srv := keyGateway(t, users, nil, nil, nil)
	for _, target := range []struct{ method, path string }{
		{http.MethodPatch, "/api/me"},
		{http.MethodPost, "/api/stations"},
	} {
		req, err := http.NewRequest(target.method, srv.URL+target.path, strings.NewReader(`{}`))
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
			resp.Body.Close()
			t.Fatalf("%s %d", target.path, resp.StatusCode)
		}
		assertExactError(t, resp, "forbidden", "missing X-Requested-With header")
	}
}

func TestAPIKeyIsVerifiedOncePerRequest(t *testing.T) {
	users := keyAccounts()
	srv := keyGateway(t, users, nil, nil, nil)
	for range 2 {
		resp := keyCall(t, srv, http.MethodGet, "/api/me", "", bearer(apiKeySecret), "", "")
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status %d", resp.StatusCode)
		}
	}
	if users.keyHits != 2 {
		t.Fatalf("hits %d", users.keyHits)
	}
	users.keyErr = &accounts.APIError{Status: http.StatusUnauthorized, Code: "unauthenticated", Message: "authentication required"}
	again := keyCall(t, srv, http.MethodGet, "/api/me", "", bearer(apiKeySecret), "", "")
	assertExactError(t, again, "unauthenticated", "invalid API key")
	if users.keyHits != 3 {
		t.Fatalf("hits %d", users.keyHits)
	}

	fresh := keyAccounts()
	one := keyGateway(t, fresh, &fakeStations{}, &fakeBoard{}, nil)
	created := keyCall(t, one, http.MethodPost, "/api/stations", `{"name":"Input","artifact":"entry"}`, bearer(apiKeySecret), "", "")
	created.Body.Close()
	if created.StatusCode != http.StatusCreated || fresh.keyHits != 1 || fresh.sessions != 0 {
		t.Fatalf("status %d hits %d sessions %d", created.StatusCode, fresh.keyHits, fresh.sessions)
	}
}

func TestAPIKeyLogRecordsIDNotSecret(t *testing.T) {
	var logs bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&logs, nil))
	users := keyAccounts()
	srv := keyGateway(t, users, nil, nil, log)
	ok := keyCall(t, srv, http.MethodGet, "/api/me", "", bearer(apiKeySecret), "", "")
	ok.Body.Close()
	if ok.StatusCode != http.StatusOK || !strings.Contains(logs.String(), apiKeyID) || strings.Contains(logs.String(), apiKeySecret) {
		t.Fatalf("status %d log %s", ok.StatusCode, logs.String())
	}
	logs.Reset()
	users.keyErr = errors.New("connection refused")
	bad := keyCall(t, srv, http.MethodGet, "/api/me", "", bearer(apiKeySecret), "", "")
	bad.Body.Close()
	if bad.StatusCode != http.StatusInternalServerError || strings.Contains(logs.String(), apiKeySecret) || strings.Contains(logs.String(), apiKeyID) {
		t.Fatalf("status %d log %s", bad.StatusCode, logs.String())
	}
}

var apiKeySecret = "asm_" + strings.Repeat("a", 43)

func bearer(token string) string { return "Bearer " + token }

func keyOwner() accounts.User {
	return accounts.User{
		ID: apiOwner, Email: "ada@example.com", DisplayName: "Ada",
		CreatedAt: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC),
	}
}

func keyAccounts() *fakeAccounts {
	return &fakeAccounts{
		user:  keyOwner(),
		keys:  map[string]accounts.User{apiKeySecret: keyOwner()},
		keyID: apiKeyID,
	}
}

func keyHandler(t *testing.T, users *fakeAccounts, line *fakeStations, items *fakeBoard, log *slog.Logger) http.Handler {
	t.Helper()
	if line == nil {
		line = &fakeStations{}
	}
	if items == nil {
		items = &fakeBoard{}
	}
	h := httpapi.New(&fakeOIDC{}, users, line, items, auth.Cookies{
		SessionName: "assemble_session",
		TxnName:     "assemble_oidc",
		Secret:      []byte("0123456789abcdef0123456789abcdef"),
		Secure:      false,
	}, nil, log)
	return httpapi.Router(h)
}

func keyGateway(t *testing.T, users *fakeAccounts, line *fakeStations, items *fakeBoard, log *slog.Logger) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(keyHandler(t, users, line, items, log))
	t.Cleanup(srv.Close)
	return srv
}

func keyCall(t *testing.T, srv *httptest.Server, method, path, body, auth, csrf, cookie string) *http.Response {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, srv.URL+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	if csrf != "" {
		req.Header.Set("X-Requested-With", csrf)
	}
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: "assemble_session", Value: cookie})
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}
