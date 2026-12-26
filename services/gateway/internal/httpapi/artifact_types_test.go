package httpapi_test

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/gateway/internal/accounts"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/artifacts" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/auth"      // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/httpapi"   // pragma: allowlist secret
)

const (
	builtinTypeID = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	notesTypeID   = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	missingTypeID = "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
)

func TestGWTYPE01to03_ListAddRead(t *testing.T) {
	fake := newFakeArtifacts()
	srv := typeGateway(t, fake, nil)
	listed := getTypes(t, srv, http.StatusOK)
	if len(listed) != 1 || listed[0]["name"] != "markdown" || listed[0]["createdBy"] != nil {
		t.Fatalf("list %#v", listed)
	}
	created := postType(t, srv, `{"name":"notes","kind":"markdown","maxBytes":100}`, http.StatusCreated)
	if created["name"] != "notes" || created["createdBy"] != "user-ada" || created["maxBytes"] != 100.0 {
		t.Fatalf("created %#v", created)
	}
	assertEightTypeFields(t, created)
	listed = getTypes(t, srv, http.StatusOK)
	if len(listed) != 2 || listed[0]["name"] != "markdown" || listed[1]["name"] != "notes" {
		t.Fatalf("order %#v", listed)
	}
	got := getType(t, srv, created["id"].(string), http.StatusOK)
	if got["id"] != created["id"] || got["name"] != "notes" {
		t.Fatalf("get %#v", got)
	}
}

func TestGWTYPE04_SignInRequired(t *testing.T) {
	fake := newFakeArtifacts()
	srv := typeGateway(t, fake, nil)
	for _, tc := range []struct {
		method, path, body string
	}{
		{http.MethodGet, "/api/artifact-types", ""},
		{http.MethodPost, "/api/artifact-types", `{"name":"notes","kind":"markdown"}`},
		{http.MethodGet, "/api/artifact-types/" + builtinTypeID, ""},
	} {
		resp := typeCall(t, srv, tc.method, tc.path, tc.body, "", "assemble", "")
		if resp.StatusCode != http.StatusUnauthorized {
			resp.Body.Close()
			t.Fatalf("%s %s %d", tc.method, tc.path, resp.StatusCode)
		}
		assertErrorCode(t, resp, "unauthenticated")
	}
	if fake.hits.Load() != 0 {
		t.Fatalf("artifacts hits %d", fake.hits.Load())
	}
}

func TestGWTYPE05_CookiePOSTRequiresHeader(t *testing.T) {
	fake := newFakeArtifacts()
	srv := typeGateway(t, fake, nil)
	resp := typeCall(t, srv, http.MethodPost, "/api/artifact-types", `{"name":"notes","kind":"markdown"}`, "", "", "sess")
	if resp.StatusCode != http.StatusForbidden {
		resp.Body.Close()
		t.Fatalf("status %d", resp.StatusCode)
	}
	assertErrorCode(t, resp, "forbidden")
	if fake.hits.Load() != 0 {
		t.Fatalf("artifacts hits %d", fake.hits.Load())
	}
	if len(fake.types) != 1 {
		t.Fatalf("stored %#v", fake.types)
	}
}

func TestGWTYPE05_APIKeyPOSTWithoutHeader(t *testing.T) {
	fake := newFakeArtifacts()
	srv := typeGateway(t, fake, nil)
	resp := typeCall(t, srv, http.MethodPost, "/api/artifact-types", `{"name":"notes","kind":"markdown"}`, bearer(apiKeySecret), "", "")
	created := readJSON(t, resp, http.StatusCreated)
	if created["name"] != "notes" || created["createdBy"] != apiOwner {
		t.Fatalf("created %#v", created)
	}
}

func TestGWTYPE06_CreatorIsSignedInUser(t *testing.T) {
	fake := newFakeArtifacts()
	srv := typeGateway(t, fake, nil)
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/api/artifact-types", strings.NewReader(`{"name":"notes","kind":"markdown"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Requested-With", "assemble")
	req.Header.Set("X-User-Id", "someone-else")
	req.AddCookie(&http.Cookie{Name: "assemble_session", Value: "sess"})
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	created := readJSON(t, resp, http.StatusCreated)
	if created["createdBy"] != "user-ada" {
		t.Fatalf("created %#v", created)
	}
	if fake.lastUser != "user-ada" {
		t.Fatalf("X-User-Id %q", fake.lastUser)
	}
}

