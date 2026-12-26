package httpapi_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"unicode/utf8"

	"github.com/Izmno/assemble/services/gateway/internal/artifacts" // pragma: allowlist secret
)

func TestGWVERS01_AddNextVersion(t *testing.T) {
	fake := newFakeVersions(defaultDocLimit)
	srv := versionGateway(t, fake, defaultDocLimit, nil)
	created := postDoc(t, srv, `{"content":"# Spec\n"}`, http.StatusCreated)
	id := created["id"].(string)
	next := postVersion(t, srv, id, `{"content":"# Spec v2\n"}`, http.StatusCreated)
	if next["id"] != id || next["version"] != 2.0 || next["createdBy"] != "user-ada" {
		t.Fatalf("next %#v", next)
	}
	if next["typeId"] != created["typeId"] || next["typeVersion"] != created["typeVersion"] {
		t.Fatalf("pinned %#v from %#v", next, created)
	}
	sum := sha256.Sum256([]byte("# Spec v2\n"))
	if next["sha256"] != hex.EncodeToString(sum[:]) || next["sizeBytes"] != 10.0 {
		t.Fatalf("facts %#v", next)
	}
	assertNineVersionFields(t, next)
	if fake.lastPath != "/v1/artifacts/"+id+"/versions" {
		t.Fatalf("path %q", fake.lastPath)
	}
}

func TestGWVERS02_ReadLatest(t *testing.T) {
	fake := newFakeVersions(defaultDocLimit)
	srv := versionGateway(t, fake, defaultDocLimit, nil)
	created := postDoc(t, srv, `{"content":"one"}`, http.StatusCreated)
	id := created["id"].(string)
	first := getDoc(t, srv, "/api/artifacts/"+id, http.StatusOK)
	assertSameVersion(t, first, created)
	next := postVersion(t, srv, id, `{"content":"two"}`, http.StatusCreated)
	latest := getDoc(t, srv, "/api/artifacts/"+id, http.StatusOK)
	assertSameVersion(t, latest, next)
	keyed := docCall(t, srv, http.MethodGet, "/api/artifacts/"+id, "", bearer(apiKeySecret), "", "")
	got := readJSON(t, keyed, http.StatusOK)
	assertSameVersion(t, got, next)
}

func TestGWVERS03_ListVersionsDescending(t *testing.T) {
	fake := newFakeVersions(defaultDocLimit)
	srv := versionGateway(t, fake, defaultDocLimit, nil)
	created := postDoc(t, srv, `{"content":"one"}`, http.StatusCreated)
	id := created["id"].(string)
	single := getDoc(t, srv, "/api/artifacts/"+id+"/versions", http.StatusOK)
	rows := versionRows(t, single)
	if len(rows) != 1 {
		t.Fatalf("single %#v", single)
	}
	assertSameVersion(t, rows[0], created)
	second := postVersion(t, srv, id, `{"content":"two"}`, http.StatusCreated)
	third := postVersion(t, srv, id, `{"content":"three"}`, http.StatusCreated)
	listed := getDoc(t, srv, "/api/artifacts/"+id+"/versions", http.StatusOK)
	got := versionRows(t, listed)
	if len(got) != 3 {
		t.Fatalf("list %#v", listed)
	}
	assertSameVersion(t, got[0], third)
	assertSameVersion(t, got[1], second)
	assertSameVersion(t, got[2], created)
}

func TestGWVERS04_SignInRequired(t *testing.T) {
	fake := newFakeVersions(defaultDocLimit)
	srv := versionGateway(t, fake, defaultDocLimit, nil)
	for _, tc := range []struct {
		method, path, body string
	}{
		{http.MethodPost, "/api/artifacts/" + docArtifactID + "/versions", `{"content":"hello"}`},
		{http.MethodGet, "/api/artifacts/" + docArtifactID, ""},
		{http.MethodGet, "/api/artifacts/" + docArtifactID + "/versions", ""},
	} {
		resp := docCall(t, srv, tc.method, tc.path, tc.body, "", "assemble", "")
		assertStatusCode(t, resp, http.StatusUnauthorized, "unauthenticated")
	}
	if fake.hits.Load() != 0 {
		t.Fatalf("artifacts hits %d", fake.hits.Load())
	}
}

