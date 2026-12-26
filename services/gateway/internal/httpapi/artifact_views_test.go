package httpapi_test

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/gateway/internal/artifacts" // pragma: allowlist secret
)

const (
	viewArtifactID = "dddddddd-dddd-4ddd-8ddd-dddddddddddd"
	renderedCSP    = "sandbox; default-src 'none'; img-src data:; style-src 'unsafe-inline'; font-src data:; form-action 'none'; base-uri 'none'; frame-ancestors 'self'"
	viewHTML       = "<!DOCTYPE html><html><body><h1>Spec</h1></body></html>"
	viewText       = "Spec\n"
)

func TestGWVIEW01_ReadRendered(t *testing.T) {
	fake := newFakeViews()
	srv := viewGateway(t, fake, nil)
	cookie := docCall(t, srv, http.MethodGet, viewPath("rendered"), "", "", "", "sess")
	assertViewBody(t, cookie, http.StatusOK, viewHTML)
	key := docCall(t, srv, http.MethodGet, viewPath("rendered"), "", bearer(apiKeySecret), "", "")
	assertViewBody(t, key, http.StatusOK, viewHTML)
	if fake.hits.Load() != 2 {
		t.Fatalf("hits %d", fake.hits.Load())
	}
}

func TestGWVIEW02_RenderedHeaders(t *testing.T) {
	fake := newFakeViews()
	srv := viewGateway(t, fake, nil)
	resp := docCall(t, srv, http.MethodGet, viewPath("rendered"), "", "", "", "sess")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	assertRenderedHeaders(t, resp.Header)
}

func TestGWVIEW03_RenderedHeadersOverrideUpstream(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.Header().Set("Content-Security-Policy", "default-src *")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, viewHTML)
	}))
	t.Cleanup(up.Close)
	srv := docGatewayClient(t, artifacts.New(up.URL), defaultDocLimit, nil)
	resp := docCall(t, srv, http.MethodGet, viewPath("rendered"), "", "", "", "sess")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	assertRenderedHeaders(t, resp.Header)
	raw, _ := io.ReadAll(resp.Body)
	if string(raw) != viewHTML {
		t.Fatalf("body %q", raw)
	}

	omitted := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, viewHTML)
	}))
	t.Cleanup(omitted.Close)
	srv = docGatewayClient(t, artifacts.New(omitted.URL), defaultDocLimit, nil)
	resp = docCall(t, srv, http.MethodGet, viewPath("rendered"), "", "", "", "sess")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("omitted status %d", resp.StatusCode)
	}
	assertRenderedHeaders(t, resp.Header)
}

func TestGWVIEW04_ReadText(t *testing.T) {
	fake := newFakeViews()
	srv := viewGateway(t, fake, nil)
	cookie := docCall(t, srv, http.MethodGet, viewPath("text"), "", "", "", "sess")
	assertViewBody(t, cookie, http.StatusOK, viewText)
	key := docCall(t, srv, http.MethodGet, viewPath("text"), "", bearer(apiKeySecret), "", "")
	assertViewBody(t, key, http.StatusOK, viewText)
}

func TestGWVIEW05_TextHeadersOverrideUpstream(t *testing.T) {
	fake := newFakeViews()
	srv := viewGateway(t, fake, nil)
	resp := docCall(t, srv, http.MethodGet, viewPath("text"), "", "", "", "sess")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	assertTextHeaders(t, resp.Header)

	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("X-Content-Type-Options", "wrong")
		w.Header().Set("Referrer-Policy", "origin")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, viewText)
	}))
	t.Cleanup(up.Close)
	srv = docGatewayClient(t, artifacts.New(up.URL), defaultDocLimit, nil)
	resp = docCall(t, srv, http.MethodGet, viewPath("text"), "", "", "", "sess")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("override status %d", resp.StatusCode)
	}
	assertTextHeaders(t, resp.Header)
}

