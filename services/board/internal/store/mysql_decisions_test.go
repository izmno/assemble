package store_test

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/board/internal/decisions" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/store"     // pragma: allowlist secret
)

const decisionItem = "9a3e1f00-0000-4000-8000-000000000001"

func TestMySQLListDecisions(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	seedDecisionItem(ctx, t, db)
	svc := decisions.New(store.NewDecisions(db), &directory{})

	stA := "9b000000-0000-4000-8000-000000000003"
	stB := "9b000000-0000-4000-8000-000000000004"
	target := "7a20c1d4-0000-4000-8000-000000000001"
	t0 := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	t1 := t0.Add(time.Microsecond)
	t2 := time.Date(2026, 12, 11, 20, 0, 0, 0, time.UTC)
	t3 := t2.Add(time.Second)
	insertDecision(ctx, t, db, 1, stA, "approved", 1, nil, t0)
	insertDecision(ctx, t, db, 2, stA, "approved", 2, nil, t1)
	insertDecision(ctx, t, db, 3, stA, "approved", 3, nil, t2)
	insertDecision(ctx, t, db, 4, stB, "sent_back", 1, &target, t2)
	insertDecision(ctx, t, db, 5, stB, "sent_back", 2, &target, t3)

	got := listDecisions(ctx, t, svc, decisions.Query{})
	if len(got) != 5 || got[0].Decision != decisions.DecisionSendBack || got[1].StationID != stB || !got[1].At.Equal(t2) || got[2].StationID != stA || got[2].Decision != decisions.DecisionApprove || !got[2].At.Equal(t2) || !got[4].At.Equal(t0) {
		t.Fatalf("order %+v", got)
	}
	if got[0].TargetStationID == nil || *got[0].TargetStationID != target || got[2].TargetStationID != nil || got[4].TargetStationID != nil {
		t.Fatalf("targets %+v", got)
	}
	changes := decisions.DecisionRequestChanges
	got = listDecisions(ctx, t, svc, decisions.Query{Decision: &changes})
	if len(got) != 0 {
		t.Fatalf("changes %+v", got)
	}
	back := decisions.DecisionSendBack
	got = listDecisions(ctx, t, svc, decisions.Query{Decision: &back})
	if len(got) != 2 || got[0].At.Before(got[1].At) || got[1].Decision != decisions.DecisionSendBack {
		t.Fatalf("filter %+v", got)
	}
	since := t1.Format(time.RFC3339Nano)
	got = listDecisions(ctx, t, svc, decisions.Query{Since: &since})
	if len(got) != 4 || !got[len(got)-1].At.Equal(t1) {
		t.Fatalf("since %+v", got)
	}
	edge := t2.Format(time.RFC3339Nano)
	approve := decisions.DecisionApprove
	got = listDecisions(ctx, t, svc, decisions.Query{Decision: &approve, Since: &edge})
	if len(got) != 1 || !got[0].At.Equal(t2) || got[0].StationID != stA || got[0].Decision != decisions.DecisionApprove {
		t.Fatalf("since+type %+v", got)
	}
	future := "2099-01-01T00:00:00Z"
	got = listDecisions(ctx, t, svc, decisions.Query{Since: &future})
	if len(got) != 0 {
		t.Fatalf("future %+v", got)
	}

	if _, err := db.ExecContext(ctx, `DELETE FROM board_decisions`); err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	const n = 105
	for i := 0; i < n; i++ {
		insertDecision(ctx, t, db, 100+i, stationN(i), "approved", i+1, nil, base.Add(time.Duration(i/3)*time.Second))
	}
	page, err := svc.List(ctx, decisions.Query{})
	if err != nil || len(page.Decisions) != decisions.PageSize || page.Next == nil {
		t.Fatalf("page1 %d %v %v", len(page.Decisions), page.Next, err)
	}
	first := stationsOf(page.Decisions)
	insertDecision(ctx, t, db, 999, stationN(1000), "approved", 1, nil, base.Add(48*time.Hour))
	page2, err := svc.List(ctx, decisions.Query{Cursor: page.Next})
	if err != nil || page2.Next != nil || len(page2.Decisions) != n-decisions.PageSize {
		t.Fatalf("page2 %d %v %v", len(page2.Decisions), page2.Next, err)
	}
	all := append(append([]string{}, first...), stationsOf(page2.Decisions)...)
	if len(all) != n || !page.Decisions[len(page.Decisions)-1].At.Equal(page2.Decisions[0].At) {
		t.Fatalf("len %d tie %v", len(all), page.Decisions[len(page.Decisions)-1].At)
	}
	for i, id := range all {
		if id != stationN(n-1-i) {
			t.Fatalf("pos %d got %s", i, id)
		}
	}
}

