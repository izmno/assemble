package httpapi_test

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Izmno/assemble/services/artifacts/internal/httpapi" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/artifacts/internal/store"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/artifacts/internal/types"   // pragma: allowlist secret
)

func TestARTTYPE01_AddType(t *testing.T) {
	h := newTypesHandler(t, httpapi.Limits{})
	created := postType(t, h, "5b1e", `{"name":" spec-markdown ","kind":"markdown","maxBytes":200000}`, http.StatusCreated)
	if created["name"] != "spec-markdown" || created["version"] != 1.0 || created["mediaType"] != "text/markdown" {
		t.Fatalf("created %#v", created)
	}
	if created["maxBytes"] != 200000.0 || created["createdBy"] != "5b1e" || created["kind"] != "markdown" {
		t.Fatalf("fields %#v", created)
	}
	id, _ := created["id"].(string)
	if id == "" || id == types.BuiltinID {
		t.Fatalf("id %q", id)
	}
	if _, err := time.Parse(time.RFC3339Nano, created["createdAt"].(string)); err != nil {
		if _, err2 := time.Parse(time.RFC3339, created["createdAt"].(string)); err2 != nil {
			t.Fatal(err)
		}
	}
	assertEightFields(t, created)
}

func TestARTTYPE02_AnyCallerCanAdd(t *testing.T) {
	h := newTypesHandler(t, httpapi.Limits{})
	a := postType(t, h, "5b1e", `{"name":"alpha","kind":"markdown"}`, http.StatusCreated)
	b := postType(t, h, "77aa", `{"name":"beta","kind":"markdown"}`, http.StatusCreated)
	if a["createdBy"] != "5b1e" || b["createdBy"] != "77aa" {
		t.Fatalf("createdBy %#v %#v", a, b)
	}
	for _, row := range []map[string]any{a, b} {
		raw, _ := json.Marshal(row)
		if bytes.Contains(raw, []byte("agent")) || bytes.Contains(raw, []byte("human")) {
			t.Fatalf("role leaked %s", raw)
		}
	}
}

func TestARTTYPE03_CallerRequired(t *testing.T) {
	h := newTypesHandler(t, httpapi.Limits{})
	before := listTypes(t, h)
	assertError(t, do(t, h, http.MethodPost, "/v1/types", `{"name":"ok","kind":"markdown"}`, ""), http.StatusBadRequest, "invalid_request")
	assertError(t, do(t, h, http.MethodPost, "/v1/types", `{"name":"ok","kind":"markdown"}`, "   "), http.StatusBadRequest, "invalid_request")
	assertError(t, do(t, h, http.MethodPost, "/v1/types", `{"name":"ok","kind":"markdown"}`, strings.Repeat("a", 65)), http.StatusBadRequest, "invalid_request")
	if got := listTypes(t, h); len(got) != len(before) {
		t.Fatalf("list changed %d -> %d", len(before), len(got))
	}
	ok := postType(t, h, "  "+strings.Repeat("b", 64)+"  ", `{"name":"ok","kind":"markdown"}`, http.StatusCreated)
	if ok["createdBy"] != strings.Repeat("b", 64) {
		t.Fatalf("trimmed caller %#v", ok)
	}
}

func TestARTTYPE04_NameCheck(t *testing.T) {
	h := newTypesHandler(t, httpapi.Limits{})
	before := listTypes(t, h)
	cases := []string{
		`{"kind":"markdown"}`,
		`{"name":null,"kind":"markdown"}`,
		`{"name":"   ","kind":"markdown"}`,
		`{"name":"` + strings.Repeat("n", 65) + `","kind":"markdown"}`,
	}
	for _, body := range cases {
		assertError(t, do(t, h, http.MethodPost, "/v1/types", body, "5b1e"), http.StatusBadRequest, "invalid_request")
	}
	if got := listTypes(t, h); len(got) != len(before) {
		t.Fatalf("list changed")
	}
	name64 := strings.Repeat("n", 64)
	created := postType(t, h, "5b1e", `{"name":"`+name64+`","kind":"markdown"}`, http.StatusCreated)
	if created["name"] != name64 || utf8.RuneCountInString(created["name"].(string)) != 64 {
		t.Fatalf("64 %#v", created)
	}
}

