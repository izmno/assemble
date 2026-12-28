package httpapi_test

import (
	"database/sql"
	"errors"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	gomysql "github.com/go-sql-driver/mysql"
	"github.com/golang-migrate/migrate/v4"
	migmysql "github.com/golang-migrate/migrate/v4/database/mysql"
	"github.com/golang-migrate/migrate/v4/source/iofs"

	"github.com/Izmno/assemble/services/artifacts/internal/httpapi" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/artifacts/internal/store"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/artifacts/internal/types"   // pragma: allowlist secret
)

const htmlPage = "<!DOCTYPE html><h1>Pan</h1>"

func TestARTHTM01_BuiltinHTMLType(t *testing.T) {
	h := newTypesHandler(t, httpapi.Limits{})
	got := listTypes(t, h)
	found := false
	for _, row := range got {
		if row["id"] == types.BuiltinHTMLID {
			found = true
			if row["kind"] != "html" || row["mediaType"] != "text/html" || row["version"] != 1.0 {
				t.Fatalf("list html %#v", row)
			}
		}
	}
	if !found {
		t.Fatalf("built-in html missing from %#v", got)
	}
	one := getType(t, h, types.BuiltinHTMLID)
	if one["id"] != types.BuiltinHTMLID || one["name"] != "html" || one["kind"] != "html" || one["mediaType"] != "text/html" || one["version"] != 1.0 {
		t.Fatalf("get html %#v", one)
	}
}

func TestARTHTM02_NameCollisionKeepsUserType(t *testing.T) {
	for _, existing := range []string{"HTML", "html"} {
		t.Run(existing, func(t *testing.T) {
			h, db := migrateWithExistingHTMLName(t, existing)
			user := findTypeByName(t, h, existing)
			if user["name"] != existing || user["id"] == types.BuiltinHTMLID {
				t.Fatalf("user type %#v", user)
			}
			builtin := getType(t, h, types.BuiltinHTMLID)
			if builtin["name"] != types.BuiltinHTMLFallbackName || builtin["kind"] != "html" {
				t.Fatalf("built-in %#v", builtin)
			}
			var stored string
			if err := db.QueryRow(`SELECT name FROM artifacts_types WHERE id = ? AND version = 1`, user["id"]).Scan(&stored); err != nil {
				t.Fatal(err)
			}
			if stored != existing {
				t.Fatalf("stored user name %q", stored)
			}
		})
	}
}

func TestARTHTM03_BuiltinHTMLReadOnly(t *testing.T) {
	h := newTypesHandler(t, httpapi.Limits{})
	md := do(t, h, http.MethodPost, "/v1/types/"+types.BuiltinID+"/versions", `{"maxBytes":1024}`, "5b1e")
	html := do(t, h, http.MethodPost, "/v1/types/"+types.BuiltinHTMLID+"/versions", `{"maxBytes":1024}`, "5b1e")
	assertError(t, md, http.StatusConflict, "type_read_only")
	assertError(t, html, http.StatusConflict, "type_read_only")
	if html.Code != md.Code {
		t.Fatalf("html status %d markdown status %d", html.Code, md.Code)
	}
	got := getType(t, h, types.BuiltinHTMLID)
	if got["version"] != 1.0 || got["name"] != "html" {
		t.Fatalf("changed %#v", got)
	}
}

func TestARTHTM04_UserTypesStayMarkdown(t *testing.T) {
	h := newTypesHandler(t, httpapi.Limits{})
	before := listTypes(t, h)
	assertError(t, do(t, h, http.MethodPost, "/v1/types", `{"name":"custom-html","kind":"html"}`, "5b1e"), http.StatusBadRequest, "unsupported_kind")
	assertError(t, do(t, h, http.MethodPost, "/v1/types", `{"name":"custom-pdf","kind":"pdf"}`, "5b1e"), http.StatusBadRequest, "unsupported_kind")
	if got := listTypes(t, h); len(got) != len(before) {
		t.Fatalf("stored a type: %#v", got)
	}
}

