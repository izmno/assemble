package store_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Izmno/assemble/pkg/item"                          // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/decisions" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items"     // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/review"    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/stations"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/store"     // pragma: allowlist secret
)

const (
	revAda = "user-ada"
	revA   = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	revB   = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	revC   = "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
	revD   = "dddddddd-dddd-4ddd-8ddd-dddddddddddd"
)

func TestMigrateDecisionsFromVersion6(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	if err := store.Steps(testDSN, -23); err != nil {
		t.Fatal(err)
	}
	if version, dirty := migrationVersion(ctx, t, db); version != 6 || dirty {
		t.Fatalf("version %d dirty %v", version, dirty)
	}
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	if version, dirty := migrationVersion(ctx, t, db); version != 29 || dirty {
		t.Fatalf("version %d dirty %v", version, dirty)
	}
	if schemaCount(ctx, t, db, `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = DATABASE() AND table_name = 'board_decisions'`) != 1 || schemaCount(ctx, t, db, `SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = 'board_decisions' AND column_name = 'deleted_at'`) != 0 {
		t.Fatal("schema")
	}
	if err := store.Steps(testDSN, -23); err != nil {
		t.Fatal(err)
	}
	if version, dirty := migrationVersion(ctx, t, db); version != 6 || dirty || schemaCount(ctx, t, db, `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = DATABASE() AND table_name = 'board_decisions'`) != 0 {
		t.Fatalf("down %d dirty %v", version, dirty)
	}
}

