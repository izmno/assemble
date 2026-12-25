package httpapi_test

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	_ "github.com/go-sql-driver/mysql"

	"github.com/Izmno/assemble/services/artifacts/internal/httpapi" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/artifacts/internal/store"   // pragma: allowlist secret
)

type stubBucket struct {
	err error
}

func (s stubBucket) Ping(context.Context) error { return s.err }

func TestHealthzAndReadyz(t *testing.T) {
	db := openDB(t)
	h := httpapi.Router(httpapi.New(db, stubBucket{}, func() bool { return true }, nil))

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
			h := httpapi.Router(httpapi.New(tc.db, tc.b, tc.ready, nil))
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
	db, err := store.Open("assemble:assemble@tcp(127.0.0.1:3306)/assemble?parseTime=true")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Ping(); err != nil {
		t.Fatalf("mysql: %v", err)
	}
	return db
}