func TestARTHTM05_StoreAndVersionHTML(t *testing.T) {
	h, _, _ := newDocsHandler(t, httpapi.Limits{}, nil, nil)
	created := postArtifact(t, h, "5b1e", `{"typeId":"`+types.BuiltinHTMLID+`","content":"`+htmlPage+`"}`, http.StatusCreated)
	if created["mediaType"] != "text/html" || created["version"] != 1.0 || created["typeId"] != types.BuiltinHTMLID {
		t.Fatalf("created %#v", created)
	}
	id := created["id"].(string)
	raw := do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/1/raw", "", "")
	if raw.Code != http.StatusOK || raw.Body.String() != htmlPage {
		t.Fatalf("stored bytes %d %q", raw.Code, raw.Body.String())
	}
	next := postArtifactVersion(t, h, id, "77aa", `{"content":"<p>Second</p>"}`, http.StatusCreated)
	if next["mediaType"] != "text/html" || next["version"] != 2.0 || next["typeId"] != types.BuiltinHTMLID {
		t.Fatalf("next %#v", next)
	}
}

func TestARTHTM06_RenderedHTMLIsStoredBytes(t *testing.T) {
	h, _, _ := newDocsHandler(t, httpapi.Limits{}, nil, nil)
	created := postArtifact(t, h, "5b1e", `{"typeId":"`+types.BuiltinHTMLID+`","content":"`+htmlPage+`"}`, http.StatusCreated)
	id := created["id"].(string)
	rec := do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/1/rendered", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Content-Type") != "text/html; charset=utf-8" {
		t.Fatalf("content-type %q", rec.Header().Get("Content-Type"))
	}
	if !strings.HasPrefix(rec.Header().Get("Content-Security-Policy"), "sandbox; default-src 'none'") {
		t.Fatalf("csp %q", rec.Header().Get("Content-Security-Policy"))
	}
	assertRenderedHeaders(t, rec.Header())
	if rec.Body.String() != htmlPage {
		t.Fatalf("body %q", rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "<title>Artifact</title>") {
		t.Fatal("html was wrapped as markdown")
	}
}

func TestARTHTM07_RawHTML(t *testing.T) {
	h, _, _ := newDocsHandler(t, httpapi.Limits{}, nil, nil)
	created := postArtifact(t, h, "5b1e", `{"typeId":"`+types.BuiltinHTMLID+`","content":"`+htmlPage+`"}`, http.StatusCreated)
	id := created["id"].(string)
	rec := do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/1/raw", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d %s", rec.Code, rec.Body.String())
	}
	media, _, err := mime.ParseMediaType(rec.Header().Get("Content-Type"))
	if err != nil {
		t.Fatal(err)
	}
	if media != "text/html" {
		t.Fatalf("content-type %q", rec.Header().Get("Content-Type"))
	}
	if rec.Body.String() != htmlPage {
		t.Fatalf("body %q", rec.Body.String())
	}
}

func TestARTHTM08_TextKeepsHTMLTags(t *testing.T) {
	h, _, _ := newDocsHandler(t, httpapi.Limits{}, nil, nil)
	created := postArtifact(t, h, "5b1e", `{"typeId":"`+types.BuiltinHTMLID+`","content":"<h1>Pan</h1>"}`, http.StatusCreated)
	id := created["id"].(string)
	rec := do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/1/text", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Fatalf("content-type %q", rec.Header().Get("Content-Type"))
	}
	if !strings.Contains(rec.Body.String(), "<h1>Pan</h1>") {
		t.Fatalf("body %q", rec.Body.String())
	}
}

