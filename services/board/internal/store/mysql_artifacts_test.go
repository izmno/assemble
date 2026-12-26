package store_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Izmno/assemble/pkg/item"                          // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/artifacts" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items"     // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/store"     // pragma: allowlist secret
)

func TestMigrateArtifactsFromVersion5(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	if err := store.Steps(testDSN, -17); err != nil {
		t.Fatal(err)
	}
	if version, dirty := migrationVersion(ctx, t, db); version != 5 || dirty {
		t.Fatalf("version %d dirty %v", version, dirty)
	}
	ids := []string{
		"11111111-1111-4111-8111-111111111111",
		"22222222-2222-4222-8222-222222222222",
		"33333333-3333-4333-8333-333333333333",
	}
	for _, id := range ids {
		if _, err := db.ExecContext(ctx, `
			INSERT INTO board_items (id, title, created_by, created_at, status, status_changed_at)
			VALUES (?, 'Kept', 'user-ada', '2026-12-11 12:00:00.123456', 'in_progress', '2026-12-11 12:00:00.123456')`, id); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	if version, dirty := migrationVersion(ctx, t, db); version != 22 || dirty {
		t.Fatalf("version %d dirty %v", version, dirty)
	}
	if got := artifactTable(ctx, t, db); got != 1 {
		t.Fatalf("table %d", got)
	}
	if got := artifactIndexes(ctx, t, db); got != 3 {
		t.Fatalf("indexes %d", got)
	}
	if got := artifactForeignKeys(ctx, t, db); got != 1 {
		t.Fatalf("foreign keys %d", got)
	}
	if got := itemCount(ctx, t, db); got != 3 {
		t.Fatalf("items %d", got)
	}
	if err := store.Steps(testDSN, -17); err != nil {
		t.Fatal(err)
	}
	if version, dirty := migrationVersion(ctx, t, db); version != 5 || dirty {
		t.Fatalf("down %d dirty %v", version, dirty)
	}
	if got := artifactTable(ctx, t, db); got != 0 {
		t.Fatalf("table %d", got)
	}
	if got := itemCount(ctx, t, db); got != 3 {
		t.Fatalf("items %d", got)
	}
}

func TestMySQLArtifactStations(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	const (
		ada      = "user-ada"
		stationA = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
		stationB = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	)
	users := &directory{names: map[string]string{ada: "Ada"}}
	created, err := items.New(store.NewMySQL(db), users).Create(ctx, ada, item.Input{Title: "Dark mode"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE board_items SET station_id = ?, status = 'in_progress' WHERE id = ?`, stationA, created.ID); err != nil {
		t.Fatal(err)
	}
	svc := artifacts.New(store.NewArtifacts(db), users)
	svc.SetDocs(stubDocs{})
	when := time.Date(2026, 12, 12, 8, 0, 0, 123456789, time.UTC)
	svc.SetClock(func() time.Time { return when })
	first, err := svc.Create(ctx, created.ID, artifacts.Input{UserID: ada, Content: "v1"})
	if err != nil || first.Version != 1 || first.StationID != stationA || first.Status != artifacts.StatusCurrent || !first.CreatedAt.Equal(when.UTC().Truncate(time.Microsecond)) {
		t.Fatalf("%v %+v", err, first)
	}
	if _, err := db.ExecContext(ctx, `UPDATE board_items SET station_id = ?, status = 'in_progress' WHERE id = ?`, stationB, created.ID); err != nil {
		t.Fatal(err)
	}
	second, err := svc.Create(ctx, created.ID, artifacts.Input{UserID: ada, Content: "v2"})
	if err != nil || second.Version != 1 || second.StationID != stationB {
		t.Fatalf("%v %+v", err, second)
	}
	if _, err := db.ExecContext(ctx, `UPDATE board_items SET status = 'changes_requested' WHERE id = ?`, created.ID); err != nil {
		t.Fatal(err)
	}
	note := "  keep  "
	third, err := svc.Create(ctx, created.ID, artifacts.Input{UserID: ada, Content: "v3", Note: &note})
	if err != nil || third.Version != 2 || third.StationID != stationB || third.Note == nil || *third.Note != "keep" || third.CreatedBy != "Ada" {
		t.Fatalf("%v %+v", err, third)
	}
	got := artifactRows(ctx, t, db, created.ID)
	want := []string{
		"1 " + stationA + " current v1",
		"1 " + stationB + " superseded v2",
		"2 " + stationB + " current v3",
	}
	if len(got) != len(want) {
		t.Fatalf("%q", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %q want %q", got, want)
		}
	}
	var status string
	var changed time.Time
	if err := db.QueryRowContext(ctx, `SELECT status, status_changed_at FROM board_items WHERE id = ?`, created.ID).Scan(&status, &changed); err != nil {
		t.Fatal(err)
	}
	if status != "awaiting_review" || !changed.Equal(third.CreatedAt) {
		t.Fatalf("status %s changed %s", status, changed)
	}
}

func TestMySQLArtifactSubmitRace(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	const (
		ada     = "user-ada"
		station = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	)
	users := &directory{names: map[string]string{ada: "Ada"}}
	created, err := items.New(store.NewMySQL(db), users).Create(ctx, ada, item.Input{Title: "Race"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE board_items SET station_id = ?, status = 'in_progress' WHERE id = ?`, station, created.ID); err != nil {
		t.Fatal(err)
	}
	svc := artifacts.New(store.NewArtifacts(db), users)
	svc.SetDocs(stubDocs{})
	var wg sync.WaitGroup
	start := make(chan struct{})
	var mu sync.Mutex
	okN, deny := 0, 0
	var other error
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := svc.Create(ctx, created.ID, artifacts.Input{UserID: ada, Content: "race"})
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				okN++
			case errors.Is(err, artifacts.ErrNotAccepting):
				deny++
			case other == nil:
				other = err
			}
		}()
	}
	close(start)
	wg.Wait()
	if okN != 1 || deny != 7 || other != nil {
		t.Fatalf("ok %d deny %d err %v", okN, deny, other)
	}
	var current int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM board_artifacts WHERE item_id = ? AND status = 'current'`, created.ID).Scan(&current); err != nil {
		t.Fatal(err)
	}
	if current != 1 {
		t.Fatalf("current %d", current)
	}
}

func artifactRows(ctx context.Context, t *testing.T, db *sql.DB, itemID string) []string {
	t.Helper()
	rows, err := db.QueryContext(ctx, `
		SELECT version, station_id, status, content
		FROM board_artifacts WHERE item_id = ?
		ORDER BY station_id, version`, itemID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var version int
		var stationID, status, content string
		if err := rows.Scan(&version, &stationID, &status, &content); err != nil {
			t.Fatal(err)
		}
		out = append(out, strconv.Itoa(version)+" "+stationID+" "+status+" "+content)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func artifactTable(ctx context.Context, t *testing.T, db *sql.DB) int {
	t.Helper()
	return schemaCount(ctx, t, db, `
		SELECT COUNT(*) FROM information_schema.tables
		WHERE table_schema = DATABASE() AND table_name = 'board_artifacts'`)
}

func artifactIndexes(ctx context.Context, t *testing.T, db *sql.DB) int {
	t.Helper()
	return schemaCount(ctx, t, db, `
		SELECT COUNT(DISTINCT index_name) FROM information_schema.statistics
		WHERE table_schema = DATABASE() AND table_name = 'board_artifacts'
			AND index_name IN ('board_artifacts_seq', 'board_artifacts_version', 'board_artifacts_current')`)
}

func artifactForeignKeys(ctx context.Context, t *testing.T, db *sql.DB) int {
	t.Helper()
	return schemaCount(ctx, t, db, `
		SELECT COUNT(*) FROM information_schema.referential_constraints
		WHERE constraint_schema = DATABASE() AND table_name = 'board_artifacts'
			AND constraint_name = 'board_artifacts_item_fk'`)
}

func itemCount(ctx context.Context, t *testing.T, db *sql.DB) int {
	t.Helper()
	return schemaCount(ctx, t, db, `SELECT COUNT(*) FROM board_items`)
}

func TestMySQLArtifactReads(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	const (
		itemA    = "11111111-1111-4111-8111-111111111111"
		itemB    = "22222222-2222-4222-8222-222222222222"
		stationA = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
		stationB = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
		stationC = "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
	)
	t0 := time.Date(2026, 12, 12, 8, 0, 0, 123456000, time.UTC)
	t1 := t0.Add(time.Hour)
	t2 := t0.Add(2 * time.Hour)
	for _, id := range []string{itemA, itemB} {
		if _, err := db.ExecContext(ctx, `
			INSERT INTO board_items (id, title, created_by, created_at, status, status_changed_at)
			VALUES (?, 'Dark mode', 'user-ada', ?, 'in_progress', ?)`, id, t0, t0); err != nil {
			t.Fatal(err)
		}
	}
	note := "keep"
	body := strings.Repeat("á", 100000)
	insert := func(id, itemID, stationID string, version int, status, content string, n *string, at time.Time) {
		t.Helper()
		var stored sql.NullString
		if n != nil {
			stored = sql.NullString{String: *n, Valid: true}
		}
		if _, err := db.ExecContext(ctx, `
			INSERT INTO board_artifacts (
				id, item_id, station_id, version, type, status, content, note, created_by, created_at
			) VALUES (?, ?, ?, ?, 'text', ?, ?, ?, 'user-ada', ?)`,
			id, itemID, stationID, version, status, content, stored, at); err != nil {
			t.Fatal(err)
		}
	}
	insert("aaaaaaaa-1111-4111-8111-111111111111", itemA, stationA, 1, "superseded", "old", nil, t0)
	insert("bbbbbbbb-1111-4111-8111-111111111111", itemA, stationB, 1, "outdated", body, nil, t1)
	insert("cccccccc-1111-4111-8111-111111111111", itemA, stationA, 2, "current", "tie-a", &note, t2)
	insert("dddddddd-1111-4111-8111-111111111111", itemA, stationB, 2, "superseded", "tie-b", nil, t2)
	insert("eeeeeeee-1111-4111-8111-111111111111", itemB, stationA, 2, "current", "other", nil, t2)

	arts := store.NewArtifacts(db)
	listed, err := arts.List(ctx, itemA)
	if err != nil || len(listed) != 4 {
		t.Fatalf("%v len %d", err, len(listed))
	}
	want := []string{"2 " + stationB + " superseded", "2 " + stationA + " current", "1 " + stationB + " outdated", "1 " + stationA + " superseded"}
	for i, row := range listed {
		got := strconv.Itoa(row.Version) + " " + row.StationID + " " + row.Status
		if got != want[i] || row.Content != "" || row.UserID != "user-ada" {
			t.Fatalf("%d %s content %q user %s", i, got, row.Content, row.UserID)
		}
	}
	if listed[0].Note != nil || listed[2].Note != nil || listed[1].Note == nil || *listed[1].Note != note || !listed[0].CreatedAt.Equal(t2) || !listed[1].CreatedAt.Equal(t2) {
		t.Fatalf("note %+v %+v", listed[0].Note, listed[1].Note)
	}
	got, err := arts.Get(ctx, itemA, stationB, 1)
	if err != nil || got.Content != body || got.Status != "outdated" || got.Note != nil || !got.CreatedAt.Equal(t1) {
		t.Fatalf("%v runes %d status %s", err, len([]rune(got.Content)), got.Status)
	}
	if _, err := arts.Get(ctx, itemA, stationC, 2); !errors.Is(err, artifacts.ErrNotFound) {
		t.Fatalf("station %v", err)
	}
	if _, err := arts.Get(ctx, itemB, stationA, 1); !errors.Is(err, artifacts.ErrNotFound) {
		t.Fatalf("item %v", err)
	}
	later := t2.Add(time.Minute)
	extra := artifacts.MaxList + 1 - 4
	for i := 0; i < extra; i++ {
		insert(fmt.Sprintf("00000000-0000-4000-8000-%012d", i), itemA, stationA, 3+i, "superseded", "n", nil, later)
	}
	listed, err = arts.List(ctx, itemA)
	if err != nil || len(listed) != artifacts.MaxList || listed[0].Version != 2+extra {
		t.Fatalf("%v len %d first %d", err, len(listed), listed[0].Version)
	}
	sawOld := false
	tieB, tieA := -1, -1
	for i, row := range listed {
		if row.Version == 1 && row.StationID == stationA {
			sawOld = true
		}
		if row.Version == 2 && row.StationID == stationB {
			tieB = i
		}
		if row.Version == 2 && row.StationID == stationA {
			tieA = i
		}
	}
	if sawOld || tieB < 0 || tieA < 0 || tieB > tieA {
		t.Fatalf("old %v tie %d %d", sawOld, tieB, tieA)
	}
}

func schemaCount(ctx context.Context, t *testing.T, db *sql.DB, query string) int {
	t.Helper()
	var n int
	if err := db.QueryRowContext(ctx, query).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