func TestGWTYPE07_BodyCheck(t *testing.T) {
	fake := newFakeArtifacts()
	srv := typeGateway(t, fake, nil)
	bodies := []string{
		`not json`,
		`null`,
		`[]`,
		`{"name":"notes","kind":"markdown","userId":"x"}`,
		`{"name":"notes","kind":"markdown","extra":true}`,
		`{"name":"notes","kind":"markdown"}{"name":"other"}`,
	}
	for _, body := range bodies {
		resp := typeCall(t, srv, http.MethodPost, "/api/artifact-types", body, "", "assemble", "sess")
		if resp.StatusCode != http.StatusBadRequest {
			resp.Body.Close()
			t.Fatalf("body %s status %d", body, resp.StatusCode)
		}
		assertErrorCode(t, resp, "invalid_request")
	}
	over := `{"name":"` + strings.Repeat("n", (1<<20)+8) + `","kind":"markdown"}`
	resp := typeCall(t, srv, http.MethodPost, "/api/artifact-types", over, "", "assemble", "sess")
	if resp.StatusCode != http.StatusBadRequest {
		resp.Body.Close()
		t.Fatalf("oversize %d", resp.StatusCode)
	}
	assertErrorCode(t, resp, "invalid_request")
	if fake.hits.Load() != 0 {
		t.Fatalf("artifacts hits %d", fake.hits.Load())
	}
}

func TestGWTYPE08_PassThroughErrors(t *testing.T) {
	fake := newFakeArtifacts()
	srv := typeGateway(t, fake, nil)

	blank := typeCall(t, srv, http.MethodPost, "/api/artifact-types", `{"name":"   ","kind":"markdown"}`, "", "assemble", "sess")
	assertStatusCode(t, blank, http.StatusBadRequest, "invalid_request")

	long := typeCall(t, srv, http.MethodPost, "/api/artifact-types", `{"name":"`+strings.Repeat("n", 65)+`","kind":"markdown"}`, "", "assemble", "sess")
	assertStatusCode(t, long, http.StatusBadRequest, "invalid_request")

	zero := typeCall(t, srv, http.MethodPost, "/api/artifact-types", `{"name":"notes","kind":"markdown","maxBytes":0}`, "", "assemble", "sess")
	assertStatusCode(t, zero, http.StatusBadRequest, "invalid_request")

	pdf := typeCall(t, srv, http.MethodPost, "/api/artifact-types", `{"name":"notes","kind":"pdf"}`, "", "assemble", "sess")
	assertStatusCode(t, pdf, http.StatusBadRequest, "unsupported_kind")

	above := typeCall(t, srv, http.MethodPost, "/api/artifact-types", `{"name":"notes","kind":"markdown","maxBytes":10485761}`, "", "assemble", "sess")
	assertStatusCode(t, above, http.StatusBadRequest, "limit_above_global")

	postType(t, srv, `{"name":"notes","kind":"markdown"}`, http.StatusCreated)
	taken := typeCall(t, srv, http.MethodPost, "/api/artifact-types", `{"name":"Notes","kind":"markdown"}`, "", "assemble", "sess")
	assertStatusCode(t, taken, http.StatusConflict, "name_taken")

	missing := typeCall(t, srv, http.MethodGet, "/api/artifact-types/"+missingTypeID, "", "", "", "sess")
	assertStatusCode(t, missing, http.StatusNotFound, "not_found")
}

