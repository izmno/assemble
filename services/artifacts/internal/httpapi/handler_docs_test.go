package httpapi_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/artifacts/internal/docs"    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/artifacts/internal/httpapi" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/artifacts/internal/store"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/artifacts/internal/types"   // pragma: allowlist secret
)

func TestARTDOC01_AddArtifact(t *testing.T) {
	h, _, _ := newDocsHandler(t, httpapi.Limits{}, nil, nil)
	created := postArtifact(t, h, "5b1e", `{"content":"# Spec\n"}`, http.StatusCreated)
	if created["version"] != 1.0 || created["mediaType"] != "text/markdown" || created["sizeBytes"] != 7.0 || created["createdBy"] != "5b1e" {
		t.Fatalf("created %#v", created)
	}
	sum := sha256.Sum256([]byte("# Spec\n"))
	if created["sha256"] != hex.EncodeToString(sum[:]) {
		t.Fatalf("sha256 %#v", created["sha256"])
	}
	id, _ := created["id"].(string)
	if id == "" {
		t.Fatal("missing id")
	}
	if _, err := time.Parse(time.RFC3339Nano, created["createdAt"].(string)); err != nil {
		if _, err2 := time.Parse(time.RFC3339, created["createdAt"].(string)); err2 != nil {
			t.Fatal(err)
		}
	}
	assertNineFields(t, created)
}

func TestARTDOC02_DefaultType(t *testing.T) {
	h, _, _ := newDocsHandler(t, httpapi.Limits{}, nil, nil)
	created := postArtifact(t, h, "5b1e", `{"content":"hello"}`, http.StatusCreated)
	if created["typeId"] != types.BuiltinID || created["typeVersion"] != 1.0 {
		t.Fatalf("default type %#v", created)
	}
}

func TestARTDOC03_ChosenType(t *testing.T) {
	h, _, _ := newDocsHandler(t, httpapi.Limits{}, nil, nil)
	typ := postType(t, h, "5b1e", `{"name":"notes","kind":"markdown"}`, http.StatusCreated)
	id := typ["id"].(string)
	without := postArtifact(t, h, "5b1e", `{"content":"a","typeId":"`+id+`"}`, http.StatusCreated)
	with := postArtifact(t, h, "5b1e", `{"content":"b","typeId":"`+id+`","typeVersion":1}`, http.StatusCreated)
	if without["typeId"] != id || without["typeVersion"] != 1.0 || with["typeId"] != id || with["typeVersion"] != 1.0 {
		t.Fatalf("chosen %#v %#v", without, with)
	}
}

func TestARTDOC04_UnknownType(t *testing.T) {
	h, db, blob := newDocsHandler(t, httpapi.Limits{}, nil, nil)
	typ := postType(t, h, "5b1e", `{"name":"notes","kind":"markdown"}`, http.StatusCreated)
	id := typ["id"].(string)
	assertError(t, do(t, h, http.MethodPost, "/v1/artifacts", `{"content":"a","typeId":"`+id+`","typeVersion":2}`, "5b1e"), http.StatusNotFound, "not_found")
	assertError(t, do(t, h, http.MethodPost, "/v1/artifacts", `{"content":"a","typeId":"00000000-0000-4000-8000-000000000099"}`, "5b1e"), http.StatusNotFound, "not_found")
	assertError(t, do(t, h, http.MethodPost, "/v1/artifacts", `{"content":"a","typeId":"a3c0"}`, "5b1e"), http.StatusNotFound, "not_found")
	if n := countVersions(t, db); n != 0 {
		t.Fatalf("stored %d", n)
	}
	if blob.Len() != 0 {
		t.Fatalf("objects %d", blob.Len())
	}
}

