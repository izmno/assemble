package store_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go/modules/mysql"

	"github.com/Izmno/assemble/pkg/item"                      // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/store" // pragma: allowlist secret
)

// testDSN is BOARD_TEST_DSN, or a MySQL container started for this package.
// It is empty when neither is available, and the tests skip.
var testDSN string

func TestMain(m *testing.M) {
	testDSN = os.Getenv("BOARD_TEST_DSN")
	if testDSN != "" {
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
		fmt.Fprintf(os.Stderr, "mysql: %v\n", err)
		os.Exit(1)
	}
	testDSN, err = mysqlC.ConnectionString(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "dsn: %v\n", err)
		_ = mysqlC.Terminate(context.Background())
		os.Exit(1)
	}
	code := m.Run()
	_ = mysqlC.Terminate(context.Background())
	os.Exit(code)
}

// emptyDB drops every table the tests create and returns an open pool.
func emptyDB(ctx context.Context, t *testing.T) *sql.DB {
	t.Helper()
	if testDSN == "" {
		t.Skip("docker or BOARD_TEST_DSN is required")
	}
	db, err := store.Open(testDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := store.Wait(ctx, db, 30*time.Second); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `DROP TABLE IF EXISTS board_project_rules_revisions, board_project_rules, board_project_lock, board_projects, board_item_flags, board_item_links, board_item_properties, board_item_revisions, board_changes, board_change_log, board_claims, board_inspections, board_decisions, board_artifacts, board_messages, board_items, items, board_schema_migrations, users`); err != nil {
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

func TestMySQLItemsSurviveRestart(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	dsn := testDSN
	db := emptyDB(ctx, t)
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
	if version != 29 || dirty {
		t.Fatalf("version %d dirty %v", version, dirty)
	}
	// The board migrates into a database without any accounts table, and
	// creates nothing but its own.
	if got := tables(ctx, t, db); got != "board_artifacts,board_change_log,board_changes,board_claims,board_decisions,board_inspections,board_item_flags,board_item_links,board_item_properties,board_item_revisions,board_items,board_messages,board_project_lock,board_project_rules,board_project_rules_revisions,board_projects,board_schema_migrations" {
		t.Fatalf("tables %s", got)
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
	listed, err := svc.List(ctx, items.Filter{})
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
	if created.StationID != nil || created.Status != items.StatusInProgress || !created.StatusChangedAt.Equal(created.CreatedAt) {
		t.Fatalf("status %+v", created)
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
	listed, err = svc.List(ctx, items.Filter{})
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
	listed, err = svc.List(ctx, items.Filter{})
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
	listed, err = svc.List(ctx, items.Filter{})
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

func TestMigrateDropsLegacyUserForeignKey(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	// The state a shared database was in before ADR 0001: version 1 applied,
	// with items referencing the accounts users table.
	for _, stmt := range []string{
		`CREATE TABLE users (id CHAR(36) NOT NULL, PRIMARY KEY (id)) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`,
		`CREATE TABLE items (
			id CHAR(36) NOT NULL,
			title VARCHAR(200) NOT NULL,
			description VARCHAR(5000) NULL,
			source TEXT NULL,
			created_by CHAR(36) NOT NULL,
			created_at DATETIME(6) NOT NULL,
			seq BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
			PRIMARY KEY (id),
			UNIQUE KEY items_seq (seq),
			KEY items_recent (created_at, seq),
			CONSTRAINT items_user_fk FOREIGN KEY (created_by) REFERENCES users (id)
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`,
		`CREATE TABLE board_schema_migrations (version BIGINT NOT NULL, dirty BOOLEAN NOT NULL, PRIMARY KEY (version))`,
		`INSERT INTO board_schema_migrations (version, dirty) VALUES (1, false)`,
		`INSERT INTO users (id) VALUES ('user-ada')`,
		`INSERT INTO items (id, title, created_by, created_at) VALUES ('item-1', 'Kept', 'user-ada', '2026-12-11 12:00:00')`,
	} {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}

	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}

	var refs, idx int
	if err := db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM information_schema.referential_constraints
		WHERE constraint_schema = DATABASE() AND table_name = 'board_items'`).Scan(&refs); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM information_schema.statistics
		WHERE table_schema = DATABASE() AND table_name = 'board_items' AND index_name = 'items_user_fk'`).Scan(&idx); err != nil {
		t.Fatal(err)
	}
	if refs != 0 || idx != 0 {
		t.Fatalf("foreign keys %d, leftover index %d", refs, idx)
	}
	// Without the constraint, the users table can go and the item stays.
	if _, err := db.ExecContext(ctx, `DROP TABLE users`); err != nil {
		t.Fatal(err)
	}
	listed, err := store.NewMySQL(db).List(ctx, items.Selection{})
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 1 || listed[0].ID != "item-1" || listed[0].UserID != "user-ada" {
		t.Fatalf("items %+v", listed)
	}
	if listed[0].StationID != nil || listed[0].Status != items.StatusInProgress || !listed[0].StatusChangedAt.Equal(listed[0].CreatedAt) {
		t.Fatalf("backfill %+v", listed[0])
	}
}

func TestMigrateAddsStationStatusToExistingRows(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	if err := store.Steps(testDSN, -26); err != nil {
		t.Fatal(err)
	}
	if version, dirty := migrationVersion(ctx, t, db); version != 3 || dirty {
		t.Fatalf("version %d dirty %v", version, dirty)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO board_items (id, title, created_by, created_at)
		VALUES ('11111111-1111-4111-8111-111111111111', 'Kept', 'user-ada', '2026-12-11 12:00:00.123456')`); err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	if version, dirty := migrationVersion(ctx, t, db); version != 29 || dirty {
		t.Fatalf("version %d dirty %v", version, dirty)
	}
	if got := stationColumns(ctx, t, db); got != 3 {
		t.Fatalf("columns %d", got)
	}
	if got := stationIndex(ctx, t, db); got == 0 {
		t.Fatal("missing station index")
	}
	listed, err := store.NewMySQL(db).List(ctx, items.Selection{})
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 1 || listed[0].StationID != nil || listed[0].Status != "in_progress" || !listed[0].StatusChangedAt.Equal(listed[0].CreatedAt) {
		t.Fatalf("%+v", listed)
	}
}

func TestMigrateDownDropsStationStatus(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO board_items (id, title, created_by, created_at, status, status_changed_at)
		VALUES ('11111111-1111-4111-8111-111111111111', 'Kept', 'user-ada', '2026-12-11 12:00:00.123456', 'in_progress', '2026-12-11 12:00:00.123456')`); err != nil {
		t.Fatal(err)
	}
	if err := store.Steps(testDSN, -26); err != nil {
		t.Fatal(err)
	}
	if version, dirty := migrationVersion(ctx, t, db); version != 3 || dirty {
		t.Fatalf("version %d dirty %v", version, dirty)
	}
	if got := stationColumns(ctx, t, db); got != 0 {
		t.Fatalf("columns %d", got)
	}
	if got := stationIndex(ctx, t, db); got != 0 {
		t.Fatalf("index %d", got)
	}
	var title string
	if err := db.QueryRowContext(ctx, `SELECT title FROM board_items WHERE id = '11111111-1111-4111-8111-111111111111'`).Scan(&title); err != nil {
		t.Fatal(err)
	}
	if title != "Kept" {
		t.Fatalf("title %s", title)
	}
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	listed, err := store.NewMySQL(db).List(ctx, items.Selection{})
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 1 || listed[0].StationID != nil || listed[0].Status != "in_progress" || !listed[0].StatusChangedAt.Equal(listed[0].CreatedAt) {
		t.Fatalf("after up %+v", listed)
	}
}

func TestMySQLListFilters(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	users := &directory{names: map[string]string{"user-ada": "Ada"}}
	svc := items.New(store.NewMySQL(db), users)
	fixed := time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC)
	var n int
	svc.SetClock(func() time.Time {
		n++
		return fixed.Add(time.Duration(n) * time.Millisecond)
	})
	for _, title := range []string{"inbox-a", "inbox-b"} {
		if _, err := svc.Create(ctx, "user-ada", item.Input{Title: title}); err != nil {
			t.Fatal(err)
		}
	}
	station := "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee"
	other := "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	for i := 0; i <= items.MaxList; i++ {
		created := time.Date(2026, 12, 11, 12, 0, 0, i*1000, time.UTC)
		id := fmt.Sprintf("00000000-0000-4000-8000-%012d", i)
		if _, err := db.ExecContext(ctx, `
			INSERT INTO board_items (id, title, created_by, created_at, station_id, status, status_changed_at)
			VALUES (?, ?, 'user-ada', ?, ?, 'in_progress', ?)`,
			id, fmt.Sprintf("st-%03d", i), created, station, created); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO board_items (id, title, created_by, created_at, station_id, status, status_changed_at)
		VALUES ('22222222-2222-4222-8222-222222222222', 'other', 'user-ada', '2026-12-11 13:00:00', ?, 'in_progress', '2026-12-11 13:00:00')`,
		other); err != nil {
		t.Fatal(err)
	}

	inbox, err := svc.List(ctx, items.Filter{Inbox: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(inbox) != 2 || inbox[0].Title != "inbox-b" || inbox[1].Title != "inbox-a" {
		t.Fatalf("inbox %+v", inbox)
	}
	for _, it := range inbox {
		if it.StationID != nil || it.Status != items.StatusInProgress {
			t.Fatalf("inbox item %+v", it)
		}
	}

	raw := strings.ToUpper(station)
	filter, err := items.ParseFilter(&raw)
	if err != nil || filter.StationID != station {
		t.Fatalf("filter %+v %v", filter, err)
	}
	listed, err := svc.List(ctx, filter)
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != items.MaxList || listed[0].Title != fmt.Sprintf("st-%03d", items.MaxList) {
		t.Fatalf("len %d newest %s", len(listed), listed[0].Title)
	}
	for _, it := range listed {
		if it.Title == "st-000" {
			t.Fatal("oldest station item was returned")
		}
		if it.StationID == nil || *it.StationID != station || it.Status != "in_progress" || !it.StatusChangedAt.Equal(it.CreatedAt) {
			t.Fatalf("%+v", it)
		}
	}
	unknown, err := svc.List(ctx, items.Filter{StationID: "cccccccc-cccc-4ccc-8ccc-cccccccccccc"})
	if err != nil {
		t.Fatal(err)
	}
	if unknown == nil || len(unknown) != 0 {
		t.Fatalf("%#v", unknown)
	}
}

func migrationVersion(ctx context.Context, t *testing.T, db *sql.DB) (int, bool) {
	t.Helper()
	var version int
	var dirty bool
	if err := db.QueryRowContext(ctx, `SELECT version, dirty FROM board_schema_migrations`).Scan(&version, &dirty); err != nil {
		t.Fatal(err)
	}
	return version, dirty
}

func stationColumns(ctx context.Context, t *testing.T, db *sql.DB) int {
	t.Helper()
	var n int
	err := db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM information_schema.columns
		WHERE table_schema = DATABASE() AND table_name = 'board_items'
			AND column_name IN ('station_id', 'status', 'status_changed_at')`).Scan(&n)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func stationIndex(ctx context.Context, t *testing.T, db *sql.DB) int {
	t.Helper()
	var n int
	err := db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM information_schema.statistics
		WHERE table_schema = DATABASE() AND table_name = 'board_items'
			AND index_name = 'board_items_station_recent'`).Scan(&n)
	if err != nil {
		t.Fatal(err)
	}
	return n
}
