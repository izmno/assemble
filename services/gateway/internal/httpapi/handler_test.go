package httpapi_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/gateway/internal/accounts"            // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/auth"                // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/httpapi"             // pragma: allowlist secret
	gwstations "github.com/Izmno/assemble/services/gateway/internal/stations" // pragma: allowlist secret
)

func TestRouterServesShellAndKeepsAPIErrors(t *testing.T) {
	srv := httptest.NewServer(httpapi.Router(newHandler(t, &fakeOIDC{}, &fakeAccounts{})))
	t.Cleanup(srv.Close)

	home, err := http.Get(srv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer home.Body.Close()
	body, _ := io.ReadAll(home.Body)
	if home.StatusCode != http.StatusOK || home.Header.Get("Cache-Control") != "no-cache" {
		t.Fatalf("home %d cache %q", home.StatusCode, home.Header.Get("Cache-Control"))
	}
	if !strings.Contains(string(body), `id="root"`) {
		t.Fatalf("body %s", body)
	}

	missing, err := http.Get(srv.URL + "/api/missing")
	if err != nil {
		t.Fatal(err)
	}
	defer missing.Body.Close()
	if missing.StatusCode != http.StatusNotFound {
		t.Fatalf("status %d", missing.StatusCode)
	}
	assertErrorCode(t, missing, "not_found")
}

func TestPostMCPIsNotFound(t *testing.T) {
	srv := httptest.NewServer(httpapi.Router(newHandler(t, &fakeOIDC{}, &fakeAccounts{})))
	t.Cleanup(srv.Close)

	resp, err := http.Post(srv.URL+"/mcp", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status %d", resp.StatusCode)
	}
	assertErrorCode(t, resp, "not_found")
}

func TestMeRequiresSession(t *testing.T) {
	srv := httptest.NewServer(httpapi.Router(newHandler(t, &fakeOIDC{}, &fakeAccounts{})))
	t.Cleanup(srv.Close)

	resp, err := http.Get(srv.URL + "/api/me")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status %d", resp.StatusCode)
	}
	assertErrorCode(t, resp, "unauthenticated")
}

func TestLogoutRequiresCSRFHeader(t *testing.T) {
	srv := httptest.NewServer(httpapi.Router(newHandler(t, &fakeOIDC{}, &fakeAccounts{})))
	t.Cleanup(srv.Close)

	resp, err := http.Post(srv.URL+"/auth/logout", "text/plain", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status %d", resp.StatusCode)
	}
	assertErrorCode(t, resp, "forbidden")
}

func TestLogoutClearsSession(t *testing.T) {
	users := &fakeAccounts{}
	h := newHandler(t, &fakeOIDC{}, users)
	srv := httptest.NewServer(httpapi.Router(h))
	t.Cleanup(srv.Close)

	req, err := http.NewRequest(http.MethodPost, srv.URL+"/auth/logout", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Requested-With", "assemble")
	req.AddCookie(&http.Cookie{Name: "assemble_session", Value: "sess-1"})
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("status %d", resp.StatusCode)
	}
	if users.deleted != "sess-1" {
		t.Fatalf("deleted %q", users.deleted)
	}
	if cleared := resp.Header.Get("Set-Cookie"); !strings.Contains(cleared, "assemble_session=") {
		t.Fatalf("set-cookie %q", cleared)
	}
}

