package store_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/Izmno/assemble/pkg/item"                         // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items"    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/messages" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/store"    // pragma: allowlist secret
)

const rejectStation = "11111111-1111-4111-8111-111111111111"

func TestMigrateRejection(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	if version, dirty := migrationVersion(ctx, t, db); version != 14 || dirty || rejectionColumns(ctx, t, db) != 2 {
		t.Fatalf("version %d dirty %v columns %d", version, dirty, rejectionColumns(ctx, t, db))
	}
	if err := store.Steps(testDSN, -1); err != nil {
		t.Fatal(err)
	}
	if version, dirty := migrationVersion(ctx, t, db); version != 13 || dirty || rejectionColumns(ctx, t, db) != 0 {
		t.Fatalf("down %d dirty %v columns %d", version, dirty, rejectionColumns(ctx, t, db))
	}
	if err := store.Migrate(testDSN); err != nil || rejectionColumns(ctx, t, db) != 2 {
		t.Fatal(err)
	}
}

func TestMySQLRejectReopen(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := migrated(ctx, t)
	users := &directory{names: map[string]string{"user-ada": "Ada Lovelace", "user-grace": "Grace Hopper"}}
	when := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	svc := items.New(store.NewMySQL(db), users)
	svc.SetClock(func() time.Time { return when })
	created, err := svc.Create(ctx, "user-ada", item.Input{Title: "Dark mode"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE board_items SET station_id = ?, status = 'awaiting_review' WHERE id = ?`, rejectStation, created.ID); err != nil {
		t.Fatal(err)
	}
	putClaim(ctx, t, db, created.ID, rejectStation, "user-grace", when.Add(time.Hour))
	before := changeCount(ctx, t, db, created.ID, "item.changed")
	got, err := svc.Reject(ctx, created.ID, "user-ada", "Out of scope")
	if err != nil || got.Status != items.StatusRejected || got.StationID == nil || *got.StationID != rejectStation || got.RejectedAt == nil || !got.RejectedAt.Equal(when) {
		t.Fatalf("%v %+v", err, got)
	}
	if rows(ctx, t, db, `SELECT COUNT(*) FROM board_claims WHERE item_id = ?`, created.ID) != 0 {
		t.Fatal("claim")
	}
	if changeCount(ctx, t, db, created.ID, "item.changed") != before+1 {
		t.Fatal("feed")
	}
	list, err := messages.New(store.NewMessages(db), users).List(ctx, created.ID, nil)
	if err != nil || len(list) != 1 || list[0].Kind != messages.KindComment || list[0].Role != messages.RoleHuman || list[0].CreatedBy != "user-ada" || list[0].Body != "Rejected: Out of scope" || list[0].StationID == nil || *list[0].StationID != rejectStation {
		t.Fatalf("%v %+v", err, list)
	}
	if _, err := svc.Reject(ctx, created.ID, "user-ada", "Again"); !errors.Is(err, items.ErrAlreadyRejected) || changeCount(ctx, t, db, created.ID, "item.changed") != before+1 {
		t.Fatal(err)
	}
	opened, err := svc.Reopen(ctx, created.ID, "user-ada")
	if err != nil || opened.Status != "awaiting_review" || opened.StationID == nil || *opened.StationID != rejectStation || opened.RejectedAt != nil || changeCount(ctx, t, db, created.ID, "item.changed") != before+2 {
		t.Fatalf("%v %+v", err, opened)
	}
}

func TestMySQLDeleteWithoutHistory(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := migrated(ctx, t)
	users := &directory{names: map[string]string{"user-ada": "Ada"}}
	svc := items.New(store.NewMySQL(db), users)
	created, err := svc.Create(ctx, "user-ada", item.Input{Title: "Note"})
	if err != nil {
		t.Fatal(err)
	}
	id := created.ID
	if _, err := db.ExecContext(ctx, `
		INSERT INTO board_messages (id, item_id, station_id, kind, role, created_by, body, created_at)
		VALUES ('22222222-2222-4222-8222-222222222222', ?, NULL, 'question', 'human', 'user-ada', 'why', '2026-12-15 09:00:00.000000')`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO board_messages (id, item_id, station_id, kind, role, created_by, body, reply_to, created_at)
		VALUES ('33333333-3333-4333-8333-333333333333', ?, NULL, 'answer', 'human', 'user-ada', 'because', '22222222-2222-4222-8222-222222222222', '2026-12-15 09:01:00.000000')`, id); err != nil {
		t.Fatal(err)
	}
	putClaim(ctx, t, db, id, rejectStation, "user-ada", time.Now().Add(time.Hour))
	if _, err := db.ExecContext(ctx, `
		INSERT INTO board_item_revisions (item_id, revision, title, edited_by, edited_at)
		VALUES (?, 1, 'Note', 'user-ada', '2026-12-15 09:00:00.000000')`, id); err != nil {
		t.Fatal(err)
	}
	before := changeCount(ctx, t, db, id, "item.changed")
	if err := svc.Delete(ctx, id, "user-ada"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Get(ctx, id); !errors.Is(err, items.ErrItemNotFound) {
		t.Fatal(err)
	}
	if rows(ctx, t, db, `SELECT COUNT(*) FROM board_messages WHERE item_id = ?`, id) != 0 || rows(ctx, t, db, `SELECT COUNT(*) FROM board_claims WHERE item_id = ?`, id) != 0 || rows(ctx, t, db, `SELECT COUNT(*) FROM board_item_revisions WHERE item_id = ?`, id) != 0 {
		t.Fatal("children")
	}
	if changeCount(ctx, t, db, id, "item.changed") != before+1 {
		t.Fatal("feed")
	}
}

func TestMySQLDeleteWithHistory(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := migrated(ctx, t)
	users := &directory{names: map[string]string{"user-ada": "Ada"}}
	svc := items.New(store.NewMySQL(db), users)
	for _, tc := range []struct {
		name string
		seed func(id string)
	}{
		{name: "artifact", seed: func(id string) {
			if _, err := db.ExecContext(ctx, `
				INSERT INTO board_artifacts (id, item_id, station_id, version, type, status, content, created_by, created_at)
				VALUES ('44444444-4444-4444-8444-444444444444', ?, ?, 1, 'text', 'current', 'v1', 'user-ada', '2026-12-15 09:00:00.000000')`, id, rejectStation); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "decision", seed: func(id string) {
			if _, err := db.ExecContext(ctx, `
				INSERT INTO board_decisions (id, item_id, station_id, artifact_version, decision, decided_by, created_at)
				VALUES ('55555555-5555-4555-8555-555555555555', ?, ?, 1, 'approved', 'user-ada', '2026-12-15 09:00:00.000000')`, id, rejectStation); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "inspection", seed: func(id string) {
			if _, err := db.ExecContext(ctx, `
				INSERT INTO board_artifacts (id, item_id, station_id, version, type, status, content, created_by, created_at)
				VALUES ('66666666-6666-4666-8666-666666666666', ?, ?, 1, 'text', 'current', 'v1', 'user-ada', '2026-12-15 09:00:00.000000')`, id, rejectStation); err != nil {
				t.Fatal(err)
			}
			if _, err := db.ExecContext(ctx, `
				INSERT INTO board_inspections (id, item_id, station_id, artifact_version, created_by, kind, verdict, findings, major_findings, created_at)
				VALUES ('77777777-7777-4777-8777-777777777777', ?, ?, 1, 'user-ada', 'human', 'pass', '[]', 0, '2026-12-15 09:00:00.000000')`, id, rejectStation); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			created, err := svc.Create(ctx, "user-ada", item.Input{Title: tc.name})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := db.ExecContext(ctx, `UPDATE board_items SET station_id = ? WHERE id = ?`, rejectStation, created.ID); err != nil {
				t.Fatal(err)
			}
			tc.seed(created.ID)
			if _, err := db.ExecContext(ctx, `
				INSERT INTO board_messages (id, item_id, kind, role, created_by, body, created_at)
				VALUES (?, ?, 'comment', 'human', 'user-ada', 'kept', '2026-12-15 09:00:00.000000')`, created.ID, created.ID); err != nil {
				t.Fatal(err)
			}
			before := changeCount(ctx, t, db, created.ID, "item.changed")
			if err := svc.Delete(ctx, created.ID, "user-ada"); !errors.Is(err, items.ErrHasHistory) {
				t.Fatal(err)
			}
			got, err := svc.Get(ctx, created.ID)
			if err != nil || got.ID != created.ID || rows(ctx, t, db, `SELECT COUNT(*) FROM board_messages WHERE item_id = ?`, created.ID) != 1 || changeCount(ctx, t, db, created.ID, "item.changed") != before {
				t.Fatalf("%v %+v", err, got)
			}
		})
	}
}

func TestRejectedItemLeavesTheWorkList(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := migrated(ctx, t)
	users := &directory{names: map[string]string{"user-ada": "Ada"}}
	svc := items.New(store.NewMySQL(db), users)
	open, err := svc.Create(ctx, "user-ada", item.Input{Title: "Open"})
	if err != nil {
		t.Fatal(err)
	}
	rejected, err := svc.Create(ctx, "user-ada", item.Input{Title: "Abandoned"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE board_items SET station_id = ?, status = 'in_progress' WHERE id = ?`, rejectStation, open.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE board_items SET station_id = ?, status = 'rejected', rejected_at = '2026-12-15 09:00:00.000000', status_before_reject = 'in_progress' WHERE id = ?`, rejectStation, rejected.ID); err != nil {
		t.Fatal(err)
	}
	inbox, err := svc.Create(ctx, "user-ada", item.Input{Title: "Inbox abandoned"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE board_items SET status = 'rejected', rejected_at = '2026-12-15 09:00:00.000000', status_before_reject = 'in_progress' WHERE id = ?`, inbox.ID); err != nil {
		t.Fatal(err)
	}
	work := store.NewWork(db)
	builders, err := work.ListBuilder(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range builders {
		if row.ID == rejected.ID {
			t.Fatal("builder list")
		}
	}
	var sawOpen bool
	for _, row := range builders {
		if row.ID == open.ID {
			sawOpen = true
		}
	}
	if !sawOpen {
		t.Fatal("missing open item")
	}
	inboxRows, err := work.ListInbox(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range inboxRows {
		if row.ID == inbox.ID {
			t.Fatal("inbox list")
		}
	}
}

func rejectionColumns(ctx context.Context, t *testing.T, db *sql.DB) int {
	t.Helper()
	return schemaCount(ctx, t, db, `
		SELECT COUNT(*) FROM information_schema.columns
		WHERE table_schema = DATABASE() AND table_name = 'board_items'
			AND column_name IN ('status_before_reject', 'rejected_at')`)
}
