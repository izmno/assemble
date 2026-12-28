package httpapi_test

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"mime"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Izmno/assemble/services/artifacts/internal/httpapi" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/artifacts/internal/store"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/artifacts/internal/types"   // pragma: allowlist secret
)

func TestARTPDF01_BuiltinPDFType(t *testing.T) {
	h := newTypesHandler(t, httpapi.Limits{})
	got := listTypes(t, h)
	found := false
	for _, row := range got {
		if row["id"] == types.BuiltinPDFID {
			found = true
			if row["kind"] != "pdf" || row["mediaType"] != "application/pdf" || row["version"] != 1.0 || row["name"] != "pdf" {
				t.Fatalf("list pdf %#v", row)
			}
		}
	}
	if !found {
		t.Fatalf("built-in pdf missing from %#v", got)
	}
	one := getType(t, h, types.BuiltinPDFID)
	if one["id"] != types.BuiltinPDFID || one["name"] != "pdf" || one["kind"] != "pdf" || one["mediaType"] != "application/pdf" || one["version"] != 1.0 {
		t.Fatalf("get pdf %#v", one)
	}
	assertError(t, do(t, h, http.MethodPost, "/v1/types/"+types.BuiltinPDFID+"/versions", `{"maxBytes":1024}`, "5b1e"), http.StatusBadRequest, "invalid_request")
	assertError(t, do(t, h, http.MethodPost, "/v1/types", `{"name":"custom-pdf","kind":"pdf"}`, "5b1e"), http.StatusBadRequest, "invalid_request")
	after := getType(t, h, types.BuiltinPDFID)
	if after["version"] != 1.0 || after["name"] != "pdf" {
		t.Fatalf("changed %#v", after)
	}
}

func TestARTPDF01_NameCollisionKeepsUserType(t *testing.T) {
	h, db := migrateWithExistingPDFName(t, "pdf")
	user := findTypeByName(t, h, "pdf")
	if user["name"] != "pdf" || user["id"] == types.BuiltinPDFID {
		t.Fatalf("user type %#v", user)
	}
	builtin := getType(t, h, types.BuiltinPDFID)
	if builtin["name"] != types.BuiltinPDFFallbackName || builtin["kind"] != "pdf" || builtin["mediaType"] != "application/pdf" {
		t.Fatalf("built-in %#v", builtin)
	}
	var stored string
	if err := db.QueryRow(`SELECT name FROM artifacts_types WHERE id = ? AND version = 1`, user["id"]).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != "pdf" {
		t.Fatalf("stored user name %q", stored)
	}
}

func TestARTPDF02_CreatePDFDocument(t *testing.T) {
	h, _, _ := newDocsHandler(t, httpapi.Limits{}, nil, nil)
	body := pdfBytes(48211, "%PDF-1.7")
	created := postPDF(t, h, "/v1/artifacts", "435e", "application/pdf", body, http.StatusCreated)
	if created["version"] != 1.0 || created["mediaType"] != "application/pdf" || created["sizeBytes"] != 48211.0 {
		t.Fatalf("created %#v", created)
	}
	if created["createdBy"] != "435e" || created["typeId"] != types.BuiltinPDFID {
		t.Fatalf("caller or type %#v", created)
	}
	id := created["id"].(string)
	raw := do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/1/raw", "", "")
	if raw.Code != http.StatusOK || !bytes.Equal(raw.Body.Bytes(), body) {
		t.Fatalf("stored bytes %d len %d", raw.Code, raw.Body.Len())
	}
}

func TestARTPDF02_IgnoresContentTypeParameters(t *testing.T) {
	h, _, _ := newDocsHandler(t, httpapi.Limits{}, nil, nil)
	body := []byte("%PDF-1.4\ntrailer")
	created := postPDF(t, h, "/v1/artifacts", "435e", "application/pdf; charset=binary", body, http.StatusCreated)
	if created["mediaType"] != "application/pdf" || created["sizeBytes"] != float64(len(body)) {
		t.Fatalf("created %#v", created)
	}
}

