package store_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go/modules/mysql"

	"github.com/Izmno/assemble/pkg/item"                      // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/store" // pragma: allowlist secret
)

func TestMySQLItemsSurviveRestart(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()

	dsn := os.Getenv("BOARD_TEST_DSN")
	if dsn == "" {
		if _, lookErr := exec.LookPath("docker"); lookErr != nil {
			t.Skip("docker or BOARD_TEST_DSN is required")
		}
		mysqlC, err := mysql.Run(ctx, "mysql:8.4",
			mysql.WithDatabase("assemble"),
			mysql.WithUsername("assemble"),
			mysql.WithPassword("assemble"),
		)
		if err != nil {
			t.Fatalf("mysql: %v", err)
		}
		t.Cleanup(func() { _ = mysqlC.Terminate(context.Background()) })
		dsn, err = mysqlC.ConnectionString(ctx)
		if err != nil {
			t.Fatal(err)
		}
	}

	db, err := store.Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := store.Wait(ctx, db, 30*time.Second); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `DROP TABLE IF EXISTS items, board_schema_migrations, users`); err != nil {
		t.Fatal(err)
	}
	if err := execFile(ctx, db, filepath.Join(repoRoot(t), "services/accounts/internal/store/migrations/000001_users.up.sql")); err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(dsn); err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(dsn); err != nil {
		t.Fatalf("second migrate: %v", err)
	}
	var version int
	var dirty bool
	if err := db.QueryRowContext(ctx, `SELECT version, dirty FROM board_schema_migrations`).Scan(&version, &dirty); err != nil {
		t.Fatal(err)
	}
	if version != 1 || dirty {
		t.Fatalf("version %d dirty %v", version, dirty)
	}
	var accountsTable int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = DATABASE() AND table_name = 'schema_migrations'`).Scan(&accountsTable); err != nil {
		t.Fatal(err)
	}
	if accountsTable != 0 {
		t.Fatal("board migrate wrote accounts schema_migrations")
	}

	if err := insertUser(ctx, db, "user-ada", "ada", "Ada Lovelace"); err != nil {
		t.Fatal(err)
	}
	if err := insertUser(ctx, db, "user-grace", "grace", "Grace Hopper"); err != nil {
		t.Fatal(err)
	}
	users := &directory{names: map[string]string{"user-ada": "Ada Lovelace", "user-grace": "Grace Hopper"}}

	svc := items.New(store.NewMySQL(db), users)
	start := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	var n int
	svc.SetClock(func() time.Time {
		n++
		return start.Add(time.Duration(n) * time.Millisecond)
	})

	for i := 0; i < items.MaxList+1; i++ {
		if _, err := svc.Create(ctx, "user-ada", item.Input{Title: fmt.Sprintf("item-%03d", i)}); err != nil {
			t.Fatal(err)
		}
	}
	listed, err := svc.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != items.MaxList {
		t.Fatalf("len %d", len(listed))
	}
	if listed[0].Title != fmt.Sprintf("item-%03d", items.MaxList) {
		t.Fatalf("newest %s", listed[0].Title)
	}
	for _, it := range listed {
		if it.Title == "item-000" {
			t.Fatal("oldest item was returned")
		}
		if it.CreatedBy != "Ada Lovelace" {
			t.Fatalf("name %s", it.CreatedBy)
		}
	}

	desc := "  Too many tries  "
	source := "  https://example.com/x  "
	created, err := svc.Create(ctx, "user-grace", item.Input{
		Title: "  Rate-limit login  ", Description: &desc, Source: &source,
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.Title != "Rate-limit login" || created.CreatedBy != "Grace Hopper" {
		t.Fatalf("%+v", created)
	}
	if created.Description == nil || *created.Description != desc {
		t.Fatalf("description %#v", created.Description)
	}
	if created.Source == nil || *created.Source != "https://example.com/x" {
		t.Fatalf("source %#v", created.Source)
	}
	empty, err := svc.Create(ctx, "user-ada", item.Input{Title: "Dark mode for the board"})
	if err != nil {
		t.Fatal(err)
	}
	if empty.Description != nil || empty.Source != nil {
		t.Fatalf("optional %+v", empty)
	}
	if _, err := svc.Create(ctx, "user-ada", item.Input{Title: "   "}); !errors.Is(err, item.ErrInvalid) {
		t.Fatal(err)
	}

	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = store.Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	users.rename("user-ada", "Ada King")
	svc = items.New(store.NewMySQL(db), users)
	listed, err = svc.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) == 0 || listed[0].Title != "Dark mode for the board" || listed[0].CreatedBy != "Ada King" {
		t.Fatalf("after restart %+v", listed[0])
	}
	var sawGrace bool
	for _, it := range listed {
		if it.Title == "Rate-limit login" {
			sawGrace = true
			if it.CreatedBy != "Grace Hopper" || it.Description == nil || *it.Description != desc {
				t.Fatalf("grace %+v", it)
			}
		}
	}
	if !sawGrace {
		t.Fatal("missing rate-limit login after restart")
	}

	fixed := time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC)
	svc.SetClock(func() time.Time { return fixed })
	first, err := svc.Create(ctx, "user-ada", item.Input{Title: "same-first"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := svc.Create(ctx, "user-grace", item.Input{Title: "same-second"})
	if err != nil {
		t.Fatal(err)
	}
	listed, err = svc.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if listed[0].ID != second.ID || listed[1].ID != first.ID {
		t.Fatalf("tie order %s %s", listed[0].Title, listed[1].Title)
	}
	if !listed[0].CreatedAt.Equal(listed[1].CreatedAt) {
		t.Fatalf("times %s %s", listed[0].CreatedAt, listed[1].CreatedAt)
	}

	var wg sync.WaitGroup
	errCh := make(chan error, 2)
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, err := svc.Create(ctx, "user-ada", item.Input{Title: "concurrent-a"})
		errCh <- err
	}()
	go func() {
		defer wg.Done()
		_, err := svc.Create(ctx, "user-grace", item.Input{Title: "concurrent-b"})
		errCh <- err
	}()
	wg.Wait()
	close(errCh)
	for err := range errCh {
		if err != nil {
			t.Fatal(err)
		}
	}
	listed, err = svc.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var sawA, sawB bool
	for _, it := range listed {
		switch it.Title {
		case "concurrent-a":
			sawA = it.CreatedBy == "Ada King"
		case "concurrent-b":
			sawB = it.CreatedBy == "Grace Hopper"
		}
	}
	if !sawA || !sawB {
		t.Fatalf("concurrent results a %v b %v", sawA, sawB)
	}
}

// directory stands in for the accounts API.
type directory struct {
	mu    sync.Mutex
	names map[string]string
}

func (d *directory) rename(id, name string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.names[id] = name
}

func (d *directory) DisplayNames(_ context.Context, ids []string) (map[string]string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := map[string]string{}
	for _, id := range ids {
		if name, ok := d.names[id]; ok {
			out[id] = name
		}
	}
	return out, nil
}

func insertUser(ctx context.Context, db *sql.DB, id, subject, name string) error {
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	_, err := db.ExecContext(ctx, `
		INSERT INTO users (
			id, issuer, subject, email, display_name, avatar_url,
			created_at, updated_at, last_login_at
		) VALUES (?, ?, ?, ?, ?, NULL, ?, ?, ?)`,
		id, "https://idp.example", subject, subject+"@example.com", name, now, now, now,
	)
	return err
}

func execFile(ctx context.Context, db *sql.DB, path string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, string(raw))
	return err
}

func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("caller")
	}
	dir := filepath.Dir(file)
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found")
		}
		dir = parent
	}
}
