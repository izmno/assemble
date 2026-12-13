package store_test

import (
	"context"
	"database/sql"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/groundwork/app"         // pragma: allowlist secret
	"github.com/Izmno/groundwork/app/apptest" // pragma: allowlist secret
	"github.com/testcontainers/testcontainers-go/modules/mysql"

	"github.com/Izmno/assemble/pkg/runtime"                       // pragma: allowlist secret
	"github.com/Izmno/assemble/services/mcp"                      // pragma: allowlist secret
	"github.com/Izmno/assemble/services/mcp/internal/connections" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/mcp/internal/store"       // pragma: allowlist secret
)

var testDSN string

func TestMain(m *testing.M) {
	testDSN = os.Getenv("MCP_TEST_DSN")
	if testDSN != "" {
		// Strict config rejects unknown MCP_ variables, including this one.
		_ = os.Unsetenv("MCP_TEST_DSN")
		os.Exit(m.Run())
	}
	if _, err := exec.LookPath("docker"); err != nil {
		os.Exit(m.Run())
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	mysqlC, err := mysql.Run(ctx, "mysql:8.4",
		mysql.WithDatabase("assemble"),
		mysql.WithUsername("assemble"),
		mysql.WithPassword("assemble"),
	)
	if err != nil {
		os.Stderr.WriteString("mysql: " + err.Error() + "\n")
		os.Exit(1)
	}
	testDSN, err = mysqlC.ConnectionString(ctx)
	if err != nil {
		os.Stderr.WriteString("dsn: " + err.Error() + "\n")
		_ = mysqlC.Terminate(context.Background())
		os.Exit(1)
	}
	code := m.Run()
	_ = mysqlC.Terminate(context.Background())
	os.Exit(code)
}

func TestConnectionsRoundTrip(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(testDSN); err != nil {
		t.Fatalf("second migrate: %v", err)
	}
	var version int
	var dirty bool
	if err := db.QueryRowContext(ctx, `SELECT version, dirty FROM mcp_schema_migrations`).Scan(&version, &dirty); err != nil {
		t.Fatal(err)
	}
	if version != 1 || dirty {
		t.Fatalf("version %d dirty %v", version, dirty)
	}
	if got := tables(ctx, t, db); got != "mcp_connections,mcp_schema_migrations" {
		t.Fatalf("tables %s", got)
	}

	m := store.NewMySQL(db)
	const user = "11111111-1111-4111-8111-111111111111"
	issued := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	rec := connections.Record{
		ID: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", UserID: user, ClientKey: "oauth:app",
		ClientName: "Codex", ClientVersion: "1", ConnectedAt: issued, LastActivityAt: issued,
	}
	if err := m.Upsert(ctx, rec, issued); err != nil {
		t.Fatal(err)
	}
	got, ok, err := m.Get(ctx, user, "oauth:app")
	if err != nil || !ok || got.ID != rec.ID || got.ClientName != "Codex" || got.EndedAt != nil || got.ConnectedAt.Location() != time.UTC {
		t.Fatalf("%v %v %+v", err, ok, got)
	}
	rec.ID = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	rec.ClientName = "Codex 2"
	rec.LastActivityAt = issued.Add(time.Minute)
	if err := m.Upsert(ctx, rec, issued); err != nil {
		t.Fatal(err)
	}
	got, ok, err = m.Get(ctx, user, "oauth:app")
	if err != nil || !ok || got.ID != "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa" || got.ClientName != "Codex 2" {
		t.Fatalf("kept id %+v %v", got, err)
	}

	ended := issued.Add(2 * time.Minute)
	matched, err := m.End(ctx, user, got.ID, ended, ended.Add(-connections.IdleLimit))
	if err != nil || !matched {
		t.Fatalf("end %v %v", matched, err)
	}
	got, _, err = m.Get(ctx, user, "oauth:app")
	if err != nil || got.EndedAt == nil || got.RevokedBefore == nil || !got.EndedAt.Equal(ended) || !got.RevokedBefore.Equal(ended) {
		t.Fatalf("ended %+v %v", got, err)
	}
	rec.LastActivityAt = ended.Add(time.Minute)
	if err := m.Upsert(ctx, rec, ended.Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	got, _, err = m.Get(ctx, user, "oauth:app")
	if err != nil || got.EndedAt == nil {
		t.Fatalf("old issued cleared ended_at %+v %v", got, err)
	}
	if err := m.Upsert(ctx, rec, ended.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	got, _, err = m.Get(ctx, user, "oauth:app")
	if err != nil || got.EndedAt != nil || got.RevokedBefore == nil {
		t.Fatalf("newer issued %+v %v", got, err)
	}

	old := connections.Record{
		ID: "cccccccc-cccc-4ccc-8ccc-cccccccccccc", UserID: user, ClientKey: "oauth:old",
		ClientName: "Old", ClientVersion: "0", ConnectedAt: issued.Add(-31 * 24 * time.Hour), LastActivityAt: issued.Add(-31 * 24 * time.Hour),
	}
	if err := m.Upsert(ctx, old, issued); err != nil {
		t.Fatal(err)
	}
	newer := connections.Record{
		ID: "dddddddd-dddd-4ddd-8ddd-dddddddddddd", UserID: user, ClientKey: "oauth:new",
		ClientName: "New", ClientVersion: "3", ConnectedAt: issued, LastActivityAt: issued.Add(time.Hour),
	}
	if err := m.Upsert(ctx, newer, time.Time{}); err != nil {
		t.Fatal(err)
	}
	listed, err := m.List(ctx, user, issued.Add(-connections.IdleLimit), connections.MaxList)
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 2 || listed[0].ClientKey != "oauth:new" || listed[1].ClientKey != "oauth:app" {
		t.Fatalf("%+v", listed)
	}
	idle, err := m.End(ctx, user, old.ID, issued, issued.Add(-connections.IdleLimit))
	if err != nil || idle {
		t.Fatalf("idle end %v %v", idle, err)
	}
	other, err := m.End(ctx, "44444444-4444-4444-8444-444444444444", got.ID, issued, issued.Add(-connections.IdleLimit))
	if err != nil || other {
		t.Fatalf("other user %v %v", other, err)
	}
}

func TestMountReturnsInternalHandler(t *testing.T) {
	if testDSN == "" {
		t.Skip("docker or MCP_TEST_DSN is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	t.Setenv("MCP_PUBLIC_URL", "https://assemble.example.com/mcp")
	t.Setenv("MCP_DB_DSN", testDSN)
	t.Setenv("MCP_ALLOWED_ORIGINS", "")
	t.Setenv("MCP_OIDC_ISSUER", "")
	t.Setenv("MCP_OIDC_AUDIENCES", "")
	t.Setenv("MCP_ACCOUNTS_BASE_URL", "")
	t.Setenv("MCP_HTTP_ADDR", "127.0.0.1:0")
	a := app.New(app.WithoutSignals(), app.WithStopTimeout(2*time.Second))
	h, err := mcp.Mount(ctx, a, runtime.Deps{})
	if err != nil || h == nil {
		t.Fatalf("handler %v err %v", h, err)
	}
	const user = "55555555-5555-4555-8555-555555555555"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/users/"+user+"/connections", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"connections"`) {
		t.Fatalf("internal %d %s", rec.Code, rec.Body.String())
	}
	stop := apptest.Start(t, a)
	defer stop()
	pub, err := http.Get("http://" + listenerAddr(t, a) + "/v1/users/" + user + "/connections")
	if err != nil {
		t.Fatal(err)
	}
	defer pub.Body.Close()
	raw, _ := io.ReadAll(pub.Body)
	if pub.StatusCode != http.StatusNotFound || !strings.Contains(string(raw), "not_found") {
		t.Fatalf("public %d %s", pub.StatusCode, raw)
	}
}

func emptyDB(ctx context.Context, t *testing.T) *sql.DB {
	t.Helper()
	if testDSN == "" {
		t.Skip("docker or MCP_TEST_DSN is required")
	}
	db, err := store.Open(testDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := store.Wait(ctx, db, 30*time.Second); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `DROP TABLE IF EXISTS mcp_connections, mcp_schema_migrations`); err != nil {
		t.Fatal(err)
	}
	return db
}

func tables(ctx context.Context, t *testing.T, db *sql.DB) string {
	t.Helper()
	rows, err := db.QueryContext(ctx, `SELECT table_name FROM information_schema.tables WHERE table_schema = DATABASE()`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		names = append(names, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	sort.Strings(names)
	return strings.Join(names, ",")
}

func listenerAddr(t *testing.T, a *app.App) string {
	t.Helper()
	v := reflect.ValueOf(a).Elem().FieldByName("services")
	out := reflect.NewAt(v.Type(), v.Addr().UnsafePointer()).Elem().Interface()
	svcs, ok := out.([]app.Service)
	if !ok {
		t.Fatalf("services %T", out)
	}
	for _, svc := range svcs {
		named, ok := svc.(interface {
			Name() string
			Addr() string
		})
		if ok && named.Name() == "mcp" && named.Addr() != "" {
			return named.Addr()
		}
	}
	t.Fatal("listener did not bind")
	return ""
}