func TestARTDOC05_RequestCheck(t *testing.T) {
	h, db, blob := newDocsHandler(t, httpapi.Limits{}, nil, nil)
	assertError(t, do(t, h, http.MethodPost, "/v1/artifacts", `{"content":"a"}`, ""), http.StatusBadRequest, "invalid_request")
	assertError(t, do(t, h, http.MethodPost, "/v1/artifacts", `{"content":"a"}`, "   "), http.StatusBadRequest, "invalid_request")
	assertError(t, do(t, h, http.MethodPost, "/v1/artifacts", `{"content":"a"}`, strings.Repeat("a", 65)), http.StatusBadRequest, "invalid_request")
	assertError(t, do(t, h, http.MethodPost, "/v1/artifacts", `not json`, "5b1e"), http.StatusBadRequest, "invalid_request")
	assertError(t, do(t, h, http.MethodPost, "/v1/artifacts", `{"content":"a","extra":1}`, "5b1e"), http.StatusBadRequest, "invalid_request")
	assertError(t, do(t, h, http.MethodPost, "/v1/artifacts", `{"content":"a","typeVersion":1}`, "5b1e"), http.StatusBadRequest, "invalid_request")
	assertError(t, do(t, h, http.MethodPost, "/v1/artifacts", `{"content":"a","typeId":"`+types.BuiltinID+`","typeVersion":0}`, "5b1e"), http.StatusBadRequest, "invalid_request")
	assertError(t, do(t, h, http.MethodPost, "/v1/artifacts", `{"content":"a","typeId":"`+types.BuiltinID+`","typeVersion":1.5}`, "5b1e"), http.StatusBadRequest, "invalid_request")
	if n := countVersions(t, db); n != 0 || blob.Len() != 0 {
		t.Fatalf("stored versions %d objects %d", n, blob.Len())
	}
}

func TestARTDOC06_KindCheck(t *testing.T) {
	h, db, blob := newDocsHandler(t, httpapi.Limits{}, nil, nil)
	id := "00000000-0000-4000-8000-0000000000aa"
	_, err := db.Exec(`INSERT INTO artifacts_types (id, name, kind, version, media_type, max_bytes, created_by, created_at)
		VALUES (?, 'pdf-type', 'pdf', 1, 'application/pdf', NULL, '5b1e', '2026-12-25 00:00:00.000000')`, id)
	if err != nil {
		t.Fatal(err)
	}
	assertError(t, do(t, h, http.MethodPost, "/v1/artifacts", `{"content":"a","typeId":"`+id+`"}`, "5b1e"), http.StatusBadRequest, "unsupported_kind")
	if n := countVersions(t, db); n != 0 || blob.Len() != 0 {
		t.Fatalf("stored versions %d objects %d", n, blob.Len())
	}
}

func TestARTDOC07_ContentCheck(t *testing.T) {
	h, db, blob := newDocsHandler(t, httpapi.Limits{}, nil, nil)
	assertError(t, do(t, h, http.MethodPost, "/v1/artifacts", `{}`, "5b1e"), http.StatusBadRequest, "invalid_request")
	assertError(t, do(t, h, http.MethodPost, "/v1/artifacts", `{"content":null}`, "5b1e"), http.StatusBadRequest, "invalid_request")
	assertError(t, do(t, h, http.MethodPost, "/v1/artifacts", `{"content":""}`, "5b1e"), http.StatusBadRequest, "invalid_request")
	assertError(t, do(t, h, http.MethodPost, "/v1/artifacts", `{"content":1}`, "5b1e"), http.StatusBadRequest, "invalid_request")
	assertError(t, doBytes(t, h, http.MethodPost, "/v1/artifacts", []byte("{\"content\":\"\xff\"}"), "5b1e"), http.StatusBadRequest, "invalid_request")
	assertError(t, do(t, h, http.MethodPost, "/v1/artifacts", "{\"content\":\"\\ud800\"}", "5b1e"), http.StatusBadRequest, "invalid_request")
	if n := countVersions(t, db); n != 0 || blob.Len() != 0 {
		t.Fatalf("stored versions %d objects %d", n, blob.Len())
	}
	one := postArtifact(t, h, "5b1e", `{"content":"x"}`, http.StatusCreated)
	if one["sizeBytes"] != 1.0 {
		t.Fatalf("one byte %#v", one)
	}
	spaces := postArtifact(t, h, "5b1e", `{"content":"   "}`, http.StatusCreated)
	if spaces["sizeBytes"] != 3.0 {
		t.Fatalf("spaces %#v", spaces)
	}
}