func TestARTPDF03_AppendPDFVersion(t *testing.T) {
	h, _, _ := newDocsHandler(t, httpapi.Limits{}, nil, nil)
	first := []byte("%PDF-1.7\nfirst")
	created := postPDF(t, h, "/v1/artifacts", "435e", "application/pdf", first, http.StatusCreated)
	id := created["id"].(string)
	second := []byte("%PDF-1.7\nsecond-version")
	next := postPDF(t, h, "/v1/artifacts/"+id+"/versions", "77aa", "application/pdf", second, http.StatusCreated)
	if next["version"] != 2.0 || next["mediaType"] != "application/pdf" || next["id"] != id {
		t.Fatalf("next %#v", next)
	}
	raw := do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/2/raw", "", "")
	if raw.Code != http.StatusOK || !bytes.Equal(raw.Body.Bytes(), second) {
		t.Fatalf("version 2 bytes %d", raw.Code)
	}
}

func TestARTPDF04_PrefixAndSizeLimit(t *testing.T) {
	h, db, blob := newDocsHandler(t, httpapi.Limits{}, nil, nil)
	assertError(t, postPDFRaw(t, h, "/v1/artifacts", "435e", "application/pdf", []byte("<html>not pdf")), http.StatusBadRequest, "invalid_request")
	assertError(t, postPDFRaw(t, h, "/v1/artifacts", "435e", "application/pdf", nil), http.StatusBadRequest, "invalid_request")
	assertError(t, postPDFRaw(t, h, "/v1/artifacts", "435e", "application/pdf", []byte("%PDF")), http.StatusBadRequest, "invalid_request")
	over := pdfBytes(11*1024*1024, "%PDF-1.7")
	assertError(t, postPDFRaw(t, h, "/v1/artifacts", "435e", "application/pdf", over), http.StatusRequestEntityTooLarge, "too_large")
	if n := countVersions(t, db); n != 0 || blob.Len() != 0 {
		t.Fatalf("stored versions %d objects %d", n, blob.Len())
	}

	created := postPDF(t, h, "/v1/artifacts", "435e", "application/pdf", []byte("%PDF-1.7\nok"), http.StatusCreated)
	id := created["id"].(string)
	assertError(t, postPDFRaw(t, h, "/v1/artifacts/"+id+"/versions", "435e", "application/pdf", []byte("not-a-pdf")), http.StatusBadRequest, "invalid_request")
	assertError(t, postPDFRaw(t, h, "/v1/artifacts/"+id+"/versions", "435e", "application/pdf", over), http.StatusRequestEntityTooLarge, "too_large")
	if n := countVersions(t, db); n != 1 {
		t.Fatalf("versions after rejects %d", n)
	}
}

func TestARTPDF05_KindMatchAcrossVersions(t *testing.T) {
	h, db, blob := newDocsHandler(t, httpapi.Limits{}, nil, nil)
	md := postArtifact(t, h, "5b1e", `{"content":"# Title"}`, http.StatusCreated)
	html := postArtifact(t, h, "5b1e", `{"typeId":"`+types.BuiltinHTMLID+`","content":"<p>Hi</p>"}`, http.StatusCreated)
	pdf := postPDF(t, h, "/v1/artifacts", "435e", "application/pdf", []byte("%PDF-1.7\nbody"), http.StatusCreated)
	before := countVersions(t, db)
	objects := blob.Len()

	assertError(t, postPDFRaw(t, h, "/v1/artifacts/"+md["id"].(string)+"/versions", "435e", "application/pdf", []byte("%PDF-1.7")), http.StatusBadRequest, "unsupported_kind")
	assertError(t, postPDFRaw(t, h, "/v1/artifacts/"+html["id"].(string)+"/versions", "435e", "application/pdf", []byte("%PDF-1.7")), http.StatusBadRequest, "unsupported_kind")
	assertError(t, do(t, h, http.MethodPost, "/v1/artifacts/"+pdf["id"].(string)+"/versions", `{"content":"plain text"}`, "5b1e"), http.StatusBadRequest, "unsupported_kind")
	assertError(t, do(t, h, http.MethodPost, "/v1/artifacts", `{"typeId":"`+types.BuiltinPDFID+`","content":"%PDF-1.7"}`, "5b1e"), http.StatusBadRequest, "unsupported_kind")
	if n := countVersions(t, db); n != before || blob.Len() != objects {
		t.Fatalf("stored versions %d objects %d", n, blob.Len())
	}
}

