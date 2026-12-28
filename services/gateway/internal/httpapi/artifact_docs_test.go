package httpapi_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Izmno/assemble/services/gateway/internal/accounts"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/artifacts" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/auth"      // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/httpapi"   // pragma: allowlist secret
)

const (
	docArtifactID   = "dddddddd-dddd-4ddd-8ddd-dddddddddddd"
	docTypeID       = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	defaultDocLimit = 10485760
)

func TestGWDOC01_AddArtifact(t *testing.T) {
	fake := newFakeDocs(defaultDocLimit)
	srv := docGateway(t, fake, defaultDocLimit, nil)
	created := postDoc(t, srv, `{"content":"# Spec\n"}`, http.StatusCreated)
	if created["version"] != 1.0 || created["mediaType"] != "text/markdown" || created["sizeBytes"] != 7.0 || created["createdBy"] != "user-ada" {
		t.Fatalf("created %#v", created)
	}
	sum := sha256.Sum256([]byte("# Spec\n"))
	if created["sha256"] != hex.EncodeToString(sum[:]) {
		t.Fatalf("sha256 %#v", created["sha256"])
	}
	assertNineVersionFields(t, created)
}

func TestGWDOC02_ReadVersionFacts(t *testing.T) {
	fake := newFakeDocs(defaultDocLimit)
	srv := docGateway(t, fake, defaultDocLimit, nil)
	created := postDoc(t, srv, `{"content":"hello"}`, http.StatusCreated)
	id := created["id"].(string)
	got := getDoc(t, srv, "/api/artifacts/"+id+"/versions/1", http.StatusOK)
	assertSameVersion(t, got, created)
}

func TestGWDOC03_ReadRawBytes(t *testing.T) {
	fake := newFakeDocs(defaultDocLimit)
	srv := docGateway(t, fake, defaultDocLimit, nil)
	content := strings.Repeat("a", defaultDocLimit)
	created := postDocBytes(t, srv, jsonContentBody(content), http.StatusCreated)
	if created["sizeBytes"] != float64(defaultDocLimit) {
		t.Fatalf("size %#v", created["sizeBytes"])
	}
	id := created["id"].(string)
	resp := docCall(t, srv, http.MethodGet, "/api/artifacts/"+id+"/versions/1/raw", "", "", "", "sess")
	raw, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	if len(raw) != defaultDocLimit || string(raw) != content {
		t.Fatalf("raw len %d", len(raw))
	}
}

func TestGWDOC04_RawHeaders(t *testing.T) {
	fake := newFakeDocs(defaultDocLimit)
	srv := docGateway(t, fake, defaultDocLimit, nil)
	created := postDoc(t, srv, `{"content":"hello"}`, http.StatusCreated)
	resp := docCall(t, srv, http.MethodGet, "/api/artifacts/"+created["id"].(string)+"/versions/1/raw", "", "", "", "sess")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	if resp.Header.Get("Content-Type") != "text/markdown; charset=utf-8" {
		t.Fatalf("content-type %q", resp.Header.Get("Content-Type"))
	}
	if resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("nosniff %q", resp.Header.Get("X-Content-Type-Options"))
	}
	if resp.Header.Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("referrer %q", resp.Header.Get("Referrer-Policy"))
	}
	if resp.Header.Get("Content-Disposition") != "inline" {
		t.Fatalf("disposition %q", resp.Header.Get("Content-Disposition"))
	}
}

func TestGWDOC05_SignInRequired(t *testing.T) {
	fake := newFakeDocs(defaultDocLimit)
	srv := docGateway(t, fake, defaultDocLimit, nil)
	for _, tc := range []struct {
		method, path, body string
	}{
		{http.MethodPost, "/api/artifacts", `{"content":"hello"}`},
		{http.MethodGet, "/api/artifacts/" + docArtifactID + "/versions/1", ""},
		{http.MethodGet, "/api/artifacts/" + docArtifactID + "/versions/1/raw", ""},
		{http.MethodGet, "/api/artifacts/" + docArtifactID + "/versions/one", ""},
	} {
		resp := docCall(t, srv, tc.method, tc.path, tc.body, "", "assemble", "")
		assertStatusCode(t, resp, http.StatusUnauthorized, "unauthenticated")
	}
	if fake.hits.Load() != 0 {
		t.Fatalf("artifacts hits %d", fake.hits.Load())
	}
}

func TestGWDOC06_CookiePOSTRequiresHeader(t *testing.T) {
	fake := newFakeDocs(defaultDocLimit)
	srv := docGateway(t, fake, defaultDocLimit, nil)
	resp := docCall(t, srv, http.MethodPost, "/api/artifacts", `{"content":"hello"}`, "", "", "sess")
	assertStatusCode(t, resp, http.StatusForbidden, "forbidden")
	if fake.hits.Load() != 0 {
		t.Fatalf("artifacts hits %d", fake.hits.Load())
	}
}

func TestGWDOC06_APIKeyPOSTWithoutHeader(t *testing.T) {
	fake := newFakeDocs(defaultDocLimit)
	srv := docGateway(t, fake, defaultDocLimit, nil)
	resp := docCall(t, srv, http.MethodPost, "/api/artifacts", `{"content":"hello"}`, bearer(apiKeySecret), "", "")
	created := readJSON(t, resp, http.StatusCreated)
	if created["createdBy"] != apiOwner {
		t.Fatalf("created %#v", created)
	}
}

func TestGWDOC07_CreatorIsSignedInUser(t *testing.T) {
	fake := newFakeDocs(defaultDocLimit)
	srv := docGateway(t, fake, defaultDocLimit, nil)

	req, err := http.NewRequest(http.MethodPost, srv.URL+"/api/artifacts", strings.NewReader(`{"content":"cookie"}`))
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
	if created["createdBy"] != "user-ada" || fake.lastUser != "user-ada" {
		t.Fatalf("cookie created %#v user %q", created, fake.lastUser)
	}

	keyReq, err := http.NewRequest(http.MethodPost, srv.URL+"/api/artifacts", strings.NewReader(`{"content":"key"}`))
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
		t.Fatalf("key created %#v user %q", keyed, fake.lastUser)
	}
}