func TestGWVERS05_CookiePOSTRequiresHeader(t *testing.T) {
	fake := newFakeVersions(defaultDocLimit)
	srv := versionGateway(t, fake, defaultDocLimit, nil)
	created := postDoc(t, srv, `{"content":"one"}`, http.StatusCreated)
	id := created["id"].(string)
	hits := fake.hits.Load()
	resp := docCall(t, srv, http.MethodPost, "/api/artifacts/"+id+"/versions", `{"content":"two"}`, "", "", "sess")
	assertStatusCode(t, resp, http.StatusForbidden, "forbidden")
	if fake.hits.Load() != hits {
		t.Fatalf("artifacts hits %d", fake.hits.Load())
	}
}

func TestGWVERS05_APIKeyPOSTWithoutHeader(t *testing.T) {
	fake := newFakeVersions(defaultDocLimit)
	srv := versionGateway(t, fake, defaultDocLimit, nil)
	created := postDoc(t, srv, `{"content":"one"}`, http.StatusCreated)
	id := created["id"].(string)
	resp := docCall(t, srv, http.MethodPost, "/api/artifacts/"+id+"/versions", `{"content":"two"}`, bearer(apiKeySecret), "", "")
	next := readJSON(t, resp, http.StatusCreated)
	if next["createdBy"] != apiOwner || next["version"] != 2.0 {
		t.Fatalf("next %#v", next)
	}
}

func TestGWVERS06_CreatorIsSignedInUser(t *testing.T) {
	fake := newFakeVersions(defaultDocLimit)
	srv := versionGateway(t, fake, defaultDocLimit, nil)
	created := postDoc(t, srv, `{"content":"one"}`, http.StatusCreated)
	id := created["id"].(string)

	req, err := http.NewRequest(http.MethodPost, srv.URL+"/api/artifacts/"+id+"/versions", strings.NewReader(`{"content":"cookie"}`))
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
	next := readJSON(t, resp, http.StatusCreated)
	if next["createdBy"] != "user-ada" || fake.lastUser != "user-ada" {
		t.Fatalf("cookie next %#v user %q", next, fake.lastUser)
	}

	keyReq, err := http.NewRequest(http.MethodPost, srv.URL+"/api/artifacts/"+id+"/versions", strings.NewReader(`{"content":"key"}`))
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
		t.Fatalf("key next %#v user %q", keyed, fake.lastUser)
	}
}

func TestGWVERS07_BodyCheck(t *testing.T) {
	fake := newFakeVersions(defaultDocLimit)
	srv := versionGateway(t, fake, defaultDocLimit, nil)
	created := postDoc(t, srv, `{"content":"one"}`, http.StatusCreated)
	id := created["id"].(string)
	hits := fake.hits.Load()
	bodies := [][]byte{
		[]byte(`not json`),
		[]byte(`[]`),
		[]byte(`{"content":"a","userId":"x"}`),
		[]byte(`{"content":"a","typeId":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"}`),
		[]byte(`{"content":"a","typeVersion":1}`),
		[]byte(`{"content":"a","extra":true}`),
		[]byte("{\"content\":\"\xff\"}"),
		[]byte("{\"content\":\"\\ud800\"}"),
		[]byte("{\"content\":\"\\udc00\"}"),
		[]byte(`{"content":1}`),
		[]byte(`{}`),
	}
	for _, body := range bodies {
		resp := docCallBytes(t, srv, http.MethodPost, "/api/artifacts/"+id+"/versions", body, "", "assemble", "sess")
		assertStatusCode(t, resp, http.StatusBadRequest, "invalid_request")
	}
	if fake.hits.Load() != hits {
		t.Fatalf("artifacts hits %d", fake.hits.Load())
	}
	empty := docCall(t, srv, http.MethodPost, "/api/artifacts/"+id+"/versions", `{"content":""}`, "", "assemble", "sess")
	assertExactDocError(t, empty, http.StatusBadRequest, "invalid_request", "invalid request")
	if fake.hits.Load() != hits+1 {
		t.Fatalf("empty content hits %d", fake.hits.Load())
	}
	paired := postVersion(t, srv, id, "{\"content\":\"\\ud83d\\ude00\"}", http.StatusCreated)
	if paired["sizeBytes"] != float64(len("😀")) {
		t.Fatalf("paired %#v", paired)
	}
}