func TestGWVIEW06_SignInRequired(t *testing.T) {
	fake := newFakeViews()
	srv := viewGateway(t, fake, nil)
	for _, path := range []string{viewPath("rendered"), viewPath("text"), "/api/artifacts/" + viewArtifactID + "/versions/one/rendered"} {
		resp := docCall(t, srv, http.MethodGet, path, "", "", "", "")
		assertJSONErrorOnly(t, resp, http.StatusUnauthorized, "unauthenticated")
	}
	if fake.hits.Load() != 0 {
		t.Fatalf("artifacts hits %d", fake.hits.Load())
	}
}

func TestGWVIEW07_PassThroughErrors(t *testing.T) {
	fake := newFakeViews()
	srv := viewGateway(t, fake, nil)

	badVer := docCall(t, srv, http.MethodGet, "/api/artifacts/"+viewArtifactID+"/versions/one/rendered", "", "", "", "sess")
	assertJSONErrorOnly(t, badVer, http.StatusBadRequest, "invalid_request")
	badText := docCall(t, srv, http.MethodGet, "/api/artifacts/"+viewArtifactID+"/versions/one/text", "", "", "", "sess")
	assertJSONErrorOnly(t, badText, http.StatusBadRequest, "invalid_request")

	for _, path := range []string{
		"/api/artifacts/" + viewArtifactID + "/versions/2/rendered",
		"/api/artifacts/" + viewArtifactID + "/versions/0/rendered",
		"/api/artifacts/" + viewArtifactID + "/versions/0/text",
		"/api/artifacts/not-a-uuid/versions/1/rendered",
		"/api/artifacts/00000000-0000-4000-8000-000000000099/versions/1/text",
	} {
		resp := docCall(t, srv, http.MethodGet, path, "", "", "", "sess")
		assertExactJSONError(t, resp, http.StatusNotFound, "not_found", "not found")
	}

	fake.nextStatus = http.StatusServiceUnavailable
	fake.nextCode = "storage_unavailable"
	fake.nextMessage = "storage unavailable"
	stored := docCall(t, srv, http.MethodGet, viewPath("rendered"), "", "", "", "sess")
	assertExactJSONError(t, stored, http.StatusServiceUnavailable, "storage_unavailable", "storage unavailable")

	fake.nextStatus = http.StatusBadRequest
	fake.nextCode = "invalid_request"
	fake.nextMessage = "invalid request"
	passed := docCall(t, srv, http.MethodGet, viewPath("text"), "", "", "", "sess")
	assertExactJSONError(t, passed, http.StatusBadRequest, "invalid_request", "invalid request")
}

func TestGWVIEW08_ArtifactsUnavailable(t *testing.T) {
	var logs bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logs, nil))
	secret := "do-not-log-this-html"

	down := artifacts.New("http://127.0.0.1:1")
	srv := docGatewayClient(t, down, defaultDocLimit, log)
	resp := docCall(t, srv, http.MethodGet, viewPath("rendered"), "", "", "", "sess")
	assertJSONErrorOnly(t, resp, http.StatusServiceUnavailable, "unavailable")
	if !strings.Contains(logs.String(), "artifacts") {
		t.Fatalf("log %s", logs.String())
	}

	boom := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, secret)
	}))
	t.Cleanup(boom.Close)
	logs.Reset()
	srv500 := docGatewayClient(t, artifacts.New(boom.URL), defaultDocLimit, log)
	resp = docCall(t, srv500, http.MethodGet, viewPath("text"), "", "", "", "sess")
	assertJSONErrorOnly(t, resp, http.StatusServiceUnavailable, "unavailable")
	if strings.Contains(logs.String(), secret) {
		t.Fatalf("logged content %s", logs.String())
	}

	other503 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = io.WriteString(w, `{"error":{"code":"unavailable","message":"try later"}}`)
	}))
	t.Cleanup(other503.Close)
	srv503 := docGatewayClient(t, artifacts.New(other503.URL), defaultDocLimit, log)
	resp = docCall(t, srv503, http.MethodGet, viewPath("rendered"), "", "", "", "sess")
	assertJSONErrorOnly(t, resp, http.StatusServiceUnavailable, "unavailable")

	slow := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		time.Sleep(200 * time.Millisecond)
	}))
	t.Cleanup(slow.Close)
	timed := artifacts.NewWithClient(slow.URL, &http.Client{Timeout: 20 * time.Millisecond})
	srvTO := docGatewayClient(t, timed, defaultDocLimit, log)
	resp = docCall(t, srvTO, http.MethodGet, viewPath("text"), "", "", "", "sess")
	assertJSONErrorOnly(t, resp, http.StatusServiceUnavailable, "unavailable")
}