func TestGWDOC08_BodyCheck(t *testing.T) {
	fake := newFakeDocs(defaultDocLimit)
	srv := docGateway(t, fake, defaultDocLimit, nil)
	bodies := [][]byte{
		[]byte(`not json`),
		[]byte(`{"content":"a","userId":"x"}`),
		[]byte(`{"content":"a","extra":true}`),
		[]byte("{\"content\":\"\xff\"}"),
		[]byte("{\"content\":\"\\ud800\"}"),
		[]byte("{\"content\":\"\\udc00\"}"),
		[]byte(`{"content":1}`),
		[]byte(`{}`),
	}
	for _, body := range bodies {
		resp := docCallBytes(t, srv, http.MethodPost, "/api/artifacts", body, "", "assemble", "sess")
		assertStatusCode(t, resp, http.StatusBadRequest, "invalid_request")
	}
	if fake.hits.Load() != 0 {
		t.Fatalf("artifacts hits %d", fake.hits.Load())
	}
	paired := postDoc(t, srv, "{\"content\":\"\\ud83d\\ude00\"}", http.StatusCreated)
	if paired["sizeBytes"] != float64(len("😀")) {
		t.Fatalf("paired %#v", paired)
	}
}

func TestGWDOC09_LargeDocumentsAccepted(t *testing.T) {
	fake := newFakeDocs(defaultDocLimit)
	srv := docGateway(t, fake, defaultDocLimit, nil)

	newlines := strings.Repeat("\n", defaultDocLimit)
	nlBody := jsonEscapedContentBody(newlines)
	if len(nlBody) <= 1<<20 || len(nlBody) > 2*defaultDocLimit+4096 {
		t.Fatalf("newline body %d", len(nlBody))
	}
	created := postDocBytes(t, srv, nlBody, http.StatusCreated)
	if created["sizeBytes"] != float64(defaultDocLimit) {
		t.Fatalf("newlines %#v", created["sizeBytes"])
	}

	lt := strings.Repeat("<", defaultDocLimit)
	ltBody := jsonRawContentBody(lt)
	if bytes.Contains(ltBody, []byte(`\u003c`)) {
		t.Fatal("request already escaped")
	}
	created = postDocBytes(t, srv, ltBody, http.StatusCreated)
	if created["sizeBytes"] != float64(defaultDocLimit) {
		t.Fatalf("lt %#v", created["sizeBytes"])
	}
	if fake.lastBodyLen > 2*defaultDocLimit+4096 {
		t.Fatalf("forwarded body %d", fake.lastBodyLen)
	}
	if bytes.Contains(fake.lastBody, []byte(`\u003c`)) {
		t.Fatal("forwarded body escaped html")
	}
}

func TestGWDOC10_SizeLimit(t *testing.T) {
	limit := int64(100)
	fake := newFakeDocs(limit)
	srv := docGateway(t, fake, limit, nil)
	bodyLimit := 2*limit + 4096

	overBody := append([]byte(`{"content":"a"}`), bytes.Repeat([]byte(" "), int(bodyLimit))...)
	resp := docCallBytes(t, srv, http.MethodPost, "/api/artifacts", overBody, "", "assemble", "sess")
	assertStatusCode(t, resp, http.StatusRequestEntityTooLarge, "too_large")

	overContent := jsonRawContentBody(strings.Repeat("a", int(limit)+1))
	resp = docCallBytes(t, srv, http.MethodPost, "/api/artifacts", overContent, "", "assemble", "sess")
	assertStatusCode(t, resp, http.StatusRequestEntityTooLarge, "too_large")
	if fake.hits.Load() != 0 {
		t.Fatalf("artifacts hits %d", fake.hits.Load())
	}

	ok := postDocBytes(t, srv, jsonRawContentBody(strings.Repeat("a", int(limit))), http.StatusCreated)
	if ok["sizeBytes"] != float64(limit) {
		t.Fatalf("at limit %#v", ok)
	}
}

func TestGWDOC10_CheckOrder(t *testing.T) {
	limit := int64(100)
	fake := newFakeDocs(limit)
	srv := docGateway(t, fake, limit, nil)
	huge := append([]byte(`not json`), bytes.Repeat([]byte("x"), int(2*limit+4096))...)

	unauth := docCallBytes(t, srv, http.MethodPost, "/api/artifacts", huge, "", "", "")
	assertStatusCode(t, unauth, http.StatusUnauthorized, "unauthenticated")

	noHeader := docCallBytes(t, srv, http.MethodPost, "/api/artifacts", huge, "", "", "sess")
	assertStatusCode(t, noHeader, http.StatusForbidden, "forbidden")

	tooBig := docCallBytes(t, srv, http.MethodPost, "/api/artifacts", huge, "", "assemble", "sess")
	assertStatusCode(t, tooBig, http.StatusRequestEntityTooLarge, "too_large")

	bad := docCall(t, srv, http.MethodPost, "/api/artifacts", `not json`, "", "assemble", "sess")
	assertStatusCode(t, bad, http.StatusBadRequest, "invalid_request")
	if fake.hits.Load() != 0 {
		t.Fatalf("artifacts hits %d", fake.hits.Load())
	}
}