func TestMigrateDecisionListIndex(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	if version, dirty := migrationVersion(ctx, t, db); version != 29 || dirty {
		t.Fatalf("version %d dirty %v", version, dirty)
	}
	if err := store.Steps(testDSN, -21); err != nil {
		t.Fatal(err)
	}
	if version, dirty := migrationVersion(ctx, t, db); version != 8 || dirty || decisionIndex(ctx, t, db) != "" {
		t.Fatalf("down %d dirty %v index %q", version, dirty, decisionIndex(ctx, t, db))
	}
	seedDecisionItem(ctx, t, db)
	insertDecision(ctx, t, db, 1, "9b000000-0000-4000-8000-000000000003", "approved", 1, nil, time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC))
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	if version, dirty := migrationVersion(ctx, t, db); version != 29 || dirty || decisionIndex(ctx, t, db) != "decision,created_at,seq" || decisionCount(ctx, t, db) != 1 {
		t.Fatalf("up %d dirty %v index %q rows %d", version, dirty, decisionIndex(ctx, t, db), decisionCount(ctx, t, db))
	}
	page, err := decisions.New(store.NewDecisions(db), &directory{}).List(ctx, decisions.Query{})
	if err != nil || len(page.Decisions) != 1 || page.Decisions[0].Decision != decisions.DecisionApprove || page.Decisions[0].TargetStationID != nil || page.Next != nil {
		t.Fatalf("%v %+v", err, page.Decisions)
	}
	if err := store.Steps(testDSN, -21); err != nil {
		t.Fatal(err)
	}
	if version, dirty := migrationVersion(ctx, t, db); version != 8 || dirty || decisionIndex(ctx, t, db) != "" || decisionCount(ctx, t, db) != 1 {
		t.Fatalf("down %d dirty %v index %q rows %d", version, dirty, decisionIndex(ctx, t, db), decisionCount(ctx, t, db))
	}
}

func TestMigrateDecisionWidth(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	if got := decisionColumn(ctx, t, db); got != "varchar(32)|NO|none|utf8mb4|utf8mb4_unicode_ci" {
		t.Fatalf("up %s", got)
	}
	seedDecisionItem(ctx, t, db)
	insertDecision(ctx, t, db, 1, "9b000000-0000-4000-8000-000000000003", "approved", 1, nil, time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC))
	if err := store.Steps(testDSN, -12); err != nil {
		t.Fatal(err)
	}
	if version, dirty := migrationVersion(ctx, t, db); version != 17 || dirty || decisionColumn(ctx, t, db) != "varchar(16)|NO|none|utf8mb4|utf8mb4_unicode_ci" || decisionCount(ctx, t, db) != 1 {
		t.Fatalf("down %d dirty %v column %s", version, dirty, decisionColumn(ctx, t, db))
	}
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	insertDecision(ctx, t, db, 2, "9b000000-0000-4000-8000-000000000003", "changes_requested", 2, nil, time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC))
	if err := store.Steps(testDSN, -12); err == nil {
		t.Fatal("down kept a changes_requested row in 16 characters")
	}
}

func decisionColumn(ctx context.Context, t *testing.T, db *sql.DB) string {
	t.Helper()
	var got string
	if err := db.QueryRowContext(ctx, `SELECT CONCAT(column_type,'|',is_nullable,'|',IFNULL(column_default,'none'),'|',character_set_name,'|',collation_name)
		FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = 'board_decisions' AND column_name = 'decision'`).Scan(&got); err != nil {
		t.Fatal(err)
	}
	return got
}

func seedDecisionItem(ctx context.Context, t *testing.T, db *sql.DB) {
	t.Helper()
	_, err := db.ExecContext(ctx, `INSERT INTO board_items
		(id, title, created_by, created_at, station_id, status, status_changed_at)
		VALUES (?, 'Login rate limit', 'user-ada', '2026-12-01 00:00:00.000000',
			'9b000000-0000-4000-8000-000000000003', 'awaiting_review', '2026-12-01 00:00:00.000000')`, decisionItem)
	if err != nil {
		t.Fatal(err)
	}
}

func insertDecision(ctx context.Context, t *testing.T, db *sql.DB, n int, station, decision string, version int, target *string, at time.Time) {
	t.Helper()
	var tgt any
	if target != nil {
		tgt = *target
	}
	id := fmt.Sprintf("d0000000-0000-4000-8000-%012x", n)
	if _, err := db.ExecContext(ctx, `INSERT INTO board_decisions
		(id, item_id, station_id, artifact_version, decision, target_station_id, decided_by, created_at)
		VALUES (?, ?, ?, ?, ?, ?, 'user-ada', ?)`, id, decisionItem, station, version, decision, tgt, at); err != nil {
		t.Fatal(err)
	}
}

func stationN(i int) string {
	return fmt.Sprintf("9b000000-0000-4000-8000-%012x", i+1)
}