func TestGWVIEW09_ErrorsAreJSONOnly(t *testing.T) {
	htmlErr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, viewHTML)
	}))
	t.Cleanup(htmlErr.Close)
	srv := docGatewayClient(t, artifacts.New(htmlErr.URL), defaultDocLimit, nil)
	resp := docCall(t, srv, http.MethodGet, viewPath("rendered"), "", "", "", "sess")
	assertJSONErrorOnly(t, resp, http.StatusNotFound, "internal")

	textErr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, viewText)
	}))
	t.Cleanup(textErr.Close)
	srv = docGatewayClient(t, artifacts.New(textErr.URL), defaultDocLimit, nil)
	resp = docCall(t, srv, http.MethodGet, viewPath("text"), "", "", "", "sess")
	assertJSONErrorOnly(t, resp, http.StatusBadRequest, "internal")
}

func TestGWVIEW10_ExistingRoutesUnchanged(t *testing.T) {
	docs := newFakeDocs(defaultDocLimit)
	types := newFakeArtifacts()
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/v1/types") {
			types.ServeHTTP(w, r)
			return
		}
		docs.ServeHTTP(w, r)
	}))
	t.Cleanup(up.Close)
	srv := docGatewayClient(t, artifacts.New(up.URL), defaultDocLimit, nil)

	created := postDoc(t, srv, `{"content":"hello"}`, http.StatusCreated)
	id := created["id"].(string)
	got := getDoc(t, srv, "/api/artifacts/"+id+"/versions/1", http.StatusOK)
	assertSameVersion(t, got, created)

	raw := docCall(t, srv, http.MethodGet, "/api/artifacts/"+id+"/versions/1/raw", "", "", "", "sess")
	defer raw.Body.Close()
	if raw.StatusCode != http.StatusOK || raw.Header.Get("Content-Type") != "text/markdown; charset=utf-8" {
		t.Fatalf("raw %d %q", raw.StatusCode, raw.Header.Get("Content-Type"))
	}

	listed := docCall(t, srv, http.MethodGet, "/api/artifact-types", "", "", "", "sess")
	if listed.StatusCode != http.StatusOK {
		rawBody, _ := io.ReadAll(listed.Body)
		listed.Body.Close()
		t.Fatalf("types %d %s", listed.StatusCode, rawBody)
	}
	listed.Body.Close()

	item := docCall(t, srv, http.MethodPost, "/api/items/eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee/artifacts", `{"content":"board"}`, "", "assemble", "sess")
	if item.StatusCode != http.StatusCreated {
		rawBody, _ := io.ReadAll(item.Body)
		item.Body.Close()
		t.Fatalf("board artifact %d %s", item.StatusCode, rawBody)
	}
	item.Body.Close()

	ready, err := http.Get(srv.URL + "/readyz")
	if err != nil {
		t.Fatal(err)
	}
	defer ready.Body.Close()
	if ready.StatusCode != http.StatusOK {
		t.Fatalf("readyz %d", ready.StatusCode)
	}
}

type fakeViews struct {
	mu          sync.Mutex
	hits        atomic.Int64
	nextStatus  int
	nextCode    string
	nextMessage string
}

func newFakeViews() *fakeViews {
	return &fakeViews{}
}