func TestGWDOC11_PassThroughErrors(t *testing.T) {
	fake := newFakeDocs(defaultDocLimit)
	srv := docGateway(t, fake, defaultDocLimit, nil)

	fake.nextStatus = http.StatusBadRequest
	fake.nextCode = "unsupported_kind"
	fake.nextMessage = "unsupported kind"
	resp := docCall(t, srv, http.MethodPost, "/api/artifacts", `{"content":"hello"}`, "", "assemble", "sess")
	assertExactDocError(t, resp, http.StatusBadRequest, "unsupported_kind", "unsupported kind")

	fake.nextStatus = http.StatusNotFound
	fake.nextCode = "not_found"
	fake.nextMessage = "not found"
	resp = docCall(t, srv, http.MethodPost, "/api/artifacts", `{"content":"hello","typeId":"cccccccc-cccc-4ccc-8ccc-cccccccccccc"}`, "", "assemble", "sess")
	assertExactDocError(t, resp, http.StatusNotFound, "not_found", "not found")

	fake.nextStatus = http.StatusRequestEntityTooLarge
	fake.nextCode = "too_large"
	fake.nextMessage = "limit 50 bytes"
	resp = docCall(t, srv, http.MethodPost, "/api/artifacts", `{"content":"hello"}`, "", "assemble", "sess")
	assertExactDocError(t, resp, http.StatusRequestEntityTooLarge, "too_large", "limit 50 bytes")

	fake.nextStatus = http.StatusServiceUnavailable
	fake.nextCode = "storage_unavailable"
	fake.nextMessage = "storage unavailable"
	resp = docCall(t, srv, http.MethodPost, "/api/artifacts", `{"content":"hello"}`, "", "assemble", "sess")
	assertExactDocError(t, resp, http.StatusServiceUnavailable, "storage_unavailable", "storage unavailable")

	created := postDoc(t, srv, `{"content":"hello"}`, http.StatusCreated)
	id := created["id"].(string)
	missing := docCall(t, srv, http.MethodGet, "/api/artifacts/"+id+"/versions/2", "", "", "", "sess")
	assertExactDocError(t, missing, http.StatusNotFound, "not_found", "not found")
	badVer := docCall(t, srv, http.MethodGet, "/api/artifacts/"+id+"/versions/one", "", "", "", "sess")
	assertStatusCode(t, badVer, http.StatusBadRequest, "invalid_request")
}

func TestGWDOC12_ArtifactsUnavailable(t *testing.T) {
	var logs bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logs, nil))
	secret := "do-not-log-this-content"

	down := artifacts.New("http://127.0.0.1:1")
	srv := docGatewayClient(t, down, defaultDocLimit, log)
	resp := docCall(t, srv, http.MethodPost, "/api/artifacts", `{"content":"`+secret+`"}`, "", "assemble", "sess")
	assertStatusCode(t, resp, http.StatusServiceUnavailable, "unavailable")
	if !strings.Contains(logs.String(), "artifacts") {
		t.Fatalf("log %s", logs.String())
	}
	if strings.Contains(logs.String(), secret) {
		t.Fatalf("logged content %s", logs.String())
	}

	boom := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"error":{"code":"internal","message":"boom"}}`)
	}))
	t.Cleanup(boom.Close)
	logs.Reset()
	srv500 := docGatewayClient(t, artifacts.New(boom.URL), defaultDocLimit, log)
	resp = docCall(t, srv500, http.MethodGet, "/api/artifacts/"+docArtifactID+"/versions/1", "", "", "", "sess")
	assertStatusCode(t, resp, http.StatusServiceUnavailable, "unavailable")

	other503 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = io.WriteString(w, `{"error":{"code":"unavailable","message":"try later"}}`)
	}))
	t.Cleanup(other503.Close)
	srv503 := docGatewayClient(t, artifacts.New(other503.URL), defaultDocLimit, log)
	resp = docCall(t, srv503, http.MethodGet, "/api/artifacts/"+docArtifactID+"/versions/1/raw", "", "", "", "sess")
	assertStatusCode(t, resp, http.StatusServiceUnavailable, "unavailable")
}

func TestGWDOC13_BoardArtifactsAndOtherLimitsUnchanged(t *testing.T) {
	fake := newFakeDocs(defaultDocLimit)
	srv := docGateway(t, fake, defaultDocLimit, nil)
	over := `{"title":"` + strings.Repeat("n", (1<<20)+8) + `"}`
	resp := docCall(t, srv, http.MethodPost, "/api/items", over, "", "assemble", "sess")
	if resp.StatusCode != http.StatusBadRequest {
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		t.Fatalf("items oversize %d %s", resp.StatusCode, raw)
	}
	assertErrorCode(t, resp, "invalid_request")

	item := docCall(t, srv, http.MethodPost, "/api/items/eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee/artifacts", `{"content":"board"}`, "", "assemble", "sess")
	if item.StatusCode != http.StatusCreated {
		raw, _ := io.ReadAll(item.Body)
		item.Body.Close()
		t.Fatalf("board artifact %d %s", item.StatusCode, raw)
	}
	item.Body.Close()
	if fake.hits.Load() != 0 {
		t.Fatalf("artifacts hits %d", fake.hits.Load())
	}
}

type fakeDocs struct {
	mu          sync.Mutex
	limit       int64
	hits        atomic.Int64
	lastUser    string
	lastBody    []byte
	lastBodyLen int
	docs        map[string]storedDoc
	nextStatus  int
	nextCode    string
	nextMessage string
}

type storedDoc struct {
	facts   map[string]any
	content []byte
}

func newFakeDocs(limit int64) *fakeDocs {
	return &fakeDocs{limit: limit, docs: map[string]storedDoc{}}
}

func (f *fakeDocs) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.hits.Add(1)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.nextStatus != 0 {
		status, code, message := f.nextStatus, f.nextCode, f.nextMessage
		f.nextStatus, f.nextCode, f.nextMessage = 0, "", ""
		writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
		return
	}
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/v1/artifacts":
		f.lastUser = r.Header.Get("X-User-Id")
		raw, _ := io.ReadAll(r.Body)
		f.lastBody = raw
		f.lastBodyLen = len(raw)
		if int64(len(raw)) > 2*f.limit+4096 {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{"error": map[string]string{"code": "too_large", "message": "limit " + itoa(int(f.limit)) + " bytes"}})
			return
		}
		var body struct {
			Content string `json:"content"`
		}
		if err := json.Unmarshal(raw, &body); err != nil || body.Content == "" || !utf8.ValidString(body.Content) {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": map[string]string{"code": "invalid_request", "message": "invalid request"}})
			return
		}
		if int64(len(body.Content)) > f.limit {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{"error": map[string]string{"code": "too_large", "message": "limit " + itoa(int(f.limit)) + " bytes"}})
			return
		}
		sum := sha256.Sum256([]byte(body.Content))
		facts := map[string]any{
			"id":          docArtifactID,
			"version":     1,
			"typeId":      docTypeID,
			"typeVersion": 1,
			"mediaType":   "text/markdown",
			"sizeBytes":   len(body.Content),
			"sha256":      hex.EncodeToString(sum[:]),
			"createdBy":   f.lastUser,
			"createdAt":   "2026-12-08T12:00:00Z",
		}
		f.docs[docArtifactID] = storedDoc{facts: facts, content: []byte(body.Content)}
		writeJSON(w, http.StatusCreated, facts)
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/artifacts/"):
		rest := strings.TrimPrefix(r.URL.Path, "/v1/artifacts/")
		id, tail, ok := strings.Cut(rest, "/versions/")
		if !ok {
			http.NotFound(w, r)
			return
		}
		doc, found := f.docs[id]
		raw := strings.HasSuffix(tail, "/raw")
		version := strings.TrimSuffix(tail, "/raw")
		if !found || version != "1" {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": map[string]string{"code": "not_found", "message": "not found"}})
			return
		}
		if raw {
			w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(doc.content)
			return
		}
		writeJSON(w, http.StatusOK, doc.facts)
	default:
		http.NotFound(w, r)
	}
}

func docGateway(t *testing.T, fake *fakeDocs, limit int64, log *slog.Logger) *httptest.Server {
	t.Helper()
	up := httptest.NewServer(fake)
	t.Cleanup(up.Close)
	return docGatewayClient(t, artifacts.New(up.URL), limit, log)
}

func docGatewayClient(t *testing.T, client *artifacts.Client, limit int64, log *slog.Logger) *httptest.Server {
	t.Helper()
	users := keyAccounts()
	users.user = accounts.User{ID: "user-ada", Email: "ada@example.com", DisplayName: "Ada", CreatedAt: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)}
	users.bySession = map[string]accounts.User{"sess": users.user}
	h := httpapi.New(&fakeOIDC{}, users, &fakeStations{}, &fakeBoard{}, auth.Cookies{
		SessionName: "assemble_session",
		TxnName:     "assemble_oidc",
		Secret:      []byte("0123456789abcdef0123456789abcdef"),
		Secure:      false,
	}, nil, log).WithArtifacts(client).WithArtifactLimit(limit)
	srv := httptest.NewServer(httpapi.Router(h))
	t.Cleanup(srv.Close)
	return srv
}

func docCall(t *testing.T, srv *httptest.Server, method, path, body, auth, csrf, cookie string) *http.Response {
	t.Helper()
	return keyCall(t, srv, method, path, body, auth, csrf, cookie)
}

func docCallBytes(t *testing.T, srv *httptest.Server, method, path string, body []byte, auth, csrf, cookie string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, srv.URL+path, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if len(body) > 0 {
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

func postDoc(t *testing.T, srv *httptest.Server, body string, want int) map[string]any {
	t.Helper()
	resp := docCall(t, srv, http.MethodPost, "/api/artifacts", body, "", "assemble", "sess")
	return readJSON(t, resp, want)
}

func postDocBytes(t *testing.T, srv *httptest.Server, body []byte, want int) map[string]any {
	t.Helper()
	resp := docCallBytes(t, srv, http.MethodPost, "/api/artifacts", body, "", "assemble", "sess")
	return readJSON(t, resp, want)
}

func getDoc(t *testing.T, srv *httptest.Server, path string, want int) map[string]any {
	t.Helper()
	resp := docCall(t, srv, http.MethodGet, path, "", "", "", "sess")
	return readJSON(t, resp, want)
}

func jsonContentBody(content string) []byte {
	raw, err := json.Marshal(map[string]string{"content": content})
	if err != nil {
		panic(err)
	}
	return raw
}

func jsonEscapedContentBody(content string) []byte {
	var b strings.Builder
	b.WriteString(`{"content":"`)
	for i := 0; i < len(content); i++ {
		if content[i] == '\n' {
			b.WriteString(`\n`)
			continue
		}
		b.WriteByte(content[i])
	}
	b.WriteString(`"}`)
	return []byte(b.String())
}