func TestGWTYPE09_ArtifactsUnavailable(t *testing.T) {
	var logs bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logs, nil))

	down := artifacts.New("http://127.0.0.1:1")
	srv := typeGatewayClient(t, down, log)
	for _, tc := range []struct {
		method, path, body string
	}{
		{http.MethodGet, "/api/artifact-types", ""},
		{http.MethodPost, "/api/artifact-types", `{"name":"notes","kind":"markdown"}`},
		{http.MethodGet, "/api/artifact-types/" + builtinTypeID, ""},
	} {
		resp := typeCall(t, srv, tc.method, tc.path, tc.body, "", "assemble", "sess")
		assertStatusCode(t, resp, http.StatusServiceUnavailable, "unavailable")
	}
	if !strings.Contains(logs.String(), "artifacts") {
		t.Fatalf("log %s", logs.String())
	}

	stations := typeCall(t, srv, http.MethodGet, "/api/stations", "", "", "", "sess")
	if stations.StatusCode != http.StatusOK {
		stations.Body.Close()
		t.Fatalf("stations %d", stations.StatusCode)
	}
	stations.Body.Close()
	ready, err := http.Get(srv.URL + "/readyz")
	if err != nil {
		t.Fatal(err)
	}
	ready.Body.Close()
	if ready.StatusCode != http.StatusOK {
		t.Fatalf("readyz %d", ready.StatusCode)
	}

	boom := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"error":{"code":"internal","message":"boom"}}`)
	}))
	t.Cleanup(boom.Close)
	logs.Reset()
	srv500 := typeGatewayClient(t, artifacts.New(boom.URL), log)
	resp := typeCall(t, srv500, http.MethodGet, "/api/artifact-types", "", "", "", "sess")
	assertStatusCode(t, resp, http.StatusServiceUnavailable, "unavailable")
	if !strings.Contains(logs.String(), "artifacts") {
		t.Fatalf("500 log %s", logs.String())
	}
}

func TestGWTYPE12_ExistingRoutesUnchanged(t *testing.T) {
	fake := newFakeArtifacts()
	srv := typeGateway(t, fake, nil)
	stations := typeCall(t, srv, http.MethodGet, "/api/stations", "", "", "", "sess")
	if stations.StatusCode != http.StatusOK {
		stations.Body.Close()
		t.Fatalf("stations %d", stations.StatusCode)
	}
	stations.Body.Close()
	me := typeCall(t, srv, http.MethodGet, "/api/me", "", "", "", "sess")
	if me.StatusCode != http.StatusOK {
		me.Body.Close()
		t.Fatalf("me %d", me.StatusCode)
	}
	me.Body.Close()
	ready, err := http.Get(srv.URL + "/readyz")
	if err != nil {
		t.Fatal(err)
	}
	ready.Body.Close()
	if ready.StatusCode != http.StatusOK {
		t.Fatalf("readyz %d", ready.StatusCode)
	}
}

func TestGWTYPE_CheckOrder(t *testing.T) {
	fake := newFakeArtifacts()
	srv := typeGateway(t, fake, nil)
	unauth := typeCall(t, srv, http.MethodPost, "/api/artifact-types", `not json`, "", "", "")
	assertStatusCode(t, unauth, http.StatusUnauthorized, "unauthenticated")
	noHeader := typeCall(t, srv, http.MethodPost, "/api/artifact-types", `not json`, "", "", "sess")
	assertStatusCode(t, noHeader, http.StatusForbidden, "forbidden")
	if fake.hits.Load() != 0 {
		t.Fatalf("artifacts hits %d", fake.hits.Load())
	}
}

type fakeArtifacts struct {
	mu       sync.Mutex
	types    []map[string]any
	history  map[string][]map[string]any
	hits     atomic.Int64
	lastUser string
	lastPath string
	lastBody []byte
}

func newFakeArtifacts() *fakeArtifacts {
	builtin := builtinType()
	return &fakeArtifacts{
		types:   []map[string]any{builtin},
		history: map[string][]map[string]any{builtinTypeID: {cloneType(builtin)}},
	}
}

func builtinType() map[string]any {
	return map[string]any{
		"id":        builtinTypeID,
		"name":      "markdown",
		"kind":      "markdown",
		"version":   1,
		"mediaType": "text/markdown",
		"maxBytes":  nil,
		"createdBy": nil,
		"createdAt": "2026-12-08T12:00:00Z",
	}
}

func (f *fakeArtifacts) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.hits.Add(1)
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/v1/types":
		writeJSON(w, http.StatusOK, map[string]any{"types": f.types})
	case r.Method == http.MethodPost && r.URL.Path == "/v1/types":
		f.lastUser = r.Header.Get("X-User-Id")
		raw, _ := io.ReadAll(r.Body)
		var body struct {
			Name     string `json:"name"`
			Kind     string `json:"kind"`
			MaxBytes *int   `json:"maxBytes"`
		}
		_ = json.Unmarshal(raw, &body)
		name := strings.TrimSpace(body.Name)
		if name == "" || len(name) > 64 || (body.MaxBytes != nil && *body.MaxBytes < 1) {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": map[string]string{"code": "invalid_request", "message": "invalid request"}})
			return
		}
		if body.Kind != "markdown" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": map[string]string{"code": "unsupported_kind", "message": "unsupported kind"}})
			return
		}
		if body.MaxBytes != nil && *body.MaxBytes > 10485760 {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": map[string]string{"code": "limit_above_global", "message": "limit above global"}})
			return
		}
		for _, row := range f.types {
			if strings.EqualFold(row["name"].(string), name) {
				writeJSON(w, http.StatusConflict, map[string]any{"error": map[string]string{"code": "name_taken", "message": "a type with this name already exists"}})
				return
			}
		}
		created := map[string]any{
			"id":        notesTypeID,
			"name":      name,
			"kind":      "markdown",
			"version":   1,
			"mediaType": "text/markdown",
			"maxBytes":  body.MaxBytes,
			"createdBy": f.lastUser,
			"createdAt": "2026-12-08T12:00:00Z",
		}
		f.types = append(f.types, created)
		if f.history == nil {
			f.history = map[string][]map[string]any{}
		}
		f.history[notesTypeID] = []map[string]any{cloneType(created)}
		writeJSON(w, http.StatusCreated, created)
	case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/v1/types/") && strings.HasSuffix(r.URL.Path, "/versions"):
		f.addVersion(w, r)
	case r.Method == http.MethodGet && strings.Contains(strings.TrimPrefix(r.URL.Path, "/v1/types/"), "/versions/"):
		f.getVersion(w, r)
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/types/"):
		id := strings.TrimPrefix(r.URL.Path, "/v1/types/")
		for _, row := range f.types {
			if row["id"] == id {
				writeJSON(w, http.StatusOK, row)
				return
			}
		}
		writeJSON(w, http.StatusNotFound, map[string]any{"error": map[string]string{"code": "not_found", "message": "type not found"}})
	default:
		if r.URL.Path == "/readyz" || r.URL.Path == "/healthz" {
			w.WriteHeader(http.StatusOK)
			return
		}
		http.NotFound(w, r)
	}
}

func (f *fakeArtifacts) addVersion(w http.ResponseWriter, r *http.Request) {
	f.lastUser = r.Header.Get("X-User-Id")
	f.lastPath = r.URL.Path
	raw, _ := io.ReadAll(r.Body)
	f.lastBody = append([]byte(nil), raw...)
	id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/v1/types/"), "/versions")
	if id == builtinTypeID {
		writeJSON(w, http.StatusConflict, map[string]any{"error": map[string]string{"code": "type_read_only", "message": "built-in type is read-only"}})
		return
	}
	idx := f.typeIndex(id)
	if idx < 0 {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": map[string]string{"code": "not_found", "message": "type not found"}})
		return
	}
	var body struct {
		BaseVersion *int `json:"baseVersion"`
		MaxBytes    *int `json:"maxBytes"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": map[string]string{"code": "invalid_request", "message": "invalid request"}})
		return
	}
	if body.MaxBytes != nil && *body.MaxBytes > 10485760 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": map[string]string{"code": "limit_above_global", "message": "limit above global"}})
		return
	}
	current := f.types[idx]
	curVer := 0
	switch v := current["version"].(type) {
	case int:
		curVer = v
	case float64:
		curVer = int(v)
	}
	if body.BaseVersion != nil && *body.BaseVersion != curVer {
		writeJSON(w, http.StatusConflict, map[string]any{"error": map[string]string{"code": "version_conflict", "message": "base version does not match"}})
		return
	}
	next := cloneType(current)
	next["version"] = curVer + 1
	if body.MaxBytes != nil {
		next["maxBytes"] = *body.MaxBytes
	} else if rawHasNull(raw, "maxBytes") {
		next["maxBytes"] = nil
	}
	next["createdBy"] = f.lastUser
	f.types[idx] = next
	if f.history == nil {
		f.history = map[string][]map[string]any{}
	}
	f.history[id] = append(f.history[id], cloneType(next))
	writeJSON(w, http.StatusCreated, next)
}

