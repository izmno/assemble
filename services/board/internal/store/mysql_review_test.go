package store_test

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/Izmno/assemble/pkg/item"                       // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/review" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/store"  // pragma: allowlist secret
)

const (
	revAda = "user-ada"
	revA   = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	revB   = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
)

func TestMigrateDecisionsFromVersion6(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	if err := store.Steps(testDSN, -1); err != nil {
		t.Fatal(err)
	}
	if version, dirty := migrationVersion(ctx, t, db); version != 6 || dirty {
		t.Fatalf("version %d dirty %v", version, dirty)
	}
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	if version, dirty := migrationVersion(ctx, t, db); version != 7 || dirty {
		t.Fatalf("version %d dirty %v", version, dirty)
	}
	if schemaCount(ctx, t, db, `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = DATABASE() AND table_name = 'board_decisions'`) != 1 || schemaCount(ctx, t, db, `SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = 'board_decisions' AND column_name = 'deleted_at'`) != 0 {
		t.Fatal("schema")
	}
	if err := store.Steps(testDSN, -1); err != nil {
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
	id := seedAwaiting(ctx, t, db)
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
	raceReview(ctx, t, db, seedAwaiting(ctx, t, db))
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

func seedAwaiting(ctx context.Context, t *testing.T, db *sql.DB) string {
	t.Helper()
	created, err := items.New(store.NewMySQL(db), &directory{names: map[string]string{"user-grace": "Grace"}}).Create(ctx, "user-grace", item.Input{Title: "Dark mode"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE board_items SET station_id = ?, status = 'awaiting_review' WHERE id = ?`, revA, created.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO board_artifacts (id, item_id, station_id, version, status, content, created_by, created_at)
		VALUES (?, ?, ?, 1, 'current', 'v1', ?, '2026-12-12 08:00:00')`, created.ID, created.ID, revA, revAda); err != nil {
		t.Fatal(err)
	}
	return created.ID
}

type staticLine struct{ ids []string }

func (s staticLine) Line(context.Context) ([]string, error) { return s.ids, nil }

func decisionCount(ctx context.Context, t *testing.T, db *sql.DB) int {
	t.Helper()
	return schemaCount(ctx, t, db, `SELECT COUNT(*) FROM board_decisions`)
}