func jsonRawContentBody(content string) []byte {
	return []byte(`{"content":"` + content + `"}`)
}

func assertNineVersionFields(t *testing.T, row map[string]any) {
	t.Helper()
	for _, key := range []string{"id", "version", "typeId", "typeVersion", "mediaType", "sizeBytes", "sha256", "createdBy", "createdAt"} {
		if _, ok := row[key]; !ok {
			t.Fatalf("missing %s in %#v", key, row)
		}
	}
}

func assertSameVersion(t *testing.T, got, want map[string]any) {
	t.Helper()
	for _, key := range []string{"id", "version", "typeId", "typeVersion", "mediaType", "sizeBytes", "sha256", "createdBy", "createdAt"} {
		if got[key] != want[key] {
			t.Fatalf("%s got %#v want %#v", key, got[key], want[key])
		}
	}
}

func assertExactDocError(t *testing.T, resp *http.Response, status int, code, message string) {
	t.Helper()
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != status {
		t.Fatalf("status %d want %d body %s", resp.StatusCode, status, raw)
	}
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	if body.Error.Code != code || body.Error.Message != message {
		t.Fatalf("error %+v", body.Error)
	}
}

const (
	pdfTypeID     = "00000000-0000-4000-8000-000000000003"
	pdfArtifactID = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	pdfSampleSize = 48211
)

func TestGTWPDF01_CreatePDFWithAPIKey(t *testing.T) {
	fake := newFakePDFDocs(defaultDocLimit)
	srv := pdfGateway(t, fake, defaultDocLimit)
	body := pdfBytes(pdfSampleSize, "%PDF-1.7")
	resp := pdfCall(t, srv, http.MethodPost, "/api/artifacts", body, "application/pdf", bearer(apiKeySecret), "", "")
	created := readJSON(t, resp, http.StatusCreated)
	if created["mediaType"] != "application/pdf" || created["sizeBytes"] != float64(pdfSampleSize) {
		t.Fatalf("created %#v", created)
	}
	if created["createdBy"] != apiOwner || created["version"] != 1.0 {
		t.Fatalf("created %#v", created)
	}
	assertNineVersionFields(t, created)
	if fake.lastType != "application/pdf" || !bytes.Equal(fake.lastBody, body) {
		t.Fatalf("forwarded type %q len %d", fake.lastType, len(fake.lastBody))
	}
	if fake.lastUser != apiOwner {
		t.Fatalf("user %q", fake.lastUser)
	}
	if fake.lastPath != "/v1/artifacts" {
		t.Fatalf("path %q", fake.lastPath)
	}
}