func (f *fakeArtifacts) getVersion(w http.ResponseWriter, r *http.Request) {
	f.lastPath = r.URL.Path
	rest := strings.TrimPrefix(r.URL.Path, "/v1/types/")
	id, ver, _ := strings.Cut(rest, "/versions/")
	n, err := strconv.Atoi(ver)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": map[string]string{"code": "invalid_request", "message": "invalid request"}})
		return
	}
	rows := f.history[id]
	if n < 1 || n > len(rows) {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": map[string]string{"code": "not_found", "message": "type not found"}})
		return
	}
	writeJSON(w, http.StatusOK, rows[n-1])
}

func (f *fakeArtifacts) typeIndex(id string) int {
	for i, row := range f.types {
		if row["id"] == id {
			return i
		}
	}
	return -1
}

func cloneType(row map[string]any) map[string]any {
	out := make(map[string]any, len(row))
	for k, v := range row {
		out[k] = v
	}
	return out
}

func rawHasNull(raw []byte, key string) bool {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return false
	}
	v, ok := fields[key]
	return ok && string(bytes.TrimSpace(v)) == "null"
}

func typeGateway(t *testing.T, fake *fakeArtifacts, log *slog.Logger) *httptest.Server {
	t.Helper()
	up := httptest.NewServer(fake)
	t.Cleanup(up.Close)
	return typeGatewayClient(t, artifacts.New(up.URL), log)
}