func TestARTHTM09_MarkdownDefaultUnchanged(t *testing.T) {
	h, _, _ := newDocsHandler(t, httpapi.Limits{}, nil, nil)
	created := postArtifact(t, h, "5b1e", `{"content":"# Title"}`, http.StatusCreated)
	if created["mediaType"] != "text/markdown" || created["typeId"] != types.BuiltinID {
		t.Fatalf("created %#v", created)
	}
	id := created["id"].(string)
	rendered := do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/1/rendered", "", "")
	if rendered.Code != http.StatusOK {
		t.Fatalf("rendered %d %s", rendered.Code, rendered.Body.String())
	}
	if !strings.Contains(rendered.Body.String(), "<h1>") || !strings.Contains(rendered.Body.String(), "Title") {
		t.Fatalf("markdown render %s", rendered.Body.String())
	}
	raw := do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/1/raw", "", "")
	if raw.Header().Get("Content-Type") != "text/markdown; charset=utf-8" || raw.Body.String() != "# Title" {
		t.Fatalf("raw %q %q", raw.Header().Get("Content-Type"), raw.Body.String())
	}
}

func TestARTHTM09_HTMLSizeLimit(t *testing.T) {
	h, db, blob := newDocsHandler(t, httpapi.Limits{MaxArtifactBytes: 8, MaxTypeBytes: 1048576}, nil, nil)
	assertError(t, do(t, h, http.MethodPost, "/v1/artifacts", `{"typeId":"`+types.BuiltinHTMLID+`","content":"123456789"}`, "5b1e"), http.StatusRequestEntityTooLarge, "too_large")
	if n := countVersions(t, db); n != 0 || blob.Len() != 0 {
		t.Fatalf("stored versions %d objects %d", n, blob.Len())
	}
	postArtifact(t, h, "5b1e", `{"typeId":"`+types.BuiltinHTMLID+`","content":"12345678"}`, http.StatusCreated)
}

func migrateWithExistingHTMLName(t *testing.T, name string) (http.Handler, *sql.DB) {
	t.Helper()
	dsn := mysqlDSN(t)
	fallbackTypesDB.Lock()
	t.Cleanup(fallbackTypesDB.Unlock)
	resetArtifactsSchema(t, dsn)
	if err := migrateTo(dsn, 3); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO artifacts_types (
		id, name, kind, version, media_type, max_bytes, created_by, created_at
	) VALUES (
		'00000000-0000-4000-8000-0000000000bb',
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

func resetArtifactsSchema(t *testing.T, dsn string) {
	t.Helper()
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("SET FOREIGN_KEY_CHECKS=0"); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"artifacts_versions", "artifacts_types", "artifacts_schema_migrations"} {
		if _, err := db.Exec("DROP TABLE IF EXISTS `" + table + "`"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec("SET FOREIGN_KEY_CHECKS=1"); err != nil {
		t.Fatal(err)
	}
}

func findTypeByName(t *testing.T, h http.Handler, name string) map[string]any {
	t.Helper()
	for _, row := range listTypes(t, h) {
		if row["name"] == name {
			return row
		}
	}
	t.Fatalf("missing type %q", name)
	return nil
}

func migrateTo(dsn string, version uint) error {
	cfg, err := gomysql.ParseDSN(dsn)
	if err != nil {
		return err
	}
	cfg.ParseTime = true
	cfg.MultiStatements = true
	if cfg.Loc == nil {
		cfg.Loc = time.UTC
	}
	db, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		return err
	}
	defer db.Close()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return errors.New("caller")
	}
	dir := filepath.Join(filepath.Dir(file), "..", "store", "migrations")
	src, err := iofs.New(os.DirFS(dir), ".")
	if err != nil {
		return err
	}
	driver, err := migmysql.WithInstance(db, &migmysql.Config{MigrationsTable: "artifacts_schema_migrations"})
	if err != nil {
		return err
	}
	m, err := migrate.NewWithInstance("iofs", src, "mysql", driver)
	if err != nil {
		return err
	}
	applyErr := m.Migrate(version)
	_, _ = m.Close()
	if errors.Is(applyErr, migrate.ErrNoChange) {
		return nil
	}
	return applyErr
}