func TestGTWPDF01_CreatePDFWithCookie(t *testing.T) {
	fake := newFakePDFDocs(defaultDocLimit)
	srv := pdfGateway(t, fake, defaultDocLimit)
	body := pdfBytes(pdfSampleSize, "%PDF-1.7")
	resp := pdfCall(t, srv, http.MethodPost, "/api/artifacts", body, "application/pdf", "", "assemble", "sess")
	created := readJSON(t, resp, http.StatusCreated)
	if created["mediaType"] != "application/pdf" || created["sizeBytes"] != float64(pdfSampleSize) || created["createdBy"] != "user-ada" {
		t.Fatalf("created %#v", created)
	}
	if fake.lastUser != "user-ada" || fake.lastType != "application/pdf" || !bytes.Equal(fake.lastBody, body) {
		t.Fatalf("forwarded user %q type %q", fake.lastUser, fake.lastType)
	}
}

func TestGTWPDF01_AddPDFVersion(t *testing.T) {
	fake := newFakePDFDocs(defaultDocLimit)
	srv := pdfGateway(t, fake, defaultDocLimit)
	first := pdfBytes(64, "%PDF-1.7")
	created := readJSON(t, pdfCall(t, srv, http.MethodPost, "/api/artifacts", first, "application/pdf", bearer(apiKeySecret), "", ""), http.StatusCreated)
	id := created["id"].(string)
	second := pdfBytes(80, "%PDF-1.7")
	next := readJSON(t, pdfCall(t, srv, http.MethodPost, "/api/artifacts/"+id+"/versions", second, "application/pdf", "", "assemble", "sess"), http.StatusCreated)
	if next["id"] != id || next["version"] != 2.0 || next["mediaType"] != "application/pdf" || next["sizeBytes"] != 80.0 || next["createdBy"] != "user-ada" {
		t.Fatalf("next %#v", next)
	}
	if fake.lastPath != "/v1/artifacts/"+id+"/versions" || fake.lastType != "application/pdf" || !bytes.Equal(fake.lastBody, second) {
		t.Fatalf("forwarded path %q type %q", fake.lastPath, fake.lastType)
	}
}

func TestGTWPDF01_IgnoresContentTypeParameters(t *testing.T) {
	fake := newFakePDFDocs(defaultDocLimit)
	srv := pdfGateway(t, fake, defaultDocLimit)
	body := []byte("%PDF-1.4\ntrailer")
	created := readJSON(t, pdfCall(t, srv, http.MethodPost, "/api/artifacts", body, "application/pdf; charset=binary", bearer(apiKeySecret), "", ""), http.StatusCreated)
	if created["mediaType"] != "application/pdf" || created["sizeBytes"] != float64(len(body)) {
		t.Fatalf("created %#v", created)
	}
	if fake.lastType != "application/pdf" {
		t.Fatalf("forwarded type %q", fake.lastType)
	}
}

func TestGTWPDF02_CookiePDFRequiresHeader(t *testing.T) {
	fake := newFakePDFDocs(defaultDocLimit)
	srv := pdfGateway(t, fake, defaultDocLimit)
	body := pdfBytes(32, "%PDF-1.7")
	resp := pdfCall(t, srv, http.MethodPost, "/api/artifacts", body, "application/pdf", "", "", "sess")
	assertStatusCode(t, resp, http.StatusForbidden, "forbidden")
	if fake.hits.Load() != 0 {
		t.Fatalf("artifacts hits %d", fake.hits.Load())
	}

	created := readJSON(t, pdfCall(t, srv, http.MethodPost, "/api/artifacts", body, "application/pdf", "", "assemble", "sess"), http.StatusCreated)
	id := created["id"].(string)
	hits := fake.hits.Load()
	missing := pdfCall(t, srv, http.MethodPost, "/api/artifacts/"+id+"/versions", body, "application/pdf", "", "", "sess")
	assertStatusCode(t, missing, http.StatusForbidden, "forbidden")
	if fake.hits.Load() != hits {
		t.Fatalf("artifacts hits %d", fake.hits.Load())
	}
}

func TestGTWPDF02_APIKeyPDFWithoutHeader(t *testing.T) {
	fake := newFakePDFDocs(defaultDocLimit)
	srv := pdfGateway(t, fake, defaultDocLimit)
	body := pdfBytes(32, "%PDF-1.7")
	created := readJSON(t, pdfCall(t, srv, http.MethodPost, "/api/artifacts", body, "application/pdf", bearer(apiKeySecret), "", ""), http.StatusCreated)
	if created["createdBy"] != apiOwner {
		t.Fatalf("created %#v", created)
	}
	id := created["id"].(string)
	next := readJSON(t, pdfCall(t, srv, http.MethodPost, "/api/artifacts/"+id+"/versions", body, "application/pdf", bearer(apiKeySecret), "", ""), http.StatusCreated)
	if next["createdBy"] != apiOwner || next["version"] != 2.0 {
		t.Fatalf("next %#v", next)
	}
}