func TestMySQLReviewDecisions(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	id := seedAwaiting(ctx, t, db, revA)
	svc := newReview(db)
	when := time.Date(2026, 12, 12, 8, 0, 0, 123456789, time.UTC)
	svc.SetClock(func() time.Time { return when })
	if _, err := db.ExecContext(ctx, `
		INSERT INTO board_messages (id, item_id, station_id, kind, role, created_by, body, created_at)
		VALUES ('22222222-2222-4222-8222-222222222222', ?, ?, 'question', 'human', ?, 'Why?', '2026-12-12 08:00:00')`, id, revA, revAda); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Decide(ctx, id, review.Input{UserID: revAda, Decision: review.DecisionApprove}); !errors.Is(err, review.ErrOpenQuestions) || decisionCount(ctx, t, db) != 0 {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO board_messages (id, item_id, station_id, kind, role, created_by, body, reply_to, created_at)
		VALUES ('33333333-3333-4333-8333-333333333333', ?, ?, 'answer', 'human', ?, 'Because', '22222222-2222-4222-8222-222222222222', '2026-12-12 08:01:00')`, id, revA, revAda); err != nil {
		t.Fatal(err)
	}
	note := "  ship it  "
	got, err := svc.Decide(ctx, id, review.Input{UserID: revAda, Decision: review.DecisionApprove, Comment: &note})
	wantAt := when.UTC().Truncate(time.Microsecond)
	if err != nil || got.CreatedBy != "Grace" || got.Status != "in_progress" || got.StationID == nil || *got.StationID != revB || !got.StatusChangedAt.Equal(wantAt) {
		t.Fatalf("%v %+v", err, got)
	}
	var row, msg string
	var created time.Time
	if err := db.QueryRowContext(ctx, `SELECT CONCAT(decision,'|',IFNULL(comment,''),'|',artifact_version), created_at FROM board_decisions WHERE item_id = ?`, id).Scan(&row, &created); err != nil || row != "approved|ship it|1" || !created.Equal(wantAt) {
		t.Fatalf("%v %s", err, row)
	}
	if err := db.QueryRowContext(ctx, `SELECT CONCAT(station_id,'|',kind,'|',role,'|',body,'|',IFNULL(reply_to,'none')) FROM board_messages WHERE item_id = ? AND kind = 'comment'`, id).Scan(&msg); err != nil || msg != revA+"|comment|human|Approved v1.\n\nship it|none" {
		t.Fatalf("%v %s", err, msg)
	}
	raceReview(ctx, t, db, seedAwaiting(ctx, t, db, revA))
}

// A request for changes stores the 17-character word changes_requested.
func TestMySQLRequestChanges(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	id := seedAwaiting(ctx, t, db, revA)
	svc := newReview(db)
	note := "needs tests"
	got, err := svc.Decide(ctx, id, review.Input{UserID: revAda, Decision: review.DecisionRequestChanges, Comment: &note})
	if err != nil || got.Status != "changes_requested" || got.StationID == nil || *got.StationID != revA {
		t.Fatalf("%v %+v", err, got)
	}
	var row string
	if err := db.QueryRowContext(ctx, `SELECT CONCAT(decision,'|',IFNULL(comment,'')) FROM board_decisions WHERE item_id = ?`, id).Scan(&row); err != nil || row != "changes_requested|needs tests" {
		t.Fatalf("%v %s", err, row)
	}
	changes := decisions.DecisionRequestChanges
	listed := listDecisions(ctx, t, decisions.New(store.NewDecisions(db), &directory{names: map[string]string{revAda: "Ada"}}), decisions.Query{Decision: &changes})
	if len(listed) != 1 || listed[0].ItemID != id || listed[0].Decision != decisions.DecisionRequestChanges || listed[0].Comment == nil || *listed[0].Comment != note || listed[0].DecidedBy != "Ada" {
		t.Fatalf("listed %+v", listed)
	}
}

func raceReview(ctx context.Context, t *testing.T, db *sql.DB, id string) {
	t.Helper()
	svc := newReview(db)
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
			_, err := svc.Decide(ctx, id, review.Input{UserID: revAda, Decision: review.DecisionApprove})
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				okN++
			case errors.Is(err, review.ErrNotReviewable):
				deny++
			case other == nil:
				other = err
			}
		}()
	}
	close(start)
	wg.Wait()
	if okN != 1 || deny != 7 || other != nil || decisionCount(ctx, t, db) != 2 {
		t.Fatalf("ok %d deny %d err %v rows %d", okN, deny, other, decisionCount(ctx, t, db))
	}
}

func newReview(db *sql.DB) *review.Service {
	users := &directory{names: map[string]string{revAda: "Ada", "user-grace": "Grace"}}
	return review.New(store.NewReviews(db), users, staticLine{ids: []string{revA, revB}})
}

func seedAwaiting(ctx context.Context, t *testing.T, db *sql.DB, station string) string {
	t.Helper()
	created, err := items.New(store.NewMySQL(db), &directory{names: map[string]string{"user-grace": "Grace"}}).Create(ctx, "user-grace", item.Input{Title: "Dark mode"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE board_items SET station_id = ?, status = 'awaiting_review' WHERE id = ?`, station, created.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO board_artifacts (id, item_id, station_id, version, status, created_by, created_at, artifact_id, artifact_version)
		VALUES (?, ?, ?, 1, 'current', ?, '2026-12-12 08:00:00', '99999999-9999-4999-8999-999999999999', 1)`, created.ID, created.ID, station, revAda); err != nil {
		t.Fatal(err)
	}
	return created.ID
}

type staticLine struct {
	ids     []string
	rule    string
	insp    stations.Inspector
	inspErr error
}

func (s staticLine) Line(context.Context) ([]string, error) { return s.ids, nil }

func (s staticLine) Stations(context.Context) ([]stations.Station, error) {
	out := make([]stations.Station, len(s.ids))
	for i, id := range s.ids {
		out[i] = stations.Station{ID: id, Position: i + 1}
	}
	return out, nil
}

func (s staticLine) Inspector(context.Context, string) (stations.Inspector, error) {
	return s.insp, s.inspErr
}

func (s staticLine) Agents(context.Context) ([]stations.Agent, error) { return nil, nil }

func (s staticLine) SendBack(context.Context, string) (string, error) {
	if s.rule == "" {
		return "any_earlier", nil
	}
	return s.rule, nil
}

func decisionCount(ctx context.Context, t *testing.T, db *sql.DB) int {
	t.Helper()
	return schemaCount(ctx, t, db, `SELECT COUNT(*) FROM board_decisions`)
}

func TestMySQLSendBack(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	id := seedAwaiting(ctx, t, db, revC)
	other := seedAwaiting(ctx, t, db, revB)
	if _, err := db.ExecContext(ctx, `UPDATE board_artifacts SET status = 'superseded' WHERE item_id = ? AND station_id = ?`, id, revC); err != nil {
		t.Fatal(err)
	}
	rows := []struct {
		id, item, station, status string
		version                   int
	}{
		{"a1111111-1111-4111-8111-111111111111", id, revA, "current", 1},
		{"b1111111-1111-4111-8111-111111111111", id, revB, "superseded", 1},
		{"b2222222-2222-4222-8222-222222222222", id, revB, "current", 2},
		{"c2222222-2222-4222-8222-222222222222", id, revC, "current", 2},
		{"d1111111-1111-4111-8111-111111111111", id, revD, "current", 1},
		{"e1111111-1111-4111-8111-111111111111", other, revC, "current", 1},
	}
	for _, row := range rows {
		if _, err := db.ExecContext(ctx, `
			INSERT INTO board_artifacts (id, item_id, station_id, version, status, created_by, created_at)
			VALUES (?, ?, ?, ?, ?, ?, '2026-12-12 08:00:00')`, row.id, row.item, row.station, row.version, row.status, revAda); err != nil {
			t.Fatal(err)
		}
	}
	when := time.Date(2026, 12, 12, 9, 0, 0, 123456789, time.UTC)
	svc := review.New(store.NewReviews(db), &directory{names: map[string]string{revAda: "Ada", "user-grace": "Grace"}}, staticLine{ids: []string{revA, revB, revC, revD}, rule: "any_earlier"})
	svc.SetClock(func() time.Time { return when })
	note := "  fix it  "
	targetStation := revA
	got, err := svc.Decide(ctx, id, review.Input{UserID: revAda, Decision: review.DecisionSendBack, Comment: &note, TargetStationID: &targetStation})
	wantAt := when.UTC().Truncate(time.Microsecond)
	if err != nil || got.Status != "changes_requested" || got.StationID == nil || *got.StationID != revA || !got.StatusChangedAt.Equal(wantAt) {
		t.Fatalf("%v %+v", err, got)
	}
	if got := artifactDump(ctx, t, db, id); got != revA+"|1|current,"+revB+"|1|superseded,"+revB+"|2|outdated,"+revC+"|1|superseded,"+revC+"|2|outdated,"+revD+"|1|outdated" {
		t.Fatalf("artifacts %s", got)
	}
	if got := artifactDump(ctx, t, db, other); got != revB+"|1|current,"+revC+"|1|current" {
		t.Fatalf("other %s", got)
	}
	var station, body, author, role string
	if err := db.QueryRowContext(ctx, `SELECT station_id, body, created_by, role FROM board_messages WHERE item_id = ? AND kind = 'comment'`, id).Scan(&station, &body, &author, &role); err != nil {
		t.Fatal(err)
	}
	var comments int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM board_messages WHERE item_id = ? AND kind = 'comment'`, id).Scan(&comments); err != nil {
		t.Fatal(err)
	}
	if station != revA || author != revAda || role != "human" || comments != 1 || body != "Sent back from station "+revC+" after v2.\n\nfix it" {
		t.Fatalf("%s %s %s %d %s", station, author, role, comments, body)
	}
	var decision, target, decidedAt string
	var version int
	if err := db.QueryRowContext(ctx, `SELECT station_id, decision, target_station_id, artifact_version, comment FROM board_decisions WHERE item_id = ?`, id).Scan(&station, &decision, &target, &version, &decidedAt); err != nil {
		t.Fatal(err)
	}
	if station != revC || decision != "sent_back" || target != revA || version != 2 || decidedAt != "fix it" {
		t.Fatalf("%s %s %s %d %s", station, decision, target, version, decidedAt)
	}
	before := decisionCount(ctx, t, db)
	raceSendBack(ctx, t, db, seedAwaiting(ctx, t, db, revC))
	if decisionCount(ctx, t, db) != before+1 {
		t.Fatalf("rows %d", decisionCount(ctx, t, db))
	}
}