func TestLoginRedirectsAndCallbackSetsSession(t *testing.T) {
	users := &fakeAccounts{
		user: accounts.User{
			ID: "user-1", Email: "ada@example.com", DisplayName: "Ada", CreatedAt: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC),
		},
		session: accounts.Session{ID: "sess-1", ExpiresAt: time.Now().Add(time.Hour)},
	}
	oidc := &fakeOIDC{redirect: "http://idp.example/authorize?state=state-1"}
	srv := httptest.NewServer(httpapi.Router(newHandler(t, oidc, users)))
	t.Cleanup(srv.Close)

	client := &http.Client{CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	resp, err := client.Get(srv.URL + "/auth/login?redirect=https://evil.example")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusFound || resp.Header.Get("Location") != oidc.redirect {
		t.Fatalf("login redirect %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	var txn *http.Cookie
	for _, ck := range resp.Cookies() {
		if ck.Name == "assemble_oidc" {
			txn = ck
		}
	}
	if txn == nil {
		t.Fatal("missing oidc cookie")
	}

	req, err := http.NewRequest(http.MethodGet, srv.URL+"/auth/callback?code=code-1&state="+oidc.txn.State, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(txn)
	resp, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusFound || resp.Header.Get("Location") != "/" {
		t.Fatalf("callback %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	var session *http.Cookie
	for _, ck := range resp.Cookies() {
		if ck.Name == "assemble_session" && ck.Value == "sess-1" {
			session = ck
		}
	}
	if session == nil {
		t.Fatal("missing session cookie")
	}
	if users.created.Email != "ada@example.com" {
		t.Fatalf("created %+v", users.created)
	}

	me, err := http.NewRequest(http.MethodGet, srv.URL+"/api/me", nil)
	if err != nil {
		t.Fatal(err)
	}
	me.AddCookie(session)
	resp, err = client.Do(me)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("me %d", resp.StatusCode)
	}
	var body struct {
		ID          string  `json:"id"`
		Email       string  `json:"email"`
		DisplayName string  `json:"displayName"`
		AvatarURL   *string `json:"avatarUrl"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body.ID != "user-1" || body.Email != "ada@example.com" || body.DisplayName != "Ada" || body.AvatarURL != nil {
		t.Fatalf("body %+v", body)
	}
}

func TestPatchRequiresCSRFAndUpdatesName(t *testing.T) {
	users := &fakeAccounts{
		user: accounts.User{ID: "user-1", Email: "ada@example.com", DisplayName: "Ada", CreatedAt: time.Now().UTC()},
	}
	srv := httptest.NewServer(httpapi.Router(newHandler(t, &fakeOIDC{}, users)))
	t.Cleanup(srv.Close)
	client := &http.Client{}

	noHeader, err := http.NewRequest(http.MethodPatch, srv.URL+"/api/me", strings.NewReader(`{"displayName":"Ada King"}`))
	if err != nil {
		t.Fatal(err)
	}
	noHeader.Header.Set("Content-Type", "application/json")
	noHeader.AddCookie(&http.Cookie{Name: "assemble_session", Value: "sess"})
	resp, err := client.Do(noHeader)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status %d", resp.StatusCode)
	}

	req, err := http.NewRequest(http.MethodPatch, srv.URL+"/api/me", strings.NewReader(`{"displayName":"Ada King"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Requested-With", "assemble")
	req.AddCookie(&http.Cookie{Name: "assemble_session", Value: "sess"})
	resp, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("status %d body %s", resp.StatusCode, b)
	}
	if users.renamed != "Ada King" {
		t.Fatalf("renamed %q", users.renamed)
	}
}

func newHandler(t *testing.T, oidc *fakeOIDC, users *fakeAccounts) *httpapi.Server {
	t.Helper()
	return httpapi.New(oidc, users, &fakeStations{}, &fakeBoard{}, auth.Cookies{
		SessionName: "assemble_session",
		TxnName:     "assemble_oidc",
		Secret:      []byte("0123456789abcdef0123456789abcdef"),
		Secure:      false,
	}, nil, nil)
}

func assertErrorCode(t *testing.T, resp *http.Response, code string) {
	t.Helper()
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body.Error.Code != code || body.Error.Message == "" {
		t.Fatalf("error %+v", body.Error)
	}
}

type fakeOIDC struct {
	redirect string
	txn      auth.Txn
	id       auth.Identity
}

func (f *fakeOIDC) Begin() (string, auth.Txn, error) {
	f.txn = auth.Txn{State: "state-1", Verifier: "verifier", Nonce: "nonce", Exp: time.Now().Add(time.Minute)}
	if f.redirect == "" {
		f.redirect = "http://idp.example/authorize"
	}
	if f.id.Subject == "" {
		f.id = auth.Identity{Issuer: "https://idp", Subject: "ada", Email: "ada@example.com", DisplayName: "Ada"}
	}
	return f.redirect, f.txn, nil
}

func (f *fakeOIDC) Complete(_ context.Context, code string, txn auth.Txn) (auth.Identity, error) {
	if code == "" || txn.State != f.txn.State {
		return auth.Identity{}, context.Canceled
	}
	return f.id, nil
}

type fakeAccounts struct {
	mu           sync.Mutex
	user         accounts.User
	session      accounts.Session
	created      accounts.Identity
	deleted      string
	renamed      string
	bySession    map[string]accounts.User
	byID         map[string]accounts.User
	lookups      [][]string
	usersErr     error
	sessions     int
	keys         map[string]accounts.User
	keyID        string
	keyErr       error
	keyHits      int
	lastKey      string
	ownedKeys    map[string][]accounts.CreatedAPIKey
	keyListErr   error
	keyCreateErr error
	keyDeleteErr error
	keyLists     int
	keyCreates   int
	keyDeletes   int
	keyUserID    string
	keyName      string
	keyTarget    string
}

func (f *fakeAccounts) CreateSession(_ context.Context, in accounts.Identity) (accounts.User, accounts.Session, error) {
	f.created = in
	return f.user, f.session, nil
}

func (f *fakeAccounts) Session(_ context.Context, id string) (accounts.User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sessions++
	if id == "" {
		return accounts.User{}, &accounts.APIError{Status: http.StatusUnauthorized, Code: "unauthenticated", Message: "authentication required"}
	}
	if f.bySession != nil {
		user, ok := f.bySession[id]
		if !ok {
			return accounts.User{}, &accounts.APIError{Status: http.StatusUnauthorized, Code: "unauthenticated", Message: "authentication required"}
		}
		return user, nil
	}
	return f.user, nil
}

func (f *fakeAccounts) DeleteSession(_ context.Context, id string) error {
	f.deleted = id
	return nil
}

func (f *fakeAccounts) UpdateDisplayName(_ context.Context, _, name string) (accounts.User, error) {
	f.renamed = name
	f.user.DisplayName = name
	return f.user, nil
}

func (f *fakeAccounts) Users(_ context.Context, ids []string) ([]accounts.User, error) {
	f.lookups = append(f.lookups, append([]string(nil), ids...))
	if f.usersErr != nil {
		return nil, f.usersErr
	}
	out := make([]accounts.User, 0, len(ids))
	for _, id := range ids {
		if u, ok := f.byID[id]; ok {
			out = append(out, u)
		}
	}
	return out, nil
}

func (f *fakeAccounts) VerifyAPIKey(_ context.Context, key string) (accounts.VerifiedKey, error) {
	f.keyHits++
	f.lastKey = key
	if f.keyErr != nil {
		return accounts.VerifiedKey{}, f.keyErr
	}
	user, ok := f.keys[key]
	if !ok {
		return accounts.VerifiedKey{}, &accounts.APIError{Status: http.StatusUnauthorized, Code: "unauthenticated", Message: "authentication required"}
	}
	return accounts.VerifiedKey{KeyID: f.keyID, User: user}, nil
}

func (f *fakeAccounts) ListAPIKeys(_ context.Context, userID string) ([]accounts.APIKey, error) {
	f.keyLists++
	f.keyUserID = userID
	if f.keyListErr != nil {
		return nil, f.keyListErr
	}
	rows := f.ownedKeys[userID]
	out := make([]accounts.APIKey, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.APIKey)
	}
	return out, nil
}

func (f *fakeAccounts) CreateAPIKey(_ context.Context, userID, name string) (accounts.CreatedAPIKey, error) {
	f.keyCreates++
	f.keyUserID = userID
	f.keyName = name
	if f.keyCreateErr != nil {
		return accounts.CreatedAPIKey{}, f.keyCreateErr
	}
	secret := "asm_" + strings.Repeat("z", 43)
	id := "6b1e2a44-1c0a-4e3b-9f77-0c1d2e3f4a5b"
	if f.keyCreates > 1 {
		id = "7c2f3b55-2d1b-4f4c-8a88-1d2e3f4a5b6c"
	}
	created := accounts.CreatedAPIKey{
		APIKey: accounts.APIKey{
			ID:        id,
			Name:      name,
			Prefix:    secret[:8],
			CreatedAt: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC).Add(time.Duration(f.keyCreates) * time.Minute),
			ExpiresAt: time.Date(2027, 3, 8, 12, 0, 0, 0, time.UTC),
		},
		Secret: secret,
	}
	if f.ownedKeys == nil {
		f.ownedKeys = map[string][]accounts.CreatedAPIKey{}
	}
	f.ownedKeys[userID] = append([]accounts.CreatedAPIKey{created}, f.ownedKeys[userID]...)
	return created, nil
}

func (f *fakeAccounts) DeleteAPIKey(_ context.Context, userID, keyID string) error {
	f.keyDeletes++
	f.keyUserID = userID
	f.keyTarget = keyID
	if f.keyDeleteErr != nil {
		return f.keyDeleteErr
	}
	rows := f.ownedKeys[userID]
	for i, row := range rows {
		if row.ID == keyID {
			f.ownedKeys[userID] = append(rows[:i], rows[i+1:]...)
			return nil
		}
	}
	return &accounts.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "not found"}
}

func (f *fakeAccounts) Ready(context.Context) error { return nil }

type fakeStations struct {
	historyFn       func(id string) (json.RawMessage, error)
	configFn        func(id string, revision int) (json.RawMessage, error)
	historyN        int
	configN         int
	putUser         string
	putBody         []byte
	putN            int
	rows            []gwstations.Station
	lines           []gwstations.Line
	lineRows        map[string][]gwstations.Station
	listLinesErr    error
	listErr         error
	listN           int
	listLineIDs     []string
	createStation   gwstations.Station
	createErr       error
	updateStation   gwstations.Station
	updateErr       error
	updateUser      string
	updateID        string
	updateBody      []byte
	deleteErr       error
	putErr          error
	agents          []gwstations.Agent
	listAgentsErr   error
	createAgent     gwstations.Agent
	createAgentErr  error
	updateAgent     gwstations.Agent
	updateAgentErr  error
	updateAgentUser string
	updateAgentID   string
	updateAgentBody []byte
}

func (f *fakeStations) List(ctx context.Context) ([]gwstations.Station, error) {
	return f.ListLine(ctx, "")
}

func (f *fakeStations) ListLine(_ context.Context, lineID string) ([]gwstations.Station, error) {
	f.listN++
	f.listLineIDs = append(f.listLineIDs, lineID)
	if f.listErr != nil {
		return nil, f.listErr
	}
	if f.lineRows != nil {
		id := lineID
		if id == "" && len(f.lines) > 0 {
			id = f.lines[0].ID
		}
		if rows, ok := f.lineRows[id]; ok {
			if rows == nil {
				return []gwstations.Station{}, nil
			}
			return rows, nil
		}
		if f.knownLine(id) {
			return []gwstations.Station{}, nil
		}
		return nil, &gwstations.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "line not found"}
	}
	if f.rows == nil {
		return []gwstations.Station{}, nil
	}
	return f.rows, nil
}

func (f *fakeStations) knownLine(id string) bool {
	for _, line := range f.lines {
		if line.ID == id {
			return true
		}
	}
	return false
}

func (f *fakeStations) Create(context.Context, []byte) (gwstations.Station, error) {
	if f.createErr != nil {
		return gwstations.Station{}, f.createErr
	}
	return f.createStation, nil
}

func (f *fakeStations) Update(_ context.Context, id, userID string, body []byte) (gwstations.Station, error) {
	f.updateID = id
	f.updateUser = userID
	f.updateBody = append([]byte(nil), body...)
	if f.updateErr != nil {
		return gwstations.Station{}, f.updateErr
	}
	return f.updateStation, nil
}

func (f *fakeStations) Delete(context.Context, string) error { return f.deleteErr }

func (f *fakeStations) GetConfig(context.Context, string) (json.RawMessage, error) {
	return json.RawMessage(`{"guidelines":"","builder":{"instructions":""},"inspector":{"enabled":false,"instructions":"","blocksApproval":false},"sendBack":"any_earlier","revision":0,"updatedAt":null}`), nil
}

func (f *fakeStations) History(_ context.Context, id string) (json.RawMessage, error) {
	f.historyN++
	if f.historyFn != nil {
		return f.historyFn(id)
	}
	return json.RawMessage(`{"revisions":[]}`), nil
}

func (f *fakeStations) ConfigAt(_ context.Context, id string, revision int) (json.RawMessage, error) {
	f.configN++
	if f.configFn != nil {
		return f.configFn(id, revision)
	}
	return nil, &gwstations.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "revision not found"}
}