func TestGTWPDF02_IgnoresClientUserID(t *testing.T) {
	fake := newFakePDFDocs(defaultDocLimit)
	srv := pdfGateway(t, fake, defaultDocLimit)
	body := pdfBytes(32, "%PDF-1.7")

	req, err := http.NewRequest(http.MethodPost, srv.URL+"/api/artifacts", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/pdf")
	req.Header.Set("X-Requested-With", "assemble")
	req.Header.Set("X-User-Id", "spoof")
	req.AddCookie(&http.Cookie{Name: "assemble_session", Value: "sess"})
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	created := readJSON(t, resp, http.StatusCreated)
	if created["createdBy"] != "user-ada" || fake.lastUser != "user-ada" {
		t.Fatalf("cookie created %#v user %q", created, fake.lastUser)
	}

	keyReq, err := http.NewRequest(http.MethodPost, srv.URL+"/api/artifacts/"+created["id"].(string)+"/versions", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	keyReq.Header.Set("Content-Type", "application/pdf")
	keyReq.Header.Set("Authorization", bearer(apiKeySecret))
	keyReq.Header.Set("X-User-Id", "spoof")
	keyResp, err := http.DefaultClient.Do(keyReq)
	if err != nil {
		t.Fatal(err)
	}
	next := readJSON(t, keyResp, http.StatusCreated)
	if next["createdBy"] != apiOwner || fake.lastUser != apiOwner {
		t.Fatalf("key next %#v user %q", next, fake.lastUser)
	}
}

func TestGTWPDF03_RejectsOversizedPDFWhileReading(t *testing.T) {
	limit := int64(defaultDocLimit)
	fake := newFakePDFDocs(limit)
	handler := pdfHandler(t, fake, limit)
	over := pdfBytes(11*1024*1024, "%PDF-1.7")
	counted := &countingBody{r: bytes.NewReader(over)}
	req := httptest.NewRequest(http.MethodPost, "/api/artifacts", counted)
	req.Header.Set("Content-Type", "application/pdf")
	req.Header.Set("Authorization", bearer(apiKeySecret))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
	var errBody struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &errBody); err != nil {
		t.Fatal(err)
	}
	if errBody.Error.Code != "too_large" {
		t.Fatalf("code %q", errBody.Error.Code)
	}
	if fake.hits.Load() != 0 {
		t.Fatalf("artifacts hits %d", fake.hits.Load())
	}
	if counted.n >= len(over) {
		t.Fatalf("read %d of %d oversized bytes", counted.n, len(over))
	}
	if counted.n > int(limit)+4096 {
		t.Fatalf("read %d past limit %d", counted.n, limit)
	}

	ok := pdfBytes(int(limit), "%PDF-1.7")
	created := readJSON(t, pdfCallHandler(t, handler, http.MethodPost, "/api/artifacts", ok, "application/pdf", bearer(apiKeySecret), "", ""), http.StatusCreated)
	if created["sizeBytes"] != float64(limit) {
		t.Fatalf("at limit %#v", created)
	}
}

func TestGTWPDF03_RejectsOversizedPDFVersion(t *testing.T) {
	limit := int64(100)
	fake := newFakePDFDocs(limit)
	srv := pdfGateway(t, fake, limit)
	created := readJSON(t, pdfCall(t, srv, http.MethodPost, "/api/artifacts", pdfBytes(int(limit), "%PDF-1.7"), "application/pdf", bearer(apiKeySecret), "", ""), http.StatusCreated)
	id := created["id"].(string)
	hits := fake.hits.Load()
	resp := pdfCall(t, srv, http.MethodPost, "/api/artifacts/"+id+"/versions", pdfBytes(int(limit)+1, "%PDF-1.7"), "application/pdf", bearer(apiKeySecret), "", "")
	assertStatusCode(t, resp, http.StatusRequestEntityTooLarge, "too_large")
	if fake.hits.Load() != hits {
		t.Fatalf("artifacts hits %d", fake.hits.Load())
	}
}

func TestGTWPDF03_ForwardsArtifactsErrors(t *testing.T) {
	fake := newFakePDFDocs(defaultDocLimit)
	srv := pdfGateway(t, fake, defaultDocLimit)
	body := pdfBytes(32, "%PDF-1.7")

	notPDF := pdfCall(t, srv, http.MethodPost, "/api/artifacts", []byte("<html>not pdf"), "application/pdf", bearer(apiKeySecret), "", "")
	assertExactDocError(t, notPDF, http.StatusBadRequest, "invalid_request", "invalid request")

	created := readJSON(t, pdfCall(t, srv, http.MethodPost, "/api/artifacts", body, "application/pdf", bearer(apiKeySecret), "", ""), http.StatusCreated)
	id := created["id"].(string)

	md := postDoc(t, srv, `{"content":"# Title"}`, http.StatusCreated)
	mismatch := pdfCall(t, srv, http.MethodPost, "/api/artifacts/"+md["id"].(string)+"/versions", body, "application/pdf", bearer(apiKeySecret), "", "")
	assertExactDocError(t, mismatch, http.StatusBadRequest, "unsupported_kind", "unsupported kind")

	missing := pdfCall(t, srv, http.MethodPost, "/api/artifacts/00000000-0000-4000-8000-000000000099/versions", body, "application/pdf", bearer(apiKeySecret), "", "")
	assertExactDocError(t, missing, http.StatusNotFound, "not_found", "not found")

	fake.nextStatus = http.StatusRequestEntityTooLarge
	fake.nextCode = "too_large"
	fake.nextMessage = "limit 50 bytes"
	tooBig := pdfCall(t, srv, http.MethodPost, "/api/artifacts/"+id+"/versions", body, "application/pdf", bearer(apiKeySecret), "", "")
	assertExactDocError(t, tooBig, http.StatusRequestEntityTooLarge, "too_large", "limit 50 bytes")
}

func TestGTWPDF03_CheckOrder(t *testing.T) {
	limit := int64(100)
	fake := newFakePDFDocs(limit)
	srv := pdfGateway(t, fake, limit)
	huge := pdfBytes(int(limit)+50, "%PDF-1.7")

	unauth := pdfCall(t, srv, http.MethodPost, "/api/artifacts", huge, "application/pdf", "", "", "")
	assertStatusCode(t, unauth, http.StatusUnauthorized, "unauthenticated")

	noHeader := pdfCall(t, srv, http.MethodPost, "/api/artifacts", huge, "application/pdf", "", "", "sess")
	assertStatusCode(t, noHeader, http.StatusForbidden, "forbidden")

	tooBig := pdfCall(t, srv, http.MethodPost, "/api/artifacts", huge, "application/pdf", "", "assemble", "sess")
	assertStatusCode(t, tooBig, http.StatusRequestEntityTooLarge, "too_large")
	if fake.hits.Load() != 0 {
		t.Fatalf("artifacts hits %d", fake.hits.Load())
	}
}

func TestGTWPDF04_JSONUploadsReadsAndAuthUnchanged(t *testing.T) {
	fake := newFakePDFDocs(defaultDocLimit)
	srv := pdfGateway(t, fake, defaultDocLimit)

	created := postDoc(t, srv, `{"content":"# Spec\n"}`, http.StatusCreated)
	if created["mediaType"] != "text/markdown" || created["sizeBytes"] != 7.0 || created["createdBy"] != "user-ada" {
		t.Fatalf("json created %#v", created)
	}
	id := created["id"].(string)
	got := getDoc(t, srv, "/api/artifacts/"+id+"/versions/1", http.StatusOK)
	assertSameVersion(t, got, created)
	latest := getDoc(t, srv, "/api/artifacts/"+id, http.StatusOK)
	assertSameVersion(t, latest, created)
	listed := getDoc(t, srv, "/api/artifacts/"+id+"/versions", http.StatusOK)
	rows := versionRows(t, listed)
	if len(rows) != 1 {
		t.Fatalf("list %#v", listed)
	}
	raw := docCall(t, srv, http.MethodGet, "/api/artifacts/"+id+"/versions/1/raw", "", "", "", "sess")
	rawBody, err := io.ReadAll(raw.Body)
	raw.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if raw.StatusCode != http.StatusOK || string(rawBody) != "# Spec\n" {
		t.Fatalf("raw %d %q", raw.StatusCode, rawBody)
	}

	next := postVersion(t, srv, id, `{"content":"# Spec v2\n"}`, http.StatusCreated)
	if next["version"] != 2.0 || next["mediaType"] != "text/markdown" {
		t.Fatalf("json next %#v", next)
	}

	html := postDoc(t, srv, `{"typeId":"00000000-0000-4000-8000-000000000002","content":"<p>Hi</p>"}`, http.StatusCreated)
	if html["mediaType"] != "text/html" {
		t.Fatalf("html %#v", html)
	}

	unauth := pdfCall(t, srv, http.MethodPost, "/api/artifacts", pdfBytes(16, "%PDF-1.7"), "application/pdf", "", "assemble", "")
	assertStatusCode(t, unauth, http.StatusUnauthorized, "unauthenticated")
	unauthJSON := docCall(t, srv, http.MethodPost, "/api/artifacts", `{"content":"hello"}`, "", "assemble", "")
	assertStatusCode(t, unauthJSON, http.StatusUnauthorized, "unauthenticated")
	unauthRead := docCall(t, srv, http.MethodGet, "/api/artifacts/"+id, "", "", "", "")
	assertStatusCode(t, unauthRead, http.StatusUnauthorized, "unauthenticated")
}

type countingBody struct {
	r io.Reader
	n int
}

func (c *countingBody) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += n
	return n, err
}

