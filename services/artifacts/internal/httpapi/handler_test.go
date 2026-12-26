package httpapi_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	gomysql "github.com/go-sql-driver/mysql"
	"github.com/testcontainers/testcontainers-go"
	tcmysql "github.com/testcontainers/testcontainers-go/modules/mysql"

	"github.com/Izmno/assemble/services/artifacts/internal/httpapi" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/artifacts/internal/store"   // pragma: allowlist secret
)

// sharedMySQLDSN is the one database used by every HTTP test in this package.
var sharedMySQLDSN string

func TestMain(m *testing.M) {
	os.Exit(runHTTPTests(m))
}

func runHTTPTests(m *testing.M) int {
	dsn, stop, err := startSharedMySQL()
	if err != nil {
		fmt.Fprintf(os.Stderr, "mysql: %v\n", err)
		return 1
	}
	if stop != nil {
		defer stop()
	}
	dsn, err = dedicatedHTTPDatabase(dsn)
	if err != nil {
		fmt.Fprintf(os.Stderr, "mysql: %v\n", err)
		return 1
	}
	if err := store.Migrate(dsn); err != nil {
		fmt.Fprintf(os.Stderr, "migrate: %v\n", err)
		return 1
	}
	sharedMySQLDSN = dsn
	return m.Run()
}

// dedicatedHTTPDatabase keeps HTTP tests off a database that other packages
// may use at the same time. If CREATE DATABASE is denied, the given DSN is
// used and tests serialize on fallbackTypesDB.
func dedicatedHTTPDatabase(base string) (string, error) {
	cfg, err := gomysql.ParseDSN(base)
	if err != nil {
		return "", err
	}
	adminCfg := *cfg
	adminCfg.DBName = ""
	admin, err := sql.Open("mysql", adminCfg.FormatDSN())
	if err != nil {
		return "", err
	}
	defer admin.Close()
	if _, err := admin.Exec("CREATE DATABASE IF NOT EXISTS `art_httpapi` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci"); err != nil {
		return base, nil
	}
	cfg.DBName = "art_httpapi"
	return cfg.FormatDSN(), nil
}

// startSharedMySQL uses TEST_MYSQL_DSN when it is set. Otherwise it uses a
// local MySQL if one is listening, and starts one container only when needed.
func startSharedMySQL() (string, func(), error) {
	if dsn := strings.TrimSpace(os.Getenv("TEST_MYSQL_DSN")); dsn != "" {
		return withParseTime(dsn), nil, nil
	}
	local := "assemble:assemble@tcp(127.0.0.1:3306)/assemble?parseTime=true"
	if pingMySQL(local) {
		return local, nil, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	c, err := tcmysql.Run(ctx, "mysql:8.4",
		tcmysql.WithDatabase("assemble"),
		tcmysql.WithUsername("assemble"),
		tcmysql.WithPassword("assemble"),
	)
	if err != nil {
		return "", nil, err
	}
	dsn, err := c.ConnectionString(ctx)
	if err != nil {
		_ = testcontainers.TerminateContainer(c)
		return "", nil, err
	}
	return withParseTime(dsn), func() { _ = testcontainers.TerminateContainer(c) }, nil
}

func withParseTime(dsn string) string {
	if strings.Contains(dsn, "parseTime=") {
		return dsn
	}
	if strings.Contains(dsn, "?") {
		return dsn + "&parseTime=true"
	}
	return dsn + "?parseTime=true"
}

func mysqlDSN(t *testing.T) string {
	t.Helper()
	if sharedMySQLDSN == "" {
		t.Fatal("mysql is not configured")
	}
	return sharedMySQLDSN
}

func pingMySQL(dsn string) bool {
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return false
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return db.PingContext(ctx) == nil
}

type stubBucket struct {
	err error
}

func (s stubBucket) Ping(context.Context) error { return s.err }

func (s stubBucket) Put(context.Context, string, []byte) error {
	if s.err != nil {
		return s.err
	}
	return errors.New("put not configured")
}

func (s stubBucket) Get(context.Context, string) ([]byte, error) {
	if s.err != nil {
		return nil, s.err
	}
	return nil, errors.New("get not configured")
}

func (s stubBucket) Delete(context.Context, string) error {
	if s.err != nil {
		return s.err
	}
	return nil
}

func TestHealthzAndReadyz(t *testing.T) {
	db := openDB(t)
	h := httpapi.Router(httpapi.New(db, stubBucket{}, nil, nil, httpapi.Limits{}, func() bool { return true }, nil))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "ok\n" {
		t.Fatalf("healthz %d %q", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "ok\n" {
		t.Fatalf("readyz %d %q", rec.Code, rec.Body.String())
	}
}

func TestReadyzNotReady(t *testing.T) {
	db := openDB(t)
	cases := []struct {
		name  string
		ready func() bool
		db    *sql.DB
		b     httpapi.Bucket
	}{
		{"stopping", func() bool { return false }, db, stubBucket{}},
		{"bucket", func() bool { return true }, db, stubBucket{err: errors.New("down")}},
		{"database", func() bool { return true }, nil, stubBucket{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := httpapi.Router(httpapi.New(tc.db, tc.b, nil, nil, httpapi.Limits{}, tc.ready, nil))
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
			if rec.Code != http.StatusServiceUnavailable {
				t.Fatalf("status %d", rec.Code)
			}
			body, _ := io.ReadAll(rec.Body)
			if string(body) != "not ready\n" {
				t.Fatalf("body %q", body)
			}
			live := httptest.NewRecorder()
			h.ServeHTTP(live, httptest.NewRequest(http.MethodGet, "/healthz", nil))
			if live.Code != http.StatusOK {
				t.Fatalf("healthz %d", live.Code)
			}
		})
	}
}

func openDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := store.Open(mysqlDSN(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Ping(); err != nil {
		t.Fatalf("mysql: %v", err)
	}
	return db
}
