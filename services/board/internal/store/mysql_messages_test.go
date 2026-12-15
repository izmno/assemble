package store_test

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/pkg/item"                         // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items"    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/messages" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/store"    // pragma: allowlist secret
)

func TestMigrateMessagesFromVersion4(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	if err := store.Steps(testDSN, -13); err != nil {
		t.Fatal(err)
	}
	if version, dirty := migrationVersion(ctx, t, db); version != 4 || dirty {
		t.Fatalf("version %d dirty %v", version, dirty)
	}
	const id = "11111111-1111-4111-8111-111111111111"
	if _, err := db.ExecContext(ctx, `
		INSERT INTO board_items (id, title, created_by, created_at, status, status_changed_at)
		VALUES (?, 'Kept', 'user-ada', '2026-12-11 12:00:00.123456', 'in_progress', '2026-12-11 12:00:00.123456')`, id); err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	if version, dirty := migrationVersion(ctx, t, db); version != 17 || dirty {
		t.Fatalf("version %d dirty %v", version, dirty)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO board_messages (id, item_id, station_id, kind, role, created_by, body, reply_to, created_at)
		VALUES ('22222222-2222-4222-8222-222222222222', ?, NULL, 'comment', 'human', 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa', 'Hi', NULL, '2026-12-11 12:00:00.123456')`, id); err != nil {
		t.Fatal(err)
	}
	if got := messageIndexes(ctx, t, db); got != 3 {
		t.Fatalf("indexes %d", got)
	}
	if got := messageForeignKeys(ctx, t, db); got != 2 {
		t.Fatalf("foreign keys %d", got)
	}
	if err := store.Steps(testDSN, -13); err != nil {
		t.Fatal(err)
	}
	if version, dirty := migrationVersion(ctx, t, db); version != 4 || dirty {
		t.Fatalf("down %d dirty %v", version, dirty)
	}
	if got := messageTable(ctx, t, db); got != 0 {
		t.Fatalf("table %d", got)
	}
	var title string
	if err := db.QueryRowContext(ctx, `SELECT title FROM board_items WHERE id = ?`, id).Scan(&title); err != nil {
		t.Fatal(err)
	}
	if title != "Kept" {
		t.Fatalf("title %s", title)
	}
}

func TestMySQLConversation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	const (
		ada     = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
		bob     = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
		station = "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
	)
	users := &directory{names: map[string]string{ada: "Ada", bob: "Grace"}}
	created, err := items.New(store.NewMySQL(db), users).Create(ctx, ada, item.Input{Title: "Dark mode"})
	if err != nil {
		t.Fatal(err)
	}
	svc := messages.New(store.NewMessages(db), users)
	start := time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC)
	var n int
	svc.SetClock(func() time.Time {
		n++
		return start.Add(time.Duration(n) * time.Millisecond)
	})
	inbox := "inbox"
	empty, err := svc.List(ctx, created.ID, &inbox)
	if err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("%v %#v", err, empty)
	}
	if _, err := svc.Create(ctx, "dddddddd-dddd-4ddd-8ddd-dddddddddddd", messages.Input{Kind: messages.KindComment, Role: messages.RoleHuman, CreatedBy: ada, Body: "Hi"}); !errors.Is(err, messages.ErrNotFound) {
		t.Fatal(err)
	}
	q, err := svc.Create(ctx, created.ID, messages.Input{Kind: messages.KindQuestion, Role: messages.RoleHuman, CreatedBy: ada, Body: "  Ship it?  "})
	if err != nil || q.StationID != nil || q.Body != "Ship it?" || q.Author != "Ada" {
		t.Fatalf("%v %+v", err, q)
	}
	first, err := svc.Create(ctx, created.ID, messages.Input{Kind: messages.KindAnswer, Role: messages.RoleBuilder, CreatedBy: bob, Body: "Yes", ReplyTo: &q.ID})
	if err != nil || first.StationID != nil || first.ReplyTo == nil || *first.ReplyTo != q.ID {
		t.Fatalf("%v %+v", err, first)
	}
	if _, err := db.ExecContext(ctx, `UPDATE board_items SET station_id = ? WHERE id = ?`, station, created.ID); err != nil {
		t.Fatal(err)
	}
	second, err := svc.Create(ctx, created.ID, messages.Input{Kind: messages.KindAnswer, Role: messages.RoleInspector, CreatedBy: ada, Body: "Agreed", ReplyTo: &q.ID})
	if err != nil || second.StationID != nil {
		t.Fatalf("%v %+v", err, second)
	}
	comment, err := svc.Create(ctx, created.ID, messages.Input{Kind: messages.KindComment, Role: messages.RoleHuman, CreatedBy: ada, Body: "Moved"})
	if err != nil || comment.StationID == nil || *comment.StationID != station {
		t.Fatalf("%v %+v", err, comment)
	}
	listed, err := svc.List(ctx, created.ID, &inbox)
	if err != nil || len(listed) != 3 || listed[0].ID != q.ID || !listed[0].Resolved || listed[1].ID != first.ID || listed[2].ID != second.ID || listed[1].Resolved || listed[2].Resolved {
		t.Fatalf("%v %+v", err, listed)
	}
	upper := strings.ToUpper(station)
	listed, err = svc.List(ctx, created.ID, &upper)
	if err != nil || len(listed) != 1 || listed[0].ID != comment.ID {
		t.Fatalf("station %v %+v", err, listed)
	}
	fixed := time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)
	svc.SetClock(func() time.Time { return fixed })
	tieA, err := svc.Create(ctx, created.ID, messages.Input{Kind: messages.KindComment, Role: messages.RoleHuman, CreatedBy: ada, Body: "same-first"})
	if err != nil {
		t.Fatal(err)
	}
	tieB, err := svc.Create(ctx, created.ID, messages.Input{Kind: messages.KindComment, Role: messages.RoleBuilder, CreatedBy: bob, Body: "same-second"})
	if err != nil {
		t.Fatal(err)
	}
	listed, err = svc.List(ctx, created.ID, nil)
	if err != nil || len(listed) < 2 || listed[len(listed)-2].ID != tieA.ID || listed[len(listed)-1].ID != tieB.ID {
		t.Fatalf("tie %v %+v", err, listed)
	}
	if !listed[len(listed)-1].CreatedAt.Equal(listed[len(listed)-2].CreatedAt) {
		t.Fatalf("times %s %s", listed[len(listed)-2].CreatedAt, listed[len(listed)-1].CreatedAt)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = store.Open(testDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	users.rename(ada, "Ada King")
	svc = messages.New(store.NewMessages(db), users)
	listed, err = svc.List(ctx, created.ID, &inbox)
	if err != nil || listed[0].Author != "Ada King" || listed[0].Body != "Ship it?" || listed[1].Author != "Grace" {
		t.Fatalf("reopen %v %+v", err, listed)
	}
}

func messageTable(ctx context.Context, t *testing.T, db *sql.DB) int {
	t.Helper()
	var n int
	err := db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM information_schema.tables
		WHERE table_schema = DATABASE() AND table_name = 'board_messages'`).Scan(&n)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func messageIndexes(ctx context.Context, t *testing.T, db *sql.DB) int {
	t.Helper()
	var n int
	err := db.QueryRowContext(ctx, `
		SELECT COUNT(DISTINCT index_name) FROM information_schema.statistics
		WHERE table_schema = DATABASE() AND table_name = 'board_messages'
			AND index_name IN ('board_messages_seq', 'board_messages_conversation', 'board_messages_reply_to')`).Scan(&n)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func messageForeignKeys(ctx context.Context, t *testing.T, db *sql.DB) int {
	t.Helper()
	var n int
	err := db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM information_schema.referential_constraints
		WHERE constraint_schema = DATABASE() AND table_name = 'board_messages'
			AND constraint_name IN ('board_messages_item_fk', 'board_messages_reply_fk')`).Scan(&n)
	if err != nil {
		t.Fatal(err)
	}
	return n
}
