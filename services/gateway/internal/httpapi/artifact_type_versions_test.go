package httpapi_test

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Izmno/assemble/services/gateway/internal/artifacts" // pragma: allowlist secret
)

func TestGWTVER01_AddVersion(t *testing.T) {
	fake := newFakeArtifacts()
	srv := typeGateway(t, fake, nil)
	created := postType(t, srv, `{"name":"notes","kind":"markdown","maxBytes":100}`, http.StatusCreated)
	id := created["id"].(string)

	plain := postTypeVersion(t, srv, id, `{}`, http.StatusCreated)
	if plain["id"] != id || plain["version"] != 2.0 || plain["createdBy"] != "user-ada" {
		t.Fatalf("plain %#v", plain)
	}
	assertEightTypeFields(t, plain)
	if fake.lastPath != "/v1/types/"+id+"/versions" {
		t.Fatalf("path %q", fake.lastPath)
	}

	based := postTypeVersion(t, srv, id, `{"baseVersion":2,"maxBytes":50}`, http.StatusCreated)
	if based["version"] != 3.0 || based["maxBytes"] != 50.0 || based["createdBy"] != "user-ada" {
		t.Fatalf("based %#v", based)
	}

	keyed := typeCall(t, srv, http.MethodPost, "/api/artifact-types/"+id+"/versions", `{"baseVersion":3}`, bearer(apiKeySecret), "", "")
	other := readJSON(t, keyed, http.StatusCreated)
	if other["version"] != 4.0 || other["createdBy"] != apiOwner {
		t.Fatalf("other user %#v", other)
	}
}

func TestGWTVER02_ReadVersion(t *testing.T) {
	fake := newFakeArtifacts()
	srv := typeGateway(t, fake, nil)
	builtin := getTypeVersion(t, srv, builtinTypeID, "1", http.StatusOK)
	if builtin["id"] != builtinTypeID || builtin["name"] != "markdown" || builtin["version"] != 1.0 || builtin["createdBy"] != nil {
		t.Fatalf("builtin %#v", builtin)
	}
	assertEightTypeFields(t, builtin)

	created := postType(t, srv, `{"name":"notes","kind":"markdown","maxBytes":9}`, http.StatusCreated)
	id := created["id"].(string)
	next := postTypeVersion(t, srv, id, `{"maxBytes":3}`, http.StatusCreated)
	first := getTypeVersion(t, srv, id, "1", http.StatusOK)
	if first["version"] != 1.0 || first["maxBytes"] != 9.0 {
		t.Fatalf("first %#v", first)
	}
	got := getTypeVersion(t, srv, id, "2", http.StatusOK)
	if got["version"] != next["version"] || got["maxBytes"] != 3.0 {
		t.Fatalf("got %#v", got)
	}
	if fake.lastPath != "/v1/types/"+id+"/versions/2" {
		t.Fatalf("path %q", fake.lastPath)
	}
}