func TestARTTYPE05_NamesUnique(t *testing.T) {
	h := newTypesHandler(t, httpapi.Limits{})
	assertError(t, do(t, h, http.MethodPost, "/v1/types", `{"name":"Markdown","kind":"markdown"}`, "5b1e"), http.StatusConflict, "name_taken")
	postType(t, h, "5b1e", `{"name":"Notes","kind":"markdown"}`, http.StatusCreated)
	assertError(t, do(t, h, http.MethodPost, "/v1/types", `{"name":" notes ","kind":"markdown"}`, "77aa"), http.StatusConflict, "name_taken")
	postType(t, h, "5b1e", `{"name":"cafe","kind":"markdown"}`, http.StatusCreated)
	postType(t, h, "5b1e", `{"name":"café","kind":"markdown"}`, http.StatusCreated)

	var wg sync.WaitGroup
	codes := make([]int, 2)
	bodies := []string{`{"name":"race","kind":"markdown"}`, `{"name":"RACE","kind":"markdown"}`}
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			rec := do(t, h, http.MethodPost, "/v1/types", bodies[i], "5b1e")
			codes[i] = rec.Code
		}(i)
	}
	wg.Wait()
	got := map[int]int{}
	for _, c := range codes {
		got[c]++
	}
	if got[http.StatusCreated] != 1 || got[http.StatusConflict] != 1 {
		t.Fatalf("race %v", codes)
	}
}

func TestARTTYPE06_KindCheck(t *testing.T) {
	h := newTypesHandler(t, httpapi.Limits{})
	assertError(t, do(t, h, http.MethodPost, "/v1/types", `{"name":"pdf-type","kind":"pdf"}`, "5b1e"), http.StatusBadRequest, "invalid_request")
	assertError(t, do(t, h, http.MethodPost, "/v1/types", `{"name":"no-kind"}`, "5b1e"), http.StatusBadRequest, "invalid_request")
	assertError(t, do(t, h, http.MethodPost, "/v1/types", `{"name":"`+strings.Repeat("n", 65)+`","kind":"pdf"}`, "5b1e"), http.StatusBadRequest, "invalid_request")
	assertError(t, do(t, h, http.MethodPost, "/v1/types", `{"name":"pdf-limit","kind":"pdf","maxBytes":0}`, "5b1e"), http.StatusBadRequest, "invalid_request")
}

func TestARTTYPE07_LimitOfAType(t *testing.T) {
	h := newTypesHandler(t, httpapi.Limits{})
	for _, body := range []string{
		`{"name":"z","kind":"markdown","maxBytes":0}`,
		`{"name":"z","kind":"markdown","maxBytes":-1}`,
		`{"name":"z","kind":"markdown","maxBytes":1.5}`,
		`{"name":"z","kind":"markdown","maxBytes":"10"}`,
	} {
		assertError(t, do(t, h, http.MethodPost, "/v1/types", body, "5b1e"), http.StatusBadRequest, "invalid_request")
	}
	one := postType(t, h, "5b1e", `{"name":"one","kind":"markdown","maxBytes":1}`, http.StatusCreated)
	if one["maxBytes"] != 1.0 {
		t.Fatalf("one %#v", one)
	}
	omitted := postType(t, h, "5b1e", `{"name":"omitted","kind":"markdown"}`, http.StatusCreated)
	if omitted["maxBytes"] != nil {
		t.Fatalf("omitted %#v", omitted)
	}
	n := postType(t, h, "5b1e", `{"name":"null-limit","kind":"markdown","maxBytes":null}`, http.StatusCreated)
	if n["maxBytes"] != nil {
		t.Fatalf("null %#v", n)
	}
}

func TestARTTYPE08_LimitAboveGlobal(t *testing.T) {
	h := newTypesHandler(t, httpapi.Limits{MaxArtifactBytes: 10485760, MaxTypeBytes: 1048576})
	assertError(t, do(t, h, http.MethodPost, "/v1/types", `{"name":"big","kind":"markdown","maxBytes":10485761}`, "5b1e"), http.StatusBadRequest, "limit_above_global")
	ok := postType(t, h, "5b1e", `{"name":"exact","kind":"markdown","maxBytes":10485760}`, http.StatusCreated)
	if ok["maxBytes"] != 10485760.0 {
		t.Fatalf("exact %#v", ok)
	}
}

func TestARTTYPE09_BodyCheck(t *testing.T) {
	h := newTypesHandler(t, httpapi.Limits{MaxArtifactBytes: 10485760, MaxTypeBytes: 1048576})
	assertError(t, do(t, h, http.MethodPost, "/v1/types", `not json`, "5b1e"), http.StatusBadRequest, "invalid_request")
	assertError(t, do(t, h, http.MethodPost, "/v1/types", `{"name":"x","kind":"markdown","extra":1}`, "5b1e"), http.StatusBadRequest, "invalid_request")
	body := `{"name":"ok","kind":"markdown"}`
	body += strings.Repeat(" ", 1048577-len(body))
	assertError(t, do(t, h, http.MethodPost, "/v1/types", body, "5b1e"), http.StatusBadRequest, "invalid_request")
}