func TestARTDOC08_SizeLimit(t *testing.T) {
	h, _, _ := newDocsHandler(t, httpapi.Limits{}, nil, nil)
	typ := postType(t, h, "5b1e", `{"name":"capped","kind":"markdown","maxBytes":200000}`, http.StatusCreated)
	id := typ["id"].(string)
	okBody := `{"content":"` + strings.Repeat("a", 200000) + `","typeId":"` + id + `"}`
	created := postArtifact(t, h, "5b1e", okBody, http.StatusCreated)
	if created["sizeBytes"] != 200000.0 {
		t.Fatalf("at limit %#v", created)
	}
	over := do(t, h, http.MethodPost, "/v1/artifacts", `{"content":"`+strings.Repeat("a", 200001)+`","typeId":"`+id+`"}`, "5b1e")
	assertError(t, over, http.StatusRequestEntityTooLarge, "too_large")
	if !strings.Contains(over.Body.String(), "200000") {
		t.Fatalf("message %s", over.Body.String())
	}
}

func TestARTDOC08_BodyLimit(t *testing.T) {
	h, db, blob := newDocsHandler(t, httpapi.Limits{MaxArtifactBytes: 100, MaxTypeBytes: 1048576}, nil, nil)
	bodyLimit := 2*100 + 4096
	tooBig := `{"content":"a"}` + strings.Repeat(" ", bodyLimit)
	rec := do(t, h, http.MethodPost, "/v1/artifacts", tooBig, "5b1e")
	assertError(t, rec, http.StatusRequestEntityTooLarge, "too_large")
	if !strings.Contains(rec.Body.String(), "100") {
		t.Fatalf("global limit %s", rec.Body.String())
	}
	if n := countVersions(t, db); n != 0 || blob.Len() != 0 {
		t.Fatalf("stored after body limit")
	}
}

func TestARTDOC09_ReadFacts(t *testing.T) {
	h, _, _ := newDocsHandler(t, httpapi.Limits{}, nil, nil)
	created := postArtifact(t, h, "5b1e", `{"content":"# Spec\n"}`, http.StatusCreated)
	id := created["id"].(string)
	rec := do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/1", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d %s", rec.Code, rec.Body.String())
	}
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	assertSameVersion(t, got, created)
}

func TestARTDOC10_ReadRaw(t *testing.T) {
	h, _, _ := newDocsHandler(t, httpapi.Limits{}, nil, nil)
	content := "a\r\n\tbé"
	body, _ := json.Marshal(map[string]string{"content": content})
	created := postArtifact(t, h, "5b1e", string(body), http.StatusCreated)
	id := created["id"].(string)
	rec := do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/1/raw", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Content-Type") != "text/markdown; charset=utf-8" {
		t.Fatalf("content-type %q", rec.Header().Get("Content-Type"))
	}
	raw := rec.Body.Bytes()
	if string(raw) != content {
		t.Fatalf("raw %q", raw)
	}
	sum := sha256.Sum256(raw)
	if created["sha256"] != hex.EncodeToString(sum[:]) || created["sizeBytes"] != float64(len(raw)) {
		t.Fatalf("facts %#v len %d", created, len(raw))
	}
}