func typeGatewayClient(t *testing.T, client *artifacts.Client, log *slog.Logger) *httptest.Server {
	t.Helper()
	users := keyAccounts()
	users.user = accounts.User{ID: "user-ada", Email: "ada@example.com", DisplayName: "Ada", CreatedAt: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)}
	users.bySession = map[string]accounts.User{"sess": users.user}
	h := httpapi.New(&fakeOIDC{}, users, &fakeStations{}, &fakeBoard{}, auth.Cookies{
		SessionName: "assemble_session",
		TxnName:     "assemble_oidc",
		Secret:      []byte("0123456789abcdef0123456789abcdef"),
		Secure:      false,
	}, nil, log).WithArtifacts(client)
	srv := httptest.NewServer(httpapi.Router(h))
	t.Cleanup(srv.Close)
	return srv
}

func typeCall(t *testing.T, srv *httptest.Server, method, path, body, auth, csrf, cookie string) *http.Response {
	t.Helper()
	return keyCall(t, srv, method, path, body, auth, csrf, cookie)
}

func getTypes(t *testing.T, srv *httptest.Server, want int) []map[string]any {
	t.Helper()
	resp := typeCall(t, srv, http.MethodGet, "/api/artifact-types", "", "", "", "sess")
	body := readJSON(t, resp, want)
	raw, _ := body["types"].([]any)
	out := make([]map[string]any, 0, len(raw))
	for _, row := range raw {
		out = append(out, row.(map[string]any))
	}
	return out
}

func postType(t *testing.T, srv *httptest.Server, body string, want int) map[string]any {
	t.Helper()
	resp := typeCall(t, srv, http.MethodPost, "/api/artifact-types", body, "", "assemble", "sess")
	return readJSON(t, resp, want)
}

func getType(t *testing.T, srv *httptest.Server, id string, want int) map[string]any {
	t.Helper()
	resp := typeCall(t, srv, http.MethodGet, "/api/artifact-types/"+id, "", "", "", "sess")
	return readJSON(t, resp, want)
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func assertEightTypeFields(t *testing.T, row map[string]any) {
	t.Helper()
	for _, key := range []string{"id", "name", "kind", "version", "mediaType", "maxBytes", "createdBy", "createdAt"} {
		if _, ok := row[key]; !ok {
			t.Fatalf("missing %s in %#v", key, row)
		}
	}
}

func assertStatusCode(t *testing.T, resp *http.Response, status int, code string) {
	t.Helper()
	if resp.StatusCode != status {
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		t.Fatalf("status %d want %d body %s", resp.StatusCode, status, raw)
	}
	assertErrorCode(t, resp, code)
}