func TestARTTYPE10_ListTypes(t *testing.T) {
	h := newTypesHandler(t, httpapi.Limits{})
	postType(t, h, "5b1e", `{"name":"spec-markdown","kind":"markdown"}`, http.StatusCreated)
	postType(t, h, "5b1e", `{"name":"Notes","kind":"markdown"}`, http.StatusCreated)
	got := listTypes(t, h)
	names := make([]string, 0, len(got))
	for _, row := range got {
		names = append(names, row["name"].(string))
		assertEightFields(t, row)
	}
	want := []string{"html", "markdown", "Notes", "pdf", "spec-markdown"}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Fatalf("names %v", names)
	}
}

func TestARTTYPE11_ReadOneType(t *testing.T) {
	h := newTypesHandler(t, httpapi.Limits{})
	created := postType(t, h, "5b1e", `{"name":" spec-markdown ","kind":"markdown","maxBytes":200000}`, http.StatusCreated)
	id := created["id"].(string)
	rec := do(t, h, http.MethodGet, "/v1/types/"+id, "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d %s", rec.Code, rec.Body.String())
	}
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	assertSameType(t, got, created)
}

func TestARTTYPE12_UnknownType(t *testing.T) {
	h := newTypesHandler(t, httpapi.Limits{})
	assertError(t, do(t, h, http.MethodGet, "/v1/types/7a31", "", ""), http.StatusNotFound, "not_found")
	assertError(t, do(t, h, http.MethodGet, "/v1/types/00000000-0000-4000-8000-000000000099", "", ""), http.StatusNotFound, "not_found")
}

func TestARTTYPE13_BuiltinType(t *testing.T) {
	dsn := emptyTypesDB(t)
	if err := store.Migrate(dsn); err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(dsn); err != nil {
		t.Fatal(err)
	}
	db := openMigrated(t, dsn)
	h := httpapi.Router(httpapi.New(db, stubBucket{}, store.NewTypes(db), store.NewVersions(db), httpapi.Limits{}, func() bool { return true }, nil))
	got := listTypes(t, h)
	if len(got) != 3 {
		t.Fatalf("list %#v", got)
	}
	byID := map[string]map[string]any{}
	for _, row := range got {
		byID[row["id"].(string)] = row
	}
	md := byID[types.BuiltinID]
	if md["name"] != "markdown" || md["version"] != 1.0 || md["maxBytes"] != nil || md["createdBy"] != nil {
		t.Fatalf("built-in markdown %#v", md)
	}
	html := byID[types.BuiltinHTMLID]
	if html["name"] != "html" || html["kind"] != "html" || html["mediaType"] != "text/html" || html["version"] != 1.0 || html["maxBytes"] != nil || html["createdBy"] != nil {
		t.Fatalf("built-in html %#v", html)
	}
	pdf := byID[types.BuiltinPDFID]
	if pdf["name"] != "pdf" || pdf["kind"] != "pdf" || pdf["mediaType"] != "application/pdf" || pdf["version"] != 1.0 || pdf["maxBytes"] != nil || pdf["createdBy"] != nil {
		t.Fatalf("built-in pdf %#v", pdf)
	}
}

func TestARTTYPE14_TypesDoNotChange(t *testing.T) {
	h := newTypesHandler(t, httpapi.Limits{})
	before := getType(t, h, types.BuiltinID)
	for _, method := range []string{http.MethodPatch, http.MethodPut, http.MethodDelete} {
		rec := do(t, h, method, "/v1/types/"+types.BuiltinID, `{"name":"other"}`, "5b1e")
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("%s status %d %s", method, rec.Code, rec.Body.String())
		}
	}
	after := getType(t, h, types.BuiltinID)
	assertSameType(t, before, after)
}

func TestARTTYPE_LoweredGlobalLimitReturnsStored(t *testing.T) {
	dsn := emptyTypesDB(t)
	if err := store.Migrate(dsn); err != nil {
		t.Fatal(err)
	}
	db := openMigrated(t, dsn)
	high := httpapi.Router(httpapi.New(db, stubBucket{}, store.NewTypes(db), store.NewVersions(db), httpapi.Limits{MaxArtifactBytes: 1000, MaxTypeBytes: 1048576}, func() bool { return true }, nil))
	created := postType(t, high, "5b1e", `{"name":"kept","kind":"markdown","maxBytes":100}`, http.StatusCreated)
	low := httpapi.Router(httpapi.New(db, stubBucket{}, store.NewTypes(db), store.NewVersions(db), httpapi.Limits{MaxArtifactBytes: 50, MaxTypeBytes: 1048576}, func() bool { return true }, nil))
	got := getType(t, low, created["id"].(string))
	if got["maxBytes"] != 100.0 {
		t.Fatalf("stored %#v", got)
	}
}