func (c *countingBody) Close() error { return nil }

type fakePDFDocs struct {
	mu          sync.Mutex
	limit       int64
	hits        atomic.Int64
	lastUser    string
	lastType    string
	lastPath    string
	lastBody    []byte
	docs        map[string][]storedPDF
	nextStatus  int
	nextCode    string
	nextMessage string
}

type storedPDF struct {
	facts   map[string]any
	content []byte
	media   string
}

func newFakePDFDocs(limit int64) *fakePDFDocs {
	return &fakePDFDocs{limit: limit, docs: map[string][]storedPDF{}}
}

func (f *fakePDFDocs) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.hits.Add(1)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastPath = r.URL.Path
	f.lastUser = r.Header.Get("X-User-Id")
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil {
		media = r.Header.Get("Content-Type")
	}
	f.lastType = media
	raw, _ := io.ReadAll(r.Body)
	f.lastBody = raw
	if f.nextStatus != 0 {
		status, code, message := f.nextStatus, f.nextCode, f.nextMessage
		f.nextStatus, f.nextCode, f.nextMessage = 0, "", ""
		writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
		return
	}
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/v1/artifacts":
		if media == "application/pdf" {
			f.createPDF(w, raw)
			return
		}
		f.createJSON(w, raw)
	case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/v1/artifacts/") && strings.HasSuffix(r.URL.Path, "/versions"):
		id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/v1/artifacts/"), "/versions")
		if media == "application/pdf" {
			f.addPDF(w, id, raw)
			return
		}
		f.addJSON(w, id, raw)
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/artifacts/"):
		f.read(w, r)
	default:
		http.NotFound(w, r)
	}
}

func (f *fakePDFDocs) createPDF(w http.ResponseWriter, raw []byte) {
	if int64(len(raw)) > f.limit {
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{"error": map[string]string{"code": "too_large", "message": "limit " + itoa(int(f.limit)) + " bytes"}})
		return
	}
	if !bytes.HasPrefix(raw, []byte("%PDF-")) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": map[string]string{"code": "invalid_request", "message": "invalid request"}})
		return
	}
	facts := pdfFacts(pdfArtifactID, 1, "application/pdf", raw, f.lastUser, pdfTypeID)
	f.docs[pdfArtifactID] = []storedPDF{{facts: facts, content: raw, media: "application/pdf"}}
	writeJSON(w, http.StatusCreated, facts)
}

func (f *fakePDFDocs) createJSON(w http.ResponseWriter, raw []byte) {
	var body struct {
		Content string `json:"content"`
		TypeID  string `json:"typeId"`
	}
	if err := json.Unmarshal(raw, &body); err != nil || body.Content == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": map[string]string{"code": "invalid_request", "message": "invalid request"}})
		return
	}
	if int64(len(body.Content)) > f.limit {
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{"error": map[string]string{"code": "too_large", "message": "limit " + itoa(int(f.limit)) + " bytes"}})
		return
	}
	media := "text/markdown"
	typeID := docTypeID
	id := docArtifactID
	if body.TypeID == "00000000-0000-4000-8000-000000000002" {
		media = "text/html"
		typeID = body.TypeID
		id = "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee"
	}
	facts := pdfFacts(id, 1, media, []byte(body.Content), f.lastUser, typeID)
	f.docs[id] = []storedPDF{{facts: facts, content: []byte(body.Content), media: media}}
	writeJSON(w, http.StatusCreated, facts)
}