func listDecisions(ctx context.Context, t *testing.T, svc *decisions.Service, q decisions.Query) []decisions.Decision {
	t.Helper()
	var all []decisions.Decision
	for range 6 {
		page, err := svc.List(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		if page.Decisions == nil {
			t.Fatal("nil slice")
		}
		all = append(all, page.Decisions...)
		if page.Next == nil {
			return all
		}
		q.Cursor = page.Next
	}
	t.Fatal("too many pages")
	return nil
}

func stationsOf(rows []decisions.Decision) []string {
	out := make([]string, len(rows))
	for i, row := range rows {
		out[i] = row.StationID
	}
	return out
}

func decisionIndex(ctx context.Context, t *testing.T, db *sql.DB) string {
	t.Helper()
	var cols sql.NullString
	err := db.QueryRowContext(ctx, `SELECT GROUP_CONCAT(column_name ORDER BY seq_in_index)
		FROM information_schema.statistics
		WHERE table_schema = DATABASE() AND table_name = 'board_decisions'
			AND index_name = 'board_decisions_recent'`).Scan(&cols)
	if err != nil {
		t.Fatal(err)
	}
	return cols.String
}

func TestMySQLListDecisionsByItem(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	seedDecisionItem(ctx, t, db)
	other := "9a3e1f00-0000-4000-8000-000000000002"
	if _, err := db.ExecContext(ctx, `INSERT INTO board_items
		(id, title, created_by, created_at, station_id, status, status_changed_at)
		SELECT ?, 'Other item', created_by, created_at, station_id, status, status_changed_at
		FROM board_items WHERE id = ?`, other, decisionItem); err != nil {
		t.Fatal(err)
	}
	users := &directory{names: map[string]string{"user-ada": "Ada Lovelace"}}
	svc := decisions.New(store.NewDecisions(db), users)

	base := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	const n = 105
	for i := 0; i < n; i++ {
		at := base.Add(time.Duration(i/3) * time.Second)
		insertItemDecision(ctx, t, db, 100+i, decisionItem, stationN(i), "approved", nil, "user-ada", at)
		insertItemDecision(ctx, t, db, 300+i, other, stationN(i), "approved", nil, "user-ada", at)
	}
	split := "Split it"
	last := base.Add(time.Hour)
	insertItemDecision(ctx, t, db, 500, decisionItem, stationN(500), "sent_back", &split, "user-ada", last)
	insertItemDecision(ctx, t, db, 501, decisionItem, stationN(501), "approved", nil, "user-gone", last.Add(time.Second))

	id := decisionItem
	got := listDecisions(ctx, t, svc, decisions.Query{ItemID: &id})
	if len(got) != n+2 {
		t.Fatalf("len %d", len(got))
	}
	gone, asked := got[0], got[1]
	if gone.StationID != stationN(501) || gone.DecidedBy != "" || gone.Comment != nil || gone.ArtifactVersion != 2 {
		t.Fatalf("removed decider %+v", gone)
	}
	if asked.Decision != decisions.DecisionSendBack || asked.Comment == nil || *asked.Comment != "Split it" || asked.DecidedBy != "Ada Lovelace" || asked.ArtifactVersion != 2 {
		t.Fatalf("commented %+v", asked)
	}
	for i, d := range got[2:] {
		if d.ItemID != decisionItem || d.StationID != stationN(n-1-i) {
			t.Fatalf("pos %d got %+v", i, d)
		}
	}

	back := decisions.DecisionSendBack
	got = listDecisions(ctx, t, svc, decisions.Query{ItemID: &id, Decision: &back})
	if len(got) != 1 || got[0].StationID != stationN(500) {
		t.Fatalf("item and decision %+v", got)
	}
	since := last.Format(time.RFC3339Nano)
	got = listDecisions(ctx, t, svc, decisions.Query{ItemID: &id, Since: &since})
	if len(got) != 2 {
		t.Fatalf("item and since %+v", got)
	}
	unknown := "9a3e1f00-0000-4000-8000-0000000000ff"
	page, err := svc.List(ctx, decisions.Query{ItemID: &unknown})
	if err != nil || page.Decisions == nil || len(page.Decisions) != 0 || page.Next != nil {
		t.Fatalf("unknown %+v %v", page, err)
	}
}

func insertItemDecision(ctx context.Context, t *testing.T, db *sql.DB, n int, itemID, station, decision string, comment *string, by string, at time.Time) {
	t.Helper()
	var text any
	if comment != nil {
		text = *comment
	}
	id := fmt.Sprintf("d0000000-0000-4000-8000-%012x", n)
	if _, err := db.ExecContext(ctx, `INSERT INTO board_decisions
		(id, item_id, station_id, artifact_version, decision, comment, decided_by, created_at)
		VALUES (?, ?, ?, 2, ?, ?, ?, ?)`, id, itemID, station, decision, text, by, at); err != nil {
		t.Fatal(err)
	}
}