func TestARTDOC11_UnknownVersion(t *testing.T) {
	h, _, _ := newDocsHandler(t, httpapi.Limits{}, nil, nil)
	created := postArtifact(t, h, "5b1e", `{"content":"hello"}`, http.StatusCreated)
	id := created["id"].(string)
	for _, path := range []string{
		"/v1/artifacts/" + id + "/versions/2",
		"/v1/artifacts/" + id + "/versions/0",
		"/v1/artifacts/" + id + "/versions/4294967297",
		"/v1/artifacts/00000000-0000-4000-8000-000000000099/versions/1",
		"/v1/artifacts/not-a-uuid/versions/1",
		"/v1/artifacts/" + id + "/versions/2/raw",
		"/v1/artifacts/" + id + "/versions/0/raw",
		"/v1/artifacts/" + id + "/versions/4294967297/raw",
		"/v1/artifacts/00000000-0000-4000-8000-000000000099/versions/1/raw",
		"/v1/artifacts/not-a-uuid/versions/1/raw",
	} {
		assertError(t, do(t, h, http.MethodGet, path, "", ""), http.StatusNotFound, "not_found")
	}
	assertError(t, do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/one", "", ""), http.StatusBadRequest, "invalid_request")
	assertError(t, do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/one/raw", "", ""), http.StatusBadRequest, "invalid_request")
}

func TestARTDOC12_StorageUnreachable(t *testing.T) {
	h, db, blob := newDocsHandler(t, httpapi.Limits{}, nil, nil)
	created := postArtifact(t, h, "5b1e", `{"content":"kept"}`, http.StatusCreated)
	id := created["id"].(string)
	blob.Fail(errors.New("connection refused"))
	assertError(t, do(t, h, http.MethodPost, "/v1/artifacts", `{"content":"new"}`, "5b1e"), http.StatusServiceUnavailable, "storage_unavailable")
	if n := countVersions(t, db); n != 1 {
		t.Fatalf("versions %d", n)
	}
	rec := do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/1", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("facts %d %s", rec.Code, rec.Body.String())
	}
	assertError(t, do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/1/raw", "", ""), http.StatusServiceUnavailable, "storage_unavailable")
}

func TestARTDOC13_ConcurrentAttempts(t *testing.T) {
	var n atomic.Int32
	wrap := func(inner docs.Store) docs.Store {
		return failEverySecond{inner: inner, n: &n}
	}
	h, db, blob := newDocsHandler(t, httpapi.Limits{}, wrap, nil)
	const total = 20
	type result struct {
		code int
		body map[string]any
		raw  string
	}
	out := make([]result, total)
	var wg sync.WaitGroup
	for i := 0; i < total; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			content := fmt.Sprintf("artifact-%d", i)
			rec := do(t, h, http.MethodPost, "/v1/artifacts", `{"content":"`+content+`"}`, "5b1e")
			out[i].code = rec.Code
			out[i].raw = content
			if rec.Code == http.StatusCreated {
				_ = json.Unmarshal(rec.Body.Bytes(), &out[i].body)
			} else {
				var errBody struct {
					Error struct {
						Code string `json:"code"`
					} `json:"error"`
				}
				_ = json.Unmarshal(rec.Body.Bytes(), &errBody)
				if errBody.Error.Code != "internal" {
					out[i].body = map[string]any{"code": errBody.Error.Code}
				}
			}
		}(i)
	}
	wg.Wait()
	stored := 0
	for i, row := range out {
		if row.code == http.StatusCreated {
			stored++
			id := row.body["id"].(string)
			rec := do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/1/raw", "", "")
			if rec.Code != http.StatusOK || rec.Body.String() != row.raw {
				t.Fatalf("artifact %d raw %d %q", i, rec.Code, rec.Body.String())
			}
			continue
		}
		if row.code != http.StatusInternalServerError {
			t.Fatalf("failed %d status %d %#v", i, row.code, row.body)
		}
	}
	if stored != 10 {
		t.Fatalf("stored %d", stored)
	}
	if countVersions(t, db) != 10 {
		t.Fatalf("db versions %d", countVersions(t, db))
	}
	if blob.Len() != 10 {
		t.Fatalf("objects %d", blob.Len())
	}
}

func TestARTDOC14_VersionsDoNotChange(t *testing.T) {
	h, _, _ := newDocsHandler(t, httpapi.Limits{}, nil, nil)
	created := postArtifact(t, h, "5b1e", `{"content":"keep"}`, http.StatusCreated)
	id := created["id"].(string)
	before := do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/1/raw", "", "")
	for _, method := range []string{http.MethodPut, http.MethodPatch, http.MethodDelete} {
		rec := do(t, h, method, "/v1/artifacts/"+id+"/versions/1", `{"content":"other"}`, "5b1e")
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("%s status %d %s", method, rec.Code, rec.Body.String())
		}
	}
	after := do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/1/raw", "", "")
	if before.Body.String() != after.Body.String() || after.Body.String() != "keep" {
		t.Fatalf("changed %q -> %q", before.Body.String(), after.Body.String())
	}
}

func TestARTDOC_RepeatStoresSecondArtifact(t *testing.T) {
	h, _, _ := newDocsHandler(t, httpapi.Limits{}, nil, nil)
	a := postArtifact(t, h, "5b1e", `{"content":"same"}`, http.StatusCreated)
	b := postArtifact(t, h, "5b1e", `{"content":"same"}`, http.StatusCreated)
	if a["id"] == b["id"] {
		t.Fatalf("repeat reused id %v", a["id"])
	}
}

func TestARTDOC_EffectiveLimitUsesGlobalWhenSmaller(t *testing.T) {
	h, _, _ := newDocsHandler(t, httpapi.Limits{MaxArtifactBytes: 8, MaxTypeBytes: 1048576}, nil, nil)
	assertError(t, do(t, h, http.MethodPost, "/v1/artifacts", `{"content":"123456789"}`, "5b1e"), http.StatusRequestEntityTooLarge, "too_large")
	postArtifact(t, h, "5b1e", `{"content":"12345678"}`, http.StatusCreated)
}