func TestGWVERS08_LargeDocumentsAccepted(t *testing.T) {
	fake := newFakeVersions(defaultDocLimit)
	srv := versionGateway(t, fake, defaultDocLimit, nil)
	created := postDoc(t, srv, `{"content":"one"}`, http.StatusCreated)
	id := created["id"].(string)

	newlines := strings.Repeat("\n", defaultDocLimit)
	nlBody := jsonEscapedContentBody(newlines)
	if len(nlBody) <= 1<<20 || len(nlBody) > 2*defaultDocLimit+4096 {
		t.Fatalf("newline body %d", len(nlBody))
	}
	next := postVersionBytes(t, srv, id, nlBody, http.StatusCreated)
	if next["sizeBytes"] != float64(defaultDocLimit) {
		t.Fatalf("newlines %#v", next["sizeBytes"])
	}

	lt := strings.Repeat("<", defaultDocLimit)
	ltBody := jsonRawContentBody(lt)
	if bytes.Contains(ltBody, []byte(`\u003c`)) {
		t.Fatal("request already escaped")
	}
	next = postVersionBytes(t, srv, id, ltBody, http.StatusCreated)
	if next["sizeBytes"] != float64(defaultDocLimit) {
		t.Fatalf("lt %#v", next["sizeBytes"])
	}
	if fake.lastBodyLen > 2*defaultDocLimit+4096 {
		t.Fatalf("forwarded body %d", fake.lastBodyLen)
	}
	if bytes.Contains(fake.lastBody, []byte(`\u003c`)) {
		t.Fatal("forwarded body escaped html")
	}
}

func TestGWVERS09_SizeLimit(t *testing.T) {
	limit := int64(100)
	fake := newFakeVersions(limit)
	srv := versionGateway(t, fake, limit, nil)
	created := postDoc(t, srv, `{"content":"one"}`, http.StatusCreated)
	id := created["id"].(string)
	hits := fake.hits.Load()
	bodyLimit := 2*limit + 4096

	overBody := append([]byte(`{"content":"a"}`), bytes.Repeat([]byte(" "), int(bodyLimit))...)
	resp := docCallBytes(t, srv, http.MethodPost, "/api/artifacts/"+id+"/versions", overBody, "", "assemble", "sess")
	assertStatusCode(t, resp, http.StatusRequestEntityTooLarge, "too_large")

	overContent := jsonRawContentBody(strings.Repeat("a", int(limit)+1))
	resp = docCallBytes(t, srv, http.MethodPost, "/api/artifacts/"+id+"/versions", overContent, "", "assemble", "sess")
	assertStatusCode(t, resp, http.StatusRequestEntityTooLarge, "too_large")
	if fake.hits.Load() != hits {
		t.Fatalf("artifacts hits %d", fake.hits.Load())
	}

	ok := postVersionBytes(t, srv, id, jsonRawContentBody(strings.Repeat("a", int(limit))), http.StatusCreated)
	if ok["sizeBytes"] != float64(limit) {
		t.Fatalf("at limit %#v", ok)
	}
}

func TestGWVERS09_CheckOrder(t *testing.T) {
	limit := int64(100)
	fake := newFakeVersions(limit)
	srv := versionGateway(t, fake, limit, nil)
	created := postDoc(t, srv, `{"content":"one"}`, http.StatusCreated)
	id := created["id"].(string)
	hits := fake.hits.Load()
	huge := append([]byte(`not json`), bytes.Repeat([]byte("x"), int(2*limit+4096))...)

	unauth := docCallBytes(t, srv, http.MethodPost, "/api/artifacts/"+id+"/versions", huge, "", "", "")
	assertStatusCode(t, unauth, http.StatusUnauthorized, "unauthenticated")

	noHeader := docCallBytes(t, srv, http.MethodPost, "/api/artifacts/"+id+"/versions", huge, "", "", "sess")
	assertStatusCode(t, noHeader, http.StatusForbidden, "forbidden")

	tooBig := docCallBytes(t, srv, http.MethodPost, "/api/artifacts/"+id+"/versions", huge, "", "assemble", "sess")
	assertStatusCode(t, tooBig, http.StatusRequestEntityTooLarge, "too_large")

	bad := docCall(t, srv, http.MethodPost, "/api/artifacts/"+id+"/versions", `not json`, "", "assemble", "sess")
	assertStatusCode(t, bad, http.StatusBadRequest, "invalid_request")
	if fake.hits.Load() != hits {
		t.Fatalf("artifacts hits %d", fake.hits.Load())
	}
}