func TestGWTVER03_SignInRequired(t *testing.T) {
	fake := newFakeArtifacts()
	srv := typeGateway(t, fake, nil)
	for _, tc := range []struct {
		method, path, body string
	}{
		{http.MethodPost, "/api/artifact-types/" + notesTypeID + "/versions", `{}`},
		{http.MethodGet, "/api/artifact-types/" + builtinTypeID + "/versions/1", ""},
		{http.MethodGet, "/api/artifact-types/" + builtinTypeID + "/versions/one", ""},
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

func TestGWTVER04_CookiePOSTRequiresHeader(t *testing.T) {
	fake := newFakeArtifacts()
	srv := typeGateway(t, fake, nil)
	created := postType(t, srv, `{"name":"notes","kind":"markdown"}`, http.StatusCreated)
	id := created["id"].(string)
	hits := fake.hits.Load()
	resp := typeCall(t, srv, http.MethodPost, "/api/artifact-types/"+id+"/versions", `{}`, "", "", "sess")
	if resp.StatusCode != http.StatusForbidden {
		resp.Body.Close()
		t.Fatalf("status %d", resp.StatusCode)
	}
	assertErrorCode(t, resp, "forbidden")
	if fake.hits.Load() != hits {
		t.Fatalf("artifacts hits %d", fake.hits.Load())
	}
	got := getType(t, srv, id, http.StatusOK)
	if got["version"] != 1.0 {
		t.Fatalf("stored %#v", got)
	}
}

func TestGWTVER04_APIKeyPOSTWithoutHeader(t *testing.T) {
	fake := newFakeArtifacts()
	srv := typeGateway(t, fake, nil)
	created := postType(t, srv, `{"name":"notes","kind":"markdown"}`, http.StatusCreated)
	id := created["id"].(string)
	resp := typeCall(t, srv, http.MethodPost, "/api/artifact-types/"+id+"/versions", `{}`, bearer(apiKeySecret), "", "")
	next := readJSON(t, resp, http.StatusCreated)
	if next["version"] != 2.0 || next["createdBy"] != apiOwner {
		t.Fatalf("created %#v", next)
	}
}

func TestGWTVER05_CallerIsSignedInUser(t *testing.T) {
	fake := newFakeArtifacts()
	srv := typeGateway(t, fake, nil)
	created := postType(t, srv, `{"name":"notes","kind":"markdown"}`, http.StatusCreated)
	id := created["id"].(string)

	req, err := http.NewRequest(http.MethodPost, srv.URL+"/api/artifact-types/"+id+"/versions", strings.NewReader(`{}`))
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
	cookie := readJSON(t, resp, http.StatusCreated)
	if cookie["createdBy"] != "user-ada" || fake.lastUser != "user-ada" {
		t.Fatalf("cookie %#v user %q", cookie, fake.lastUser)
	}

	keyReq, err := http.NewRequest(http.MethodPost, srv.URL+"/api/artifact-types/"+id+"/versions", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	keyReq.Header.Set("Content-Type", "application/json")
	keyReq.Header.Set("Authorization", bearer(apiKeySecret))
	keyReq.Header.Set("X-User-Id", "someone-else")
	keyResp, err := http.DefaultClient.Do(keyReq)
	if err != nil {
		t.Fatal(err)
	}
	keyed := readJSON(t, keyResp, http.StatusCreated)
	if keyed["createdBy"] != apiOwner || fake.lastUser != apiOwner {
		t.Fatalf("key %#v user %q", keyed, fake.lastUser)
	}
}

func TestGWTVER06_BodyCheck(t *testing.T) {
	fake := newFakeArtifacts()
	srv := typeGateway(t, fake, nil)
	created := postType(t, srv, `{"name":"notes","kind":"markdown"}`, http.StatusCreated)
	id := created["id"].(string)
	hits := fake.hits.Load()
	bodies := []string{
		``,
		`not json`,
		`null`,
		`[]`,
		`{"userId":"x"}`,
		`{"baseVersion":1,"extra":true}`,
		`{"maxBytes":10}{"maxBytes":11}`,
	}
	for _, body := range bodies {
		resp := typeCall(t, srv, http.MethodPost, "/api/artifact-types/"+id+"/versions", body, "", "assemble", "sess")
		if resp.StatusCode != http.StatusBadRequest {
			resp.Body.Close()
			t.Fatalf("body %s status %d", body, resp.StatusCode)
		}
		assertErrorCode(t, resp, "invalid_request")
	}
	over := `{"maxBytes":1` + strings.Repeat(" ", (1<<20)+8) + `}`
	resp := typeCall(t, srv, http.MethodPost, "/api/artifact-types/"+id+"/versions", over, "", "assemble", "sess")
	if resp.StatusCode != http.StatusBadRequest {
		resp.Body.Close()
		t.Fatalf("oversize %d", resp.StatusCode)
	}
	assertErrorCode(t, resp, "invalid_request")
	if fake.hits.Load() != hits {
		t.Fatalf("artifacts hits %d", fake.hits.Load())
	}
}

func TestGWTVER06_CheckOrder(t *testing.T) {
	fake := newFakeArtifacts()
	srv := typeGateway(t, fake, nil)
	unauth := typeCall(t, srv, http.MethodPost, "/api/artifact-types/"+notesTypeID+"/versions", `not json`, "", "", "")
	assertStatusCode(t, unauth, http.StatusUnauthorized, "unauthenticated")
	noHeader := typeCall(t, srv, http.MethodPost, "/api/artifact-types/"+notesTypeID+"/versions", `not json`, "", "", "sess")
	assertStatusCode(t, noHeader, http.StatusForbidden, "forbidden")
	if fake.hits.Load() != 0 {
		t.Fatalf("artifacts hits %d", fake.hits.Load())
	}
}

func TestGWTVER07_PassThroughErrors(t *testing.T) {
	fake := newFakeArtifacts()
	srv := typeGateway(t, fake, nil)
	created := postType(t, srv, `{"name":"notes","kind":"markdown"}`, http.StatusCreated)
	id := created["id"].(string)

	above := typeCall(t, srv, http.MethodPost, "/api/artifact-types/"+id+"/versions", `{"maxBytes":10485761}`, "", "assemble", "sess")
	assertExactTypeError(t, above, http.StatusBadRequest, "limit_above_global", "limit above global")

	missing := typeCall(t, srv, http.MethodPost, "/api/artifact-types/"+missingTypeID+"/versions", `{}`, "", "assemble", "sess")
	assertExactTypeError(t, missing, http.StatusNotFound, "not_found", "type not found")

	zero := typeCall(t, srv, http.MethodGet, "/api/artifact-types/"+id+"/versions/0", "", "", "", "sess")
	assertExactTypeError(t, zero, http.StatusNotFound, "not_found", "type not found")

	unknown := typeCall(t, srv, http.MethodGet, "/api/artifact-types/"+id+"/versions/9", "", "", "", "sess")
	assertExactTypeError(t, unknown, http.StatusNotFound, "not_found", "type not found")

	builtin := typeCall(t, srv, http.MethodPost, "/api/artifact-types/"+builtinTypeID+"/versions", `{}`, "", "assemble", "sess")
	assertExactTypeError(t, builtin, http.StatusConflict, "type_read_only", "built-in type is read-only")

	postTypeVersion(t, srv, id, `{"baseVersion":1}`, http.StatusCreated)
	conflict := typeCall(t, srv, http.MethodPost, "/api/artifact-types/"+id+"/versions", `{"baseVersion":1}`, "", "assemble", "sess")
	assertExactTypeError(t, conflict, http.StatusConflict, "version_conflict", "base version does not match")

	badVer := typeCall(t, srv, http.MethodGet, "/api/artifact-types/"+id+"/versions/one", "", "", "", "sess")
	assertStatusCode(t, badVer, http.StatusBadRequest, "invalid_request")
}

func TestGWTVER08_ArtifactsUnavailable(t *testing.T) {
	var logs bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logs, nil))

	down := artifacts.New("http://127.0.0.1:1")
	srv := typeGatewayClient(t, down, log)
	for _, tc := range []struct {
		method, path, body string
	}{
		{http.MethodPost, "/api/artifact-types/" + notesTypeID + "/versions", `{}`},
		{http.MethodGet, "/api/artifact-types/" + builtinTypeID + "/versions/1", ""},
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

	boom := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"error":{"code":"internal","message":"boom"}}`)
	}))
	t.Cleanup(boom.Close)
	logs.Reset()
	srv500 := typeGatewayClient(t, artifacts.New(boom.URL), log)
	resp := typeCall(t, srv500, http.MethodGet, "/api/artifact-types/"+builtinTypeID+"/versions/1", "", "", "", "sess")
	assertStatusCode(t, resp, http.StatusServiceUnavailable, "unavailable")
	if !strings.Contains(logs.String(), "artifacts") {
		t.Fatalf("500 log %s", logs.String())
	}
	post := typeCall(t, srv500, http.MethodPost, "/api/artifact-types/"+notesTypeID+"/versions", `{}`, "", "assemble", "sess")
	assertStatusCode(t, post, http.StatusServiceUnavailable, "unavailable")
}

func TestGWTVER09_ExistingRoutesUnchanged(t *testing.T) {
	fake := newFakeArtifacts()
	srv := typeGateway(t, fake, nil)
	listed := getTypes(t, srv, http.StatusOK)
	if len(listed) != 1 || listed[0]["name"] != "markdown" {
		t.Fatalf("list %#v", listed)
	}
	created := postType(t, srv, `{"name":"notes","kind":"markdown"}`, http.StatusCreated)
	got := getType(t, srv, created["id"].(string), http.StatusOK)
	if got["id"] != created["id"] {
		t.Fatalf("get %#v", got)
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
}

func postTypeVersion(t *testing.T, srv *httptest.Server, id, body string, want int) map[string]any {
	t.Helper()
	resp := typeCall(t, srv, http.MethodPost, "/api/artifact-types/"+id+"/versions", body, "", "assemble", "sess")
	return readJSON(t, resp, want)
}

func getTypeVersion(t *testing.T, srv *httptest.Server, id, version string, want int) map[string]any {
	t.Helper()
	resp := typeCall(t, srv, http.MethodGet, "/api/artifact-types/"+id+"/versions/"+version, "", "", "", "sess")
	return readJSON(t, resp, want)
}

func assertExactTypeError(t *testing.T, resp *http.Response, status int, code, message string) {
	t.Helper()
	if resp.StatusCode != status {
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		t.Fatalf("status %d want %d body %s", resp.StatusCode, status, raw)
	}
	body := readJSON(t, resp, status)
	errBody, _ := body["error"].(map[string]any)
	if errBody["code"] != code || errBody["message"] != message {
		t.Fatalf("error %#v", body)
	}
}