func newDocsHandler(t *testing.T, limits httpapi.Limits, wrap func(docs.Store) docs.Store, blob *memBlob) (http.Handler, *sql.DB, *memBlob) {
	t.Helper()
	dsn := emptyTypesDB(t)
	if err := store.Migrate(dsn); err != nil {
		t.Fatal(err)
	}
	db := openMigrated(t, dsn)
	if blob == nil {
		blob = newMemBlob()
	}
	var versions docs.Store = store.NewVersions(db)
	if wrap != nil {
		versions = wrap(versions)
	}
	h := httpapi.Router(httpapi.New(db, blob, store.NewTypes(db), versions, limits, func() bool { return true }, nil))
	return h, db, blob
}

func postArtifact(t *testing.T, h http.Handler, user, body string, want int) map[string]any {
	t.Helper()
	rec := do(t, h, http.MethodPost, "/v1/artifacts", body, user)
	if rec.Code != want {
		t.Fatalf("status %d want %d body %s", rec.Code, want, rec.Body.String())
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func doBytes(t *testing.T, h http.Handler, method, path string, body []byte, user string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if user != "" {
		req.Header.Set("X-User-Id", user)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func countVersions(t *testing.T, db *sql.DB) int {
	t.Helper()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM artifacts_versions`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func assertNineFields(t *testing.T, row map[string]any) {
	t.Helper()
	for _, k := range []string{"id", "version", "typeId", "typeVersion", "mediaType", "sizeBytes", "sha256", "createdBy", "createdAt"} {
		if _, ok := row[k]; !ok {
			t.Fatalf("missing %s in %#v", k, row)
		}
	}
	if len(row) != 9 {
		t.Fatalf("fields %#v", row)
	}
}

func assertSameVersion(t *testing.T, got, want map[string]any) {
	t.Helper()
	assertNineFields(t, got)
	assertNineFields(t, want)
	for _, k := range []string{"id", "version", "typeId", "typeVersion", "mediaType", "sizeBytes", "sha256", "createdBy", "createdAt"} {
		if fmt.Sprint(got[k]) != fmt.Sprint(want[k]) {
			t.Fatalf("%s: got %#v want %#v", k, got[k], want[k])
		}
	}
}

type memBlob struct {
	mu   sync.Mutex
	data map[string][]byte
	err  error
	gets atomic.Int32
}

func newMemBlob() *memBlob {
	return &memBlob{data: map[string][]byte{}}
}

func (m *memBlob) Ping(context.Context) error { return m.err }

func (m *memBlob) Put(_ context.Context, key string, body []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return m.err
	}
	cp := append([]byte(nil), body...)
	m.data[key] = cp
	return nil
}

func (m *memBlob) Get(_ context.Context, key string) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.gets.Add(1)
	if m.err != nil {
		return nil, m.err
	}
	body, ok := m.data[key]
	if !ok {
		return nil, errors.New("missing object")
	}
	return append([]byte(nil), body...), nil
}

func (m *memBlob) Delete(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.data, key)
	return nil
}

func (m *memBlob) Fail(err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.err = err
}

func (m *memBlob) Len() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.data)
}

type failEverySecond struct {
	inner docs.Store
	n     *atomic.Int32
}

func (f failEverySecond) Insert(ctx context.Context, v docs.VersionFacts) error {
	if f.n.Add(1)%2 == 0 {
		return errors.New("insert failed")
	}
	return f.inner.Insert(ctx, v)
}

func (f failEverySecond) Get(ctx context.Context, artifactID string, version int) (docs.VersionFacts, error) {
	return f.inner.Get(ctx, artifactID, version)
}

func (f failEverySecond) Latest(ctx context.Context, artifactID string) (docs.VersionFacts, error) {
	return f.inner.Latest(ctx, artifactID)
}

func (f failEverySecond) List(ctx context.Context, artifactID string) ([]docs.VersionFacts, error) {
	return f.inner.List(ctx, artifactID)
}

func (f failEverySecond) Append(ctx context.Context, v docs.VersionFacts) (docs.VersionFacts, error) {
	return f.inner.Append(ctx, v)
}