func TestGWVERS10_PassThroughErrors(t *testing.T) {
	fake := newFakeVersions(defaultDocLimit)
	srv := versionGateway(t, fake, defaultDocLimit, nil)
	created := postDoc(t, srv, `{"content":"one"}`, http.StatusCreated)
	id := created["id"].(string)

	fake.nextStatus = http.StatusBadRequest
	fake.nextCode = "invalid_request"
	fake.nextMessage = "invalid request"
	resp := docCall(t, srv, http.MethodPost, "/api/artifacts/"+id+"/versions", `{"content":"two"}`, "", "assemble", "sess")
	assertExactDocError(t, resp, http.StatusBadRequest, "invalid_request", "invalid request")

	fake.nextStatus = http.StatusNotFound
	fake.nextCode = "not_found"
	fake.nextMessage = "not found"
	resp = docCall(t, srv, http.MethodPost, "/api/artifacts/"+id+"/versions", `{"content":"two"}`, "", "assemble", "sess")
	assertExactDocError(t, resp, http.StatusNotFound, "not_found", "not found")

	fake.nextStatus = http.StatusRequestEntityTooLarge
	fake.nextCode = "too_large"
	fake.nextMessage = "limit 50 bytes"
	resp = docCall(t, srv, http.MethodPost, "/api/artifacts/"+id+"/versions", `{"content":"two"}`, "", "assemble", "sess")
	assertExactDocError(t, resp, http.StatusRequestEntityTooLarge, "too_large", "limit 50 bytes")

	fake.nextStatus = http.StatusServiceUnavailable
	fake.nextCode = "storage_unavailable"
	fake.nextMessage = "storage unavailable"
	resp = docCall(t, srv, http.MethodPost, "/api/artifacts/"+id+"/versions", `{"content":"two"}`, "", "assemble", "sess")
	assertExactDocError(t, resp, http.StatusServiceUnavailable, "storage_unavailable", "storage unavailable")

	missing := docCall(t, srv, http.MethodGet, "/api/artifacts/00000000-0000-4000-8000-000000000099", "", "", "", "sess")
	assertExactDocError(t, missing, http.StatusNotFound, "not_found", "not found")
	badID := docCall(t, srv, http.MethodPost, "/api/artifacts/not-a-uuid/versions", `{"content":"two"}`, "", "assemble", "sess")
	assertExactDocError(t, badID, http.StatusNotFound, "not_found", "not found")
	unknownList := docCall(t, srv, http.MethodGet, "/api/artifacts/not-a-uuid/versions", "", "", "", "sess")
	assertExactDocError(t, unknownList, http.StatusNotFound, "not_found", "not found")
}

func TestGWVERS11_ArtifactsUnavailable(t *testing.T) {
	var logs bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logs, nil))
	secret := "do-not-log-this-content"

	down := artifacts.New("http://127.0.0.1:1")
	srv := docGatewayClient(t, down, defaultDocLimit, log)
	resp := docCall(t, srv, http.MethodPost, "/api/artifacts/"+docArtifactID+"/versions", `{"content":"`+secret+`"}`, "", "assemble", "sess")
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
	resp = docCall(t, srv500, http.MethodGet, "/api/artifacts/"+docArtifactID, "", "", "", "sess")
	assertStatusCode(t, resp, http.StatusServiceUnavailable, "unavailable")

	other503 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = io.WriteString(w, `{"error":{"code":"unavailable","message":"try later"}}`)
	}))
	t.Cleanup(other503.Close)
	srv503 := docGatewayClient(t, artifacts.New(other503.URL), defaultDocLimit, log)
	resp = docCall(t, srv503, http.MethodGet, "/api/artifacts/"+docArtifactID+"/versions", "", "", "", "sess")
	assertStatusCode(t, resp, http.StatusServiceUnavailable, "unavailable")
}

func TestGWVERS12_ExistingRoutesUnchanged(t *testing.T) {
	fake := newFakeVersions(defaultDocLimit)
	srv := versionGateway(t, fake, defaultDocLimit, nil)
	created := postDoc(t, srv, `{"content":"hello"}`, http.StatusCreated)
	id := created["id"].(string)
	got := getDoc(t, srv, "/api/artifacts/"+id+"/versions/1", http.StatusOK)
	assertSameVersion(t, got, created)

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

	ready, err := http.Get(srv.URL + "/readyz")
	if err != nil {
		t.Fatal(err)
	}
	defer ready.Body.Close()
	if ready.StatusCode != http.StatusOK {
		t.Fatalf("readyz %d", ready.StatusCode)
	}
}