func raceSendBack(ctx context.Context, t *testing.T, db *sql.DB, id string) {
	t.Helper()
	svc := review.New(store.NewReviews(db), &directory{names: map[string]string{revAda: "Ada", "user-grace": "Grace"}}, staticLine{ids: []string{revA, revB, revC, revD}})
	note := "again"
	targetStation := revA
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
			_, err := svc.Decide(ctx, id, review.Input{UserID: revAda, Decision: review.DecisionSendBack, Comment: &note, TargetStationID: &targetStation})
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				okN++
			case errors.Is(err, review.ErrNotReviewable):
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
}

func artifactDump(ctx context.Context, t *testing.T, db *sql.DB, id string) string {
	t.Helper()
	rows, err := db.QueryContext(ctx, `SELECT station_id, version, status FROM board_artifacts WHERE item_id = ? ORDER BY station_id, version`, id)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var parts []string
	for rows.Next() {
		var station, status string
		var version int
		if err := rows.Scan(&station, &version, &status); err != nil {
			t.Fatal(err)
		}
		parts = append(parts, fmt.Sprintf("%s|%d|%s", station, version, status))
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return strings.Join(parts, ",")
}

func TestMigrateDecisionTarget(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	if version, dirty := migrationVersion(ctx, t, db); version != 29 || dirty || targetColumn(ctx, t, db) != 1 {
		t.Fatalf("version %d dirty %v", version, dirty)
	}
	if err := store.Steps(testDSN, -22); err != nil {
		t.Fatal(err)
	}
	if version, dirty := migrationVersion(ctx, t, db); version != 7 || dirty || targetColumn(ctx, t, db) != 0 {
		t.Fatalf("down %d dirty %v", version, dirty)
	}
	const itemID = "11111111-1111-4111-8111-111111111111"
	const decID = "44444444-4444-4444-8444-444444444444"
	if _, err := db.ExecContext(ctx, `
		INSERT INTO board_items (id, title, created_by, created_at, status, status_changed_at)
		VALUES (?, 'Kept', 'user-ada', '2026-12-12 08:00:00', 'awaiting_review', '2026-12-12 08:00:00')`, itemID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO board_decisions (id, item_id, station_id, artifact_version, decision, decided_by, created_at)
		VALUES (?, ?, ?, 1, 'approved', 'user-ada', '2026-12-12 08:00:00')`, decID, itemID, revA); err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	var target sql.NullString
	if version, dirty := migrationVersion(ctx, t, db); version != 29 || dirty || targetColumn(ctx, t, db) != 1 {
		t.Fatalf("up %d dirty %v", version, dirty)
	}
	if err := db.QueryRowContext(ctx, `SELECT target_station_id FROM board_decisions WHERE id = ?`, decID).Scan(&target); err != nil || target.Valid {
		t.Fatalf("%v valid %v", err, target.Valid)
	}
	if err := store.Steps(testDSN, -22); err != nil {
		t.Fatal(err)
	}
	if version, dirty := migrationVersion(ctx, t, db); version != 7 || dirty || targetColumn(ctx, t, db) != 0 || decisionCount(ctx, t, db) != 1 {
		t.Fatalf("down %d dirty %v rows %d", version, dirty, decisionCount(ctx, t, db))
	}
}

func targetColumn(ctx context.Context, t *testing.T, db *sql.DB) int {
	t.Helper()
	return schemaCount(ctx, t, db, `SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = 'board_decisions' AND column_name = 'target_station_id'`)
}
