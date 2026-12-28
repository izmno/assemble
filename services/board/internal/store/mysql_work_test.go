package store_test

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/board/internal/items" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/store" // pragma: allowlist secret
)

func TestMySQLWorkQueries(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	const s1, s2 = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	t1 := time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC)
	t2 := t1.Add(time.Hour)
	t3 := t1.Add(2 * time.Hour)
	putItem(ctx, t, db, "00000000-0000-4000-8000-000000000001", "", "in_progress", t1)
	putItem(ctx, t, db, "00000000-0000-4000-8000-000000000002", s1, "in_progress", t2)
	putItem(ctx, t, db, "00000000-0000-4000-8000-000000000003", s1, "in_progress", t2)
	putItem(ctx, t, db, "00000000-0000-4000-8000-000000000004", s1, "changes_requested", t1)
	putItem(ctx, t, db, "00000000-0000-4000-8000-000000000005", s2, "in_progress", t3)
	putItem(ctx, t, db, "00000000-0000-4000-8000-000000000006", s1, "done", t1)
	putItem(ctx, t, db, "00000000-0000-4000-8000-000000000007", s1, "inspecting", t1)
	putItem(ctx, t, db, "00000000-0000-4000-8000-000000000008", s1, "awaiting_review", t2)
	putArt(ctx, t, db, "00000000-0000-4000-8000-000000000004", s1, 1, "superseded", "old")
	putArt(ctx, t, db, "00000000-0000-4000-8000-000000000004", s1, 2, "current", "new")
	putArt(ctx, t, db, "00000000-0000-4000-8000-000000000004", s1, 3, "outdated", "left")
	if _, err := db.ExecContext(ctx, `INSERT INTO board_inspections (id, item_id, station_id, artifact_version, created_by, kind, verdict, findings, major_findings, created_at, superseded_at) VALUES ('00000000-0000-4000-8000-000000000011', '00000000-0000-4000-8000-000000000004', ?, 2, 'user-ada', 'human', 'pass', '[]', 0, ?, ?), ('00000000-0000-4000-8000-000000000012', '00000000-0000-4000-8000-000000000004', ?, 2, 'user-grace', 'agent', 'findings', '[{"text":"gap","severity":"major"}]', 1, ?, NULL)`, s1, t2, t3, s1, t3); err != nil {
		t.Fatal(err)
	}
	w := store.NewWork(db)
	builders, err := w.ListBuilder(ctx, "")
	if err != nil || workIDs(builders) != "00000000-0000-4000-8000-000000000004,00000000-0000-4000-8000-000000000002,00000000-0000-4000-8000-000000000003,00000000-0000-4000-8000-000000000005" {
		t.Fatalf("%v %s", err, workIDs(builders))
	}
	at, err := w.ListBuilder(ctx, s1)
	if err != nil || workIDs(at) != "00000000-0000-4000-8000-000000000004,00000000-0000-4000-8000-000000000002,00000000-0000-4000-8000-000000000003" {
		t.Fatalf("station %v %s", err, workIDs(at))
	}
	inspectors, err := w.ListInspector(ctx, s1)
	if err != nil || workIDs(inspectors) != "00000000-0000-4000-8000-000000000007,00000000-0000-4000-8000-000000000008" {
		t.Fatalf("inspector %v %s", err, workIDs(inspectors))
	}
	cur, found, err := w.Current(ctx, "00000000-0000-4000-8000-000000000004", s1)
	if err != nil || !found || cur.Version != 2 || cur.Status != "current" {
		t.Fatalf("current %v %v %+v", err, found, cur)
	}
	_, found, err = w.Current(ctx, "00000000-0000-4000-8000-000000000007", s1)
	if err != nil || found {
		t.Fatalf("missing %v %v", err, found)
	}
	ins, err := w.Inspections(ctx, "00000000-0000-4000-8000-000000000004", s1, 2)
	if err != nil || len(ins) != 1 || ins[0].UserID != "user-grace" || ins[0].Kind != "agent" || len(ins[0].Findings) != 1 || ins[0].AgentID != nil {
		t.Fatalf("inspections %v %+v", err, ins)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO board_artifacts (id, item_id, station_id, version, type, status, created_by, created_at) VALUES ('10000000-0000-4000-8000-000000000021', '00000000-0000-4000-8000-000000000008', ?, 1, 'text', 'current', 'user-ada', ?)`, s1, t2); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO board_inspections (id, item_id, station_id, artifact_version, created_by, agent_id, agent_name, kind, verdict, findings, major_findings, created_at) VALUES ('00000000-0000-4000-8000-000000000013', '00000000-0000-4000-8000-000000000008', ?, 1, 'user-ada', '51d0aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa', 'Size checker', 'agent', 'pass', '[]', 0, ?)`, s1, t2); err != nil {
		t.Fatal(err)
	}
	named, err := w.Inspections(ctx, "00000000-0000-4000-8000-000000000008", s1, 1)
	if err != nil || len(named) != 1 || named[0].UserID != "user-ada" || named[0].AgentID == nil || *named[0].AgentID != "51d0aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa" || named[0].AgentName == nil || *named[0].AgentName != "Size checker" {
		t.Fatalf("named %v %+v", err, named)
	}
}

func putItem(ctx context.Context, t *testing.T, db *sql.DB, id, station, status string, at time.Time) {
	t.Helper()
	var sid any
	if station != "" {
		sid = station
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO board_items (id, title, created_by, created_at, station_id, status, status_changed_at) VALUES (?, ?, 'user-ada', ?, ?, ?, ?)`, id, id, at, sid, status, at); err != nil {
		t.Fatal(err)
	}
}

func putArt(ctx context.Context, t *testing.T, db *sql.DB, item, station string, version int, status, content string) {
	t.Helper()
	_ = content
	if _, err := db.ExecContext(ctx, `INSERT INTO board_artifacts (id, item_id, station_id, version, type, status, created_by, created_at) VALUES (?, ?, ?, ?, 'text', ?, 'user-ada', ?)`, fmt.Sprintf("10000000-0000-4000-8000-%012d", version), item, station, version, status, time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
}

func workIDs(rows []items.Record) string {
	ids := make([]string, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	return strings.Join(ids, ",")
}