type fakeVersions struct {
	mu          sync.Mutex
	limit       int64
	hits        atomic.Int64
	lastUser    string
	lastPath    string
	lastBody    []byte
	lastBodyLen int
	docs        map[string][]storedVersion
	nextStatus  int
	nextCode    string
	nextMessage string
}

type storedVersion struct {
	facts   map[string]any
	content []byte
}

func newFakeVersions(limit int64) *fakeVersions {
	return &fakeVersions{limit: limit, docs: map[string][]storedVersion{}}
}

func (f *fakeVersions) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.hits.Add(1)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastPath = r.URL.Path
	if f.nextStatus != 0 {
		status, code, message := f.nextStatus, f.nextCode, f.nextMessage
		f.nextStatus, f.nextCode, f.nextMessage = 0, "", ""
		writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
		return
	}
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/v1/artifacts":
		f.storeVersion(w, r, docArtifactID, 1)
	case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/v1/artifacts/") && strings.HasSuffix(r.URL.Path, "/versions"):
		id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/v1/artifacts/"), "/versions")
		rows, ok := f.docs[id]
		if !ok {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": map[string]string{"code": "not_found", "message": "not found"}})
			return
		}
		f.storeVersion(w, r, id, len(rows)+1)
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/artifacts/"):
		f.readVersion(w, r)
	default:
		http.NotFound(w, r)
	}
}

func (f *fakeVersions) storeVersion(w http.ResponseWriter, r *http.Request, id string, version int) {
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
		"id":          id,
		"version":     version,
		"typeId":      docTypeID,
		"typeVersion": 1,
		"mediaType":   "text/markdown",
		"sizeBytes":   len(body.Content),
		"sha256":      hex.EncodeToString(sum[:]),
		"createdBy":   f.lastUser,
		"createdAt":   "2026-12-08T12:00:00Z",
	}
	f.docs[id] = append(f.docs[id], storedVersion{facts: facts, content: []byte(body.Content)})
	writeJSON(w, http.StatusCreated, facts)
}

func (f *fakeVersions) readVersion(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/v1/artifacts/")
	if rest == "" || strings.Contains(rest, "/") && !strings.Contains(rest, "/versions") {
		http.NotFound(w, r)
		return
	}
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
	if tail == "" || tail == "/" {
		out := make([]map[string]any, 0, len(rows))
		for i := len(rows) - 1; i >= 0; i-- {
			out = append(out, rows[i].facts)
		}
		writeJSON(w, http.StatusOK, map[string]any{"versions": out})
		return
	}
	version := strings.TrimPrefix(tail, "/")
	raw := strings.HasSuffix(version, "/raw")
	version = strings.TrimSuffix(version, "/raw")
	n := 0
	for _, c := range version {
		if c < '0' || c > '9' {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": map[string]string{"code": "invalid_request", "message": "invalid request"}})
			return
		}
		n = n*10 + int(c-'0')
	}
	if n < 1 || n > len(rows) {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": map[string]string{"code": "not_found", "message": "not found"}})
		return
	}
	if raw {
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(rows[n-1].content)
		return
	}
	writeJSON(w, http.StatusOK, rows[n-1].facts)
}

func versionGateway(t *testing.T, fake *fakeVersions, limit int64, log *slog.Logger) *httptest.Server {
	t.Helper()
	up := httptest.NewServer(fake)
	t.Cleanup(up.Close)
	return docGatewayClient(t, artifacts.New(up.URL), limit, log)
}

func postVersion(t *testing.T, srv *httptest.Server, id, body string, want int) map[string]any {
	t.Helper()
	resp := docCall(t, srv, http.MethodPost, "/api/artifacts/"+id+"/versions", body, "", "assemble", "sess")
	return readJSON(t, resp, want)
}

func postVersionBytes(t *testing.T, srv *httptest.Server, id string, body []byte, want int) map[string]any {
	t.Helper()
	resp := docCallBytes(t, srv, http.MethodPost, "/api/artifacts/"+id+"/versions", body, "", "assemble", "sess")
	return readJSON(t, resp, want)
}

func versionRows(t *testing.T, body map[string]any) []map[string]any {
	t.Helper()
	raw, ok := body["versions"].([]any)
	if !ok {
		t.Fatalf("versions %#v", body)
	}
	out := make([]map[string]any, 0, len(raw))
	for _, row := range raw {
		item, ok := row.(map[string]any)
		if !ok {
			t.Fatalf("row %#v", row)
		}
		out = append(out, item)
	}
	return out
}