func (f *fakePDFDocs) addPDF(w http.ResponseWriter, id string, raw []byte) {
	rows, ok := f.docs[id]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": map[string]string{"code": "not_found", "message": "not found"}})
		return
	}
	if rows[len(rows)-1].media != "application/pdf" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": map[string]string{"code": "unsupported_kind", "message": "unsupported kind"}})
		return
	}
	if int64(len(raw)) > f.limit {
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{"error": map[string]string{"code": "too_large", "message": "limit " + itoa(int(f.limit)) + " bytes"}})
		return
	}
	if !bytes.HasPrefix(raw, []byte("%PDF-")) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": map[string]string{"code": "invalid_request", "message": "invalid request"}})
		return
	}
	facts := pdfFacts(id, len(rows)+1, "application/pdf", raw, f.lastUser, pdfTypeID)
	f.docs[id] = append(rows, storedPDF{facts: facts, content: raw, media: "application/pdf"})
	writeJSON(w, http.StatusCreated, facts)
}

func (f *fakePDFDocs) addJSON(w http.ResponseWriter, id string, raw []byte) {
	rows, ok := f.docs[id]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": map[string]string{"code": "not_found", "message": "not found"}})
		return
	}
	if rows[len(rows)-1].media == "application/pdf" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": map[string]string{"code": "unsupported_kind", "message": "unsupported kind"}})
		return
	}
	var body struct {
		Content string `json:"content"`
	}
	if err := json.Unmarshal(raw, &body); err != nil || body.Content == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": map[string]string{"code": "invalid_request", "message": "invalid request"}})
		return
	}
	media := rows[0].media
	typeID := rows[0].facts["typeId"].(string)
	facts := pdfFacts(id, len(rows)+1, media, []byte(body.Content), f.lastUser, typeID)
	f.docs[id] = append(rows, storedPDF{facts: facts, content: []byte(body.Content), media: media})
	writeJSON(w, http.StatusCreated, facts)
}

func (f *fakePDFDocs) read(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/v1/artifacts/")
	if !strings.Contains(rest, "/") {
		rows, ok := f.docs[rest]
		if !ok {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": map[string]string{"code": "not_found", "message": "not found"}})
			return
		}
		writeJSON(w, http.StatusOK, rows[len(rows)-1].facts)
		return
	}
	id, tail, ok := strings.Cut(rest, "/versions")
	if !ok {
		http.NotFound(w, r)
		return
	}
	rows, found := f.docs[id]
	if !found {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": map[string]string{"code": "not_found", "message": "not found"}})
		return
	}
	if tail == "" {
		out := make([]map[string]any, 0, len(rows))
		for i := len(rows) - 1; i >= 0; i-- {
			out = append(out, rows[i].facts)
		}
		writeJSON(w, http.StatusOK, map[string]any{"versions": out})
		return
	}
	tail = strings.TrimPrefix(tail, "/")
	raw := strings.HasSuffix(tail, "/raw")
	version := strings.TrimSuffix(tail, "/raw")
	idx := 0
	if version != "1" {
		if version == "2" && len(rows) >= 2 {
			idx = 1
		} else {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": map[string]string{"code": "not_found", "message": "not found"}})
			return
		}
	}
	if raw {
		ct := "text/markdown; charset=utf-8"
		if rows[idx].media == "text/html" {
			ct = "text/html; charset=utf-8"
		}
		if rows[idx].media == "application/pdf" {
			ct = "application/pdf"
		}
		w.Header().Set("Content-Type", ct)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(rows[idx].content)
		return
	}
	writeJSON(w, http.StatusOK, rows[idx].facts)
}

func pdfFacts(id string, version int, media string, content []byte, user, typeID string) map[string]any {
	sum := sha256.Sum256(content)
	return map[string]any{
		"id":          id,
		"version":     version,
		"typeId":      typeID,
		"typeVersion": 1,
		"mediaType":   media,
		"sizeBytes":   len(content),
		"sha256":      hex.EncodeToString(sum[:]),
		"createdBy":   user,
		"createdAt":   "2026-12-08T12:00:00Z",
	}
}

func pdfBytes(n int, prefix string) []byte {
	body := bytes.Repeat([]byte("a"), n)
	copy(body, prefix)
	return body
}

func pdfGateway(t *testing.T, fake *fakePDFDocs, limit int64) *httptest.Server {
	t.Helper()
	up := httptest.NewServer(fake)
	t.Cleanup(up.Close)
	return docGatewayClient(t, artifacts.New(up.URL), limit, nil)
}

func pdfHandler(t *testing.T, fake *fakePDFDocs, limit int64) http.Handler {
	t.Helper()
	up := httptest.NewServer(fake)
	t.Cleanup(up.Close)
	users := keyAccounts()
	users.user = accounts.User{ID: "user-ada", Email: "ada@example.com", DisplayName: "Ada", CreatedAt: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)}
	users.bySession = map[string]accounts.User{"sess": users.user}
	h := httpapi.New(&fakeOIDC{}, users, &fakeStations{}, &fakeBoard{}, auth.Cookies{
		SessionName: "assemble_session",
		TxnName:     "assemble_oidc",
		Secret:      []byte("0123456789abcdef0123456789abcdef"),
		Secure:      false,
	}, nil, slog.Default()).WithArtifacts(artifacts.New(up.URL)).WithArtifactLimit(limit)
	return httpapi.Router(h)
}

func pdfCall(t *testing.T, srv *httptest.Server, method, path string, body []byte, contentType, auth, csrf, cookie string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, srv.URL+path, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", contentType)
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

func pdfCallHandler(t *testing.T, handler http.Handler, method, path string, body []byte, contentType, auth, csrf, cookie string) *http.Response {
	t.Helper()
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	req.Header.Set("Content-Type", contentType)
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	if csrf != "" {
		req.Header.Set("X-Requested-With", csrf)
	}
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: "assemble_session", Value: cookie})
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec.Result()
}