func TestARTTYPE_ListOnlyBuiltin(t *testing.T) {
	h := newTypesHandler(t, httpapi.Limits{})
	got := listTypes(t, h)
	if len(got) != 3 {
		t.Fatalf("%#v", got)
	}
	ids := map[string]bool{}
	for _, row := range got {
		ids[row["id"].(string)] = true
	}
	if !ids[types.BuiltinID] || !ids[types.BuiltinHTMLID] || !ids[types.BuiltinPDFID] {
		t.Fatalf("%#v", got)
	}
}

func newTypesHandler(t *testing.T, limits httpapi.Limits) http.Handler {
	t.Helper()
	dsn := emptyTypesDB(t)
	if err := store.Migrate(dsn); err != nil {
		t.Fatal(err)
	}
	db := openMigrated(t, dsn)
	return httpapi.Router(httpapi.New(db, stubBucket{}, store.NewTypes(db), store.NewVersions(db), limits, func() bool { return true }, nil))
}

// fallbackTypesDB serializes tests that share the package database, so one
// test cannot clear another test's rows.
var fallbackTypesDB sync.Mutex

func emptyTypesDB(t *testing.T) string {
	t.Helper()
	dsn := mysqlDSN(t)
	fallbackTypesDB.Lock()
	t.Cleanup(fallbackTypesDB.Unlock)
	resetTypesSchema(t, dsn)
	return dsn
}

func resetTypesSchema(t *testing.T, dsn string) {
	t.Helper()
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.Migrate(dsn); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("SET FOREIGN_KEY_CHECKS=0"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("DELETE FROM artifacts_versions"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("DELETE FROM artifacts_types"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO artifacts_types (
		id, name, kind, version, media_type, max_bytes, created_by, created_at
	) VALUES
	(
		'00000000-0000-4000-8000-000000000001',
		'markdown',
		'markdown',
		1,
		'text/markdown',
		NULL,
		NULL,
		'2026-12-25 00:00:00.000000'
	),
	(
		'00000000-0000-4000-8000-000000000002',
		'html',
		'html',
		1,
		'text/html',
		NULL,
		NULL,
		'2026-12-25 00:00:00.000000'
	),
	(
		'00000000-0000-4000-8000-000000000003',
		'pdf',
		'pdf',
		1,
		'application/pdf',
		NULL,
		NULL,
		'2026-12-25 00:00:00.000000'
	)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("SET FOREIGN_KEY_CHECKS=1"); err != nil {
		t.Fatal(err)
	}
}

func openMigrated(t *testing.T, dsn string) *sql.DB {
	t.Helper()
	db, err := store.Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Ping(); err != nil {
		t.Fatal(err)
	}
	return db
}

func postType(t *testing.T, h http.Handler, user, body string, want int) map[string]any {
	t.Helper()
	rec := do(t, h, http.MethodPost, "/v1/types", body, user)
	if rec.Code != want {
		t.Fatalf("status %d want %d body %s", rec.Code, want, rec.Body.String())
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func listTypes(t *testing.T, h http.Handler) []map[string]any {
	t.Helper()
	rec := do(t, h, http.MethodGet, "/v1/types", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Types []map[string]any `json:"types"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out.Types
}

func getType(t *testing.T, h http.Handler, id string) map[string]any {
	t.Helper()
	rec := do(t, h, http.MethodGet, "/v1/types/"+id, "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("get %d %s", rec.Code, rec.Body.String())
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func do(t *testing.T, h http.Handler, method, path, body, user string) *httptest.ResponseRecorder {
	t.Helper()
	var rdr io.Reader
	if body != "" {
		rdr = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, rdr)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if user != "" {
		req.Header.Set("X-User-Id", user)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func assertError(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status %d want %d body %s", rec.Code, status, rec.Body.String())
	}
	var out struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("error body %s: %v", rec.Body.String(), err)
	}
	if out.Error.Code != code {
		t.Fatalf("code %q want %q body %s", out.Error.Code, code, rec.Body.String())
	}
}

func assertEightFields(t *testing.T, row map[string]any) {
	t.Helper()
	for _, k := range []string{"id", "name", "kind", "version", "mediaType", "maxBytes", "createdBy", "createdAt"} {
		if _, ok := row[k]; !ok {
			t.Fatalf("missing %s in %#v", k, row)
		}
	}
	if len(row) != 8 {
		t.Fatalf("fields %#v", row)
	}
}

func assertSameType(t *testing.T, got, want map[string]any) {
	t.Helper()
	assertEightFields(t, got)
	assertEightFields(t, want)
	for _, k := range []string{"id", "name", "kind", "version", "mediaType", "maxBytes", "createdBy", "createdAt"} {
		if fmt.Sprint(got[k]) != fmt.Sprint(want[k]) {
			t.Fatalf("%s: got %#v want %#v", k, got[k], want[k])
		}
	}
}
