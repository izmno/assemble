package httpapi_test

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	_ "github.com/go-sql-driver/mysql"
	"github.com/testcontainers/testcontainers-go"
	tcmysql "github.com/testcontainers/testcontainers-go/modules/mysql"

	"github.com/Izmno/assemble/services/artifacts/internal/httpapi" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/artifacts/internal/store"   // pragma: allowlist secret
)

// sharedMySQL starts one container for the package when no local MySQL is
// listening. Each test still gets its own database when CREATE DATABASE is
// allowed.
var (
	sharedMySQLOnce sync.Once
	sharedMySQLDSN  string
	sharedMySQLErr  error
)

func mysqlDSN(t *testing.T) string {
	t.Helper()
	local := "assemble:assemble@tcp(127.0.0.1:3306)/assemble?parseTime=true"
	if pingMySQL(local) {
		return local
	}
	sharedMySQLOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		c, err := tcmysql.Run(ctx, "mysql:8.4",
			tcmysql.WithDatabase("assemble"),
			tcmysql.WithUsername("assemble"),
			tcmysql.WithPassword("assemble"),
		)
		if err != nil {
			sharedMySQLErr = err
			return
		}
		dsn, err := c.ConnectionString(ctx)
		if err != nil {
			sharedMySQLErr = err
			_ = testcontainers.TerminateContainer(c)
			return
		}
		if !strings.Contains(dsn, "parseTime=") {
			if strings.Contains(dsn, "?") {
				dsn += "&parseTime=true"
			} else {
				dsn += "?parseTime=true"
			}
		}
		sharedMySQLDSN = dsn
	})
	if sharedMySQLErr != nil {
		t.Fatalf("mysql: %v", sharedMySQLErr)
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