func (f *fakeViews) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.hits.Add(1)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.nextStatus != 0 {
		status, code, message := f.nextStatus, f.nextCode, f.nextMessage
		f.nextStatus, f.nextCode, f.nextMessage = 0, "", ""
		writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
		return
	}
	if r.Method != http.MethodGet || !strings.HasPrefix(r.URL.Path, "/v1/artifacts/") {
		http.NotFound(w, r)
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, "/v1/artifacts/")
	id, tail, ok := strings.Cut(rest, "/versions/")
	if !ok {
		http.NotFound(w, r)
		return
	}
	kind := ""
	version := tail
	switch {
	case strings.HasSuffix(tail, "/rendered"):
		kind = "rendered"
		version = strings.TrimSuffix(tail, "/rendered")
	case strings.HasSuffix(tail, "/text"):
		kind = "text"
		version = strings.TrimSuffix(tail, "/text")
	}
	if kind == "" || id != viewArtifactID || version != "1" {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": map[string]string{"code": "not_found", "message": "not found"}})
		return
	}
	if kind == "rendered" {
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, viewHTML)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, viewText)
}

func viewGateway(t *testing.T, fake *fakeViews, log *slog.Logger) *httptest.Server {
	t.Helper()
	up := httptest.NewServer(fake)
	t.Cleanup(up.Close)
	return docGatewayClient(t, artifacts.New(up.URL), defaultDocLimit, log)
}

func viewPath(kind string) string {
	return "/api/artifacts/" + viewArtifactID + "/versions/1/" + kind
}

func assertViewBody(t *testing.T, resp *http.Response, status int, want string) {
	t.Helper()
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != status {
		t.Fatalf("status %d want %d body %s", resp.StatusCode, status, raw)
	}
	if string(raw) != want {
		t.Fatalf("body %q want %q", raw, want)
	}
}

func assertRenderedHeaders(t *testing.T, h http.Header) {
	t.Helper()
	if h.Get("Content-Type") != "text/html; charset=utf-8" {
		t.Fatalf("content-type %q", h.Get("Content-Type"))
	}
	csp := h.Get("Content-Security-Policy")
	if csp != renderedCSP {
		t.Fatalf("csp %q", csp)
	}
	if strings.Contains(csp, "allow-scripts") || strings.Contains(csp, "allow-same-origin") {
		t.Fatalf("unsafe csp %q", csp)
	}
	if h.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("nosniff %q", h.Get("X-Content-Type-Options"))
	}
	if h.Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("referrer %q", h.Get("Referrer-Policy"))
	}
}

func assertTextHeaders(t *testing.T, h http.Header) {
	t.Helper()
	if h.Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Fatalf("content-type %q", h.Get("Content-Type"))
	}
	if h.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("nosniff %q", h.Get("X-Content-Type-Options"))
	}
	if h.Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("referrer %q", h.Get("Referrer-Policy"))
	}
}

func assertJSONErrorOnly(t *testing.T, resp *http.Response, status int, code string) {
	t.Helper()
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != status {
		t.Fatalf("status %d want %d body %s", resp.StatusCode, status, raw)
	}
	if strings.Contains(string(raw), "<!DOCTYPE") || strings.Contains(string(raw), viewHTML) || strings.Contains(string(raw), viewText) {
		t.Fatalf("non-json body %s", raw)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "application/json") {
		t.Fatalf("content-type %q body %s", ct, raw)
	}
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("json %v body %s", err, raw)
	}
	if body.Error.Code != code {
		t.Fatalf("code %q want %q", body.Error.Code, code)
	}
}

func assertExactJSONError(t *testing.T, resp *http.Response, status int, code, message string) {
	t.Helper()
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != status {
		t.Fatalf("status %d want %d body %s", resp.StatusCode, status, raw)
	}
	if strings.Contains(string(raw), "<") {
		t.Fatalf("non-json body %s", raw)
	}
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("json %v body %s", err, raw)
	}
	if body.Error.Code != code || body.Error.Message != message {
		t.Fatalf("error %+v", body.Error)
	}
}