func (f *fakeStations) PutConfig(_ context.Context, _ string, userID string, body []byte) (json.RawMessage, error) {
	f.putN++
	f.putUser = userID
	f.putBody = append([]byte(nil), body...)
	if f.putErr != nil {
		return nil, f.putErr
	}
	return json.RawMessage(`{"guidelines":"","builder":{"instructions":""},"inspector":{"enabled":false,"instructions":"","blocksApproval":false},"sendBack":"any_earlier","revision":1,"updatedAt":"2026-12-11T20:00:00Z"}`), nil
}

func (f *fakeStations) ListAgents(context.Context) ([]gwstations.Agent, error) {
	if f.listAgentsErr != nil {
		return nil, f.listAgentsErr
	}
	if f.agents == nil {
		return []gwstations.Agent{}, nil
	}
	return f.agents, nil
}

func (f *fakeStations) CreateAgent(context.Context, []byte) (gwstations.Agent, error) {
	if f.createAgentErr != nil {
		return gwstations.Agent{}, f.createAgentErr
	}
	return f.createAgent, nil
}

func (f *fakeStations) UpdateAgent(_ context.Context, id, userID string, body []byte) (gwstations.Agent, error) {
	f.updateAgentID = id
	f.updateAgentUser = userID
	f.updateAgentBody = append([]byte(nil), body...)
	if f.updateAgentErr != nil {
		return gwstations.Agent{}, f.updateAgentErr
	}
	return f.updateAgent, nil
}

func (f *fakeStations) ListLines(context.Context) ([]gwstations.Line, error) {
	if f.listLinesErr != nil {
		return nil, f.listLinesErr
	}
	if f.lines != nil {
		return f.lines, nil
	}
	return []gwstations.Line{}, nil
}

func (f *fakeStations) CreateLine(context.Context, []byte) (gwstations.Line, error) {
	return gwstations.Line{}, nil
}

func (f *fakeStations) UpdateLine(context.Context, string, []byte) (gwstations.Line, error) {
	return gwstations.Line{}, nil
}

func (f *fakeStations) Ready(context.Context) error { return nil }