func TestARTPDF06_RawAndRejectedViews(t *testing.T) {
	h, _, _ := newDocsHandler(t, httpapi.Limits{}, nil, nil)
	body := []byte("%PDF-1.7\n%\xe2\xe3\xcf\xd3\nbinary")
	created := postPDF(t, h, "/v1/artifacts", "435e", "application/pdf", body, http.StatusCreated)
	id := created["id"].(string)
	raw := do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/1/raw", "", "")
	if raw.Code != http.StatusOK {
		t.Fatalf("raw %d %s", raw.Code, raw.Body.String())
	}
	media, _, err := mime.ParseMediaType(raw.Header().Get("Content-Type"))
	if err != nil {
		t.Fatal(err)
	}
	if media != "application/pdf" {
		t.Fatalf("content-type %q", raw.Header().Get("Content-Type"))
	}
	if !bytes.Equal(raw.Body.Bytes(), body) {
		t.Fatalf("raw bytes changed")
	}
	assertError(t, do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/1/rendered", "", ""), http.StatusBadRequest, "unsupported_kind")
	assertError(t, do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/1/text", "", ""), http.StatusUnprocessableEntity, "unreadable")
}

func TestARTPDF07_JSONAndHTMLUnchanged(t *testing.T) {
	h, _, _ := newDocsHandler(t, httpapi.Limits{}, nil, nil)
	created := postArtifact(t, h, "5b1e", `{"content":"# Title"}`, http.StatusCreated)
	if created["mediaType"] != "text/markdown" || created["typeId"] != types.BuiltinID {
		t.Fatalf("created %#v", created)
	}
	id := created["id"].(string)
	next := postArtifactVersion(t, h, id, "77aa", `{"content":"# Next"}`, http.StatusCreated)
	if next["version"] != 2.0 || next["mediaType"] != "text/markdown" {
		t.Fatalf("next %#v", next)
	}
	html := postArtifact(t, h, "5b1e", `{"typeId":"`+types.BuiltinHTMLID+`","content":"<p>Hi</p>"}`, http.StatusCreated)
	if html["mediaType"] != "text/html" {
		t.Fatalf("html %#v", html)
	}
	raw := do(t, h, http.MethodGet, "/v1/artifacts/"+html["id"].(string)+"/versions/1/raw", "", "")
	if raw.Header().Get("Content-Type") != "text/html; charset=utf-8" || raw.Body.String() != "<p>Hi</p>" {
		t.Fatalf("html raw %q %q", raw.Header().Get("Content-Type"), raw.Body.String())
	}
}

func pdfBytes(n int, prefix string) []byte {
	body := bytes.Repeat([]byte("a"), n)
	copy(body, prefix)
	return body
}

func postPDF(t *testing.T, h http.Handler, path, user, contentType string, body []byte, want int) map[string]any {
	t.Helper()
	rec := postPDFRaw(t, h, path, user, contentType, body)
	if rec.Code != want {
		t.Fatalf("status %d want %d body %s", rec.Code, want, rec.Body.String())
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func postPDFRaw(t *testing.T, h http.Handler, path, user, contentType string, body []byte) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
	req.Header.Set("Content-Type", contentType)
	if user != "" {
		req.Header.Set("X-User-Id", user)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func migrateWithExistingPDFName(t *testing.T, name string) (http.Handler, *sql.DB) {
	t.Helper()
	dsn := mysqlDSN(t)
	fallbackTypesDB.Lock()
	t.Cleanup(fallbackTypesDB.Unlock)
	resetArtifactsSchema(t, dsn)
	if err := migrateTo(dsn, 4); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO artifacts_types (
		id, name, kind, version, media_type, max_bytes, created_by, created_at
	) VALUES (
		'00000000-0000-4000-8000-0000000000cc',
		?,
		'markdown',
		1,
		'text/markdown',
		NULL,
		'5b1e',
		'2026-12-25 00:00:00.000000'
	)`, name); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(dsn); err != nil {
		t.Fatal(err)
	}
	opened := openMigrated(t, dsn)
	h := httpapi.Router(httpapi.New(opened, stubBucket{}, store.NewTypes(opened), store.NewVersions(opened), httpapi.Limits{}, func() bool { return true }, nil))
	return h, opened
}
