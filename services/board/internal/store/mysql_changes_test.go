package store_test

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/Izmno/assemble/pkg/item"                          // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/artifacts" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/changes"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/claims"    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items"     // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/messages"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/review"    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/store"     // pragma: allowlist secret
)

func TestMigrateChanges(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := migrated(ctx, t)
	if version, dirty := migrationVersion(ctx, t, db); version != 27 || dirty {
		t.Fatalf("version %d dirty %v", version, dirty)
	}
	if tablesNamed(ctx, t, db, "board_changes", "board_change_log") != 2 || schemaCount(ctx, t, db, `SELECT COUNT(*) FROM information_schema.referential_constraints WHERE constraint_schema = DATABASE() AND table_name = 'board_changes'`) != 0 {
		t.Fatal("schema")
	}
	var wm int
	if err := db.QueryRowContext(ctx, `SELECT expired_seq FROM board_change_log WHERE id = 1`).Scan(&wm); err != nil || wm != 0 {
		t.Fatalf("watermark %d %v", wm, err)
	}
	if err := store.Steps(testDSN, -16); err != nil || tablesNamed(ctx, t, db, "board_changes", "board_change_log") != 0 {
		t.Fatal(err)
	}
	if err := store.Migrate(testDSN); err != nil || tablesNamed(ctx, t, db, "board_changes", "board_change_log") != 2 {
		t.Fatal(err)
	}
}

func TestMySQLChangeFeed(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	db := migrated(ctx, t)
	const ada = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	users := &directory{names: map[string]string{"user-ada": "Ada", "user-grace": "Grace", ada: "Ada"}}
	when := time.Now().UTC().Truncate(time.Microsecond)
	itemsSvc := items.New(store.NewMySQL(db), users)
	itemsSvc.SetClock(func() time.Time { return when })
	msgs := messages.New(store.NewMessages(db), users)
	msgs.SetClock(func() time.Time { return when })
	arts := artifacts.New(store.NewArtifacts(db), users)
	arts.SetDocs(&stubDocs{})
	arts.SetClock(func() time.Time { return when })
	feed := changes.New(store.NewChangeFeed(db))
	if _, err := itemsSvc.Create(ctx, "user-ada", item.Input{Title: " "}); err == nil || len(feedAll(ctx, t, feed)) != 0 {
		t.Fatal("blank title")
	}
	created, err := itemsSvc.Create(ctx, "user-ada", item.Input{Title: "Login"})
	if err != nil {
		t.Fatal(err)
	}
	if !one(feedAll(ctx, t, feed), 0, changes.KindItemChanged, created.ID, "", when) {
		t.Fatal("create")
	}
	missing := messages.Input{Kind: messages.KindComment, Role: messages.RoleHuman, CreatedBy: ada, Body: "no"}
	if _, err := msgs.Create(ctx, "99999999-9999-4999-8999-999999999999", missing); !errors.Is(err, messages.ErrNotFound) || len(feedAll(ctx, t, feed)) != 1 {
		t.Fatal(err)
	}
	inbox := missing
	inbox.Body = "inbox"
	if _, err := msgs.Create(ctx, created.ID, inbox); err != nil {
		t.Fatal(err)
	}
	if _, err := itemsSvc.List(ctx, items.Filter{}); err != nil {
		t.Fatal(err)
	}
	arts.SetStations(staticLine{})
	if _, err := arts.Create(ctx, created.ID, artifacts.Input{UserID: "user-ada", Content: "no"}); !errors.Is(err, artifacts.ErrNoStations) || len(feedAll(ctx, t, feed)) != 2 {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE board_items SET station_id = ?, status = 'in_progress' WHERE id = ?`, revA, created.ID); err != nil {
		t.Fatal(err)
	}
	atStation := inbox
	atStation.Role, atStation.Body = messages.RoleBuilder, "at station"
	if _, err := msgs.Create(ctx, created.ID, atStation); err != nil {
		t.Fatal(err)
	}
	if _, err := arts.Create(ctx, created.ID, artifacts.Input{UserID: "user-ada", Content: "v1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := arts.Inspect(ctx, created.ID, 1, artifacts.InspectionInput{UserID: "user-ada", Kind: artifacts.KindHuman, Verdict: artifacts.VerdictPass}); err != nil {
		t.Fatal(err)
	}
	got := feedAll(ctx, t, feed)
	if len(got) != 6 || !one(got, 1, changes.KindMessageCreated, created.ID, "", when) || !one(got, 2, changes.KindMessageCreated, created.ID, revA, when) || !one(got, 3, changes.KindItemChanged, created.ID, revA, when) || !one(got, 4, changes.KindItemChanged, created.ID, revA, when) || !one(got, 5, changes.KindMessageCreated, created.ID, revA, when) {
		t.Fatalf("writes %+v", got)
	}
	revs := newReview(db)
	revs.SetClock(func() time.Time { return when })
	comment, target := "fix it", revA
	for _, tc := range []struct {
		station, decision, itemSt, msgSt string
		target                           *string
		comment                          *string
	}{
		{revA, review.DecisionApprove, revB, revA, nil, nil},
		{revB, review.DecisionSendBack, revA, revA, &target, &comment},
		{revB, review.DecisionApprove, revB, revB, nil, nil},
	} {
		id := seedAwaiting(ctx, t, db, tc.station)
		n := len(feedAll(ctx, t, feed))
		if _, err := revs.Decide(ctx, id, review.Input{UserID: revAda, Decision: tc.decision, Comment: tc.comment, TargetStationID: tc.target}); err != nil {
			t.Fatal(tc.decision, err)
		}
		got = feedAll(ctx, t, feed)
		if len(got) != n+2 || !one(got, n, changes.KindItemChanged, id, tc.itemSt, when) || !one(got, n+1, changes.KindMessageCreated, id, tc.msgSt, when) {
			t.Fatalf("%s %+v", tc.decision, got[n:])
		}
	}
	jobs := claims.New(store.NewClaims(db), users, nil)
	jobs.SetClock(func() time.Time { return when })
	leased, err := itemsSvc.Create(ctx, "user-ada", item.Input{Title: "Lease"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE board_items SET station_id = ?, status = 'in_progress' WHERE id = ?`, revA, leased.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := jobs.Claim(ctx, leased.ID, "nope", "user-ada", nil); err == nil {
		t.Fatal("bad role")
	}
	n := len(feedAll(ctx, t, feed))
	if _, err := jobs.Claim(ctx, leased.ID, claims.RoleBuilder, "user-ada", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := jobs.Claim(ctx, leased.ID, claims.RoleBuilder, "user-ada", nil); err != nil {
		t.Fatal(err)
	}
	if err := jobs.Release(ctx, leased.ID, "user-ada"); err != nil {
		t.Fatal(err)
	}
	got = feedAll(ctx, t, feed)
	if len(got) != n+3 || !one(got, n, changes.KindItemChanged, leased.ID, revA, when) || !one(got, n+1, changes.KindItemChanged, leased.ID, revA, when) || !one(got, n+2, changes.KindItemChanged, leased.ID, revA, time.Time{}) || got[n+2].At.IsZero() {
		t.Fatalf("claim %+v", got[n:])
	}
	if err := jobs.Release(ctx, leased.ID, "user-ada"); err != nil || len(feedAll(ctx, t, feed)) != len(got) {
		t.Fatal("empty release")
	}
}

func TestMySQLChangeAtomicity(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := migrated(ctx, t)
	if _, err := db.ExecContext(ctx, `DELETE FROM board_change_log`); err != nil {
		t.Fatal(err)
	}
	users := &directory{names: map[string]string{"user-ada": "Ada"}}
	if _, err := items.New(store.NewMySQL(db), users).Create(ctx, "user-ada", item.Input{Title: "Lost"}); err == nil || schemaCount(ctx, t, db, `SELECT COUNT(*) FROM board_items`) != 0 || schemaCount(ctx, t, db, `SELECT COUNT(*) FROM board_changes`) != 0 {
		t.Fatal(err)
	}
}

func TestMySQLChangeRetention(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := migrated(ctx, t)
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	id := "11111111-1111-4111-8111-111111111111"
	for _, at := range []time.Time{now.Add(-24*time.Hour - time.Microsecond), now.Add(-24 * time.Hour), now.Add(-time.Hour)} {
		if _, err := db.ExecContext(ctx, `INSERT INTO board_changes (kind, item_id, created_at) VALUES ('item.changed', ?, ?)`, id, at); err != nil {
			t.Fatal(err)
		}
	}
	svc := changes.New(store.NewChangeFeed(db))
	svc.SetClock(func() time.Time { return now })
	if _, err := svc.List(ctx, strPtr("0"), nil); !errors.Is(err, changes.ErrCursorExpired) {
		t.Fatal(err)
	}
	page, err := svc.List(ctx, strPtr("1"), nil)
	if err != nil || len(page.Changes) != 2 || page.Changes[0].Seq != 2 || !page.Changes[0].At.Equal(now.Add(-24*time.Hour)) || page.Changes[1].Seq != 3 || page.Next != 3 || schemaCount(ctx, t, db, `SELECT COUNT(*) FROM board_changes WHERE seq = 1`) != 0 {
		t.Fatalf("%v %+v", err, page)
	}
}

func TestMySQLChangeLatest(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := migrated(ctx, t)
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	id := "11111111-1111-4111-8111-111111111111"
	svc := changes.New(store.NewChangeFeed(db))
	svc.SetClock(func() time.Time { return now })
	page, err := svc.List(ctx, strPtr("latest"), nil)
	if err != nil || page.Changes == nil || len(page.Changes) != 0 || page.Next != 0 {
		t.Fatalf("empty %v %+v", err, page)
	}
	for _, at := range []time.Time{now.Add(-time.Hour), now} {
		if _, err := db.ExecContext(ctx, `INSERT INTO board_changes (kind, item_id, created_at) VALUES ('item.changed', ?, ?)`, id, at); err != nil {
			t.Fatal(err)
		}
	}
	page, err = svc.List(ctx, strPtr("latest"), strPtr("1"))
	if err != nil || len(page.Changes) != 0 || page.Next != 2 {
		t.Fatalf("entries %v %+v", err, page)
	}
	svc.SetClock(func() time.Time { return now.Add(25 * time.Hour) })
	page, err = svc.List(ctx, strPtr("latest"), nil)
	if err != nil || len(page.Changes) != 0 || page.Next != 2 || schemaCount(ctx, t, db, `SELECT COUNT(*) FROM board_changes`) != 0 {
		t.Fatalf("expired %v %+v", err, page)
	}
	if _, err := svc.List(ctx, strPtr("1"), nil); !errors.Is(err, changes.ErrCursorExpired) {
		t.Fatal(err)
	}
	page, err = svc.List(ctx, strPtr("2"), nil)
	if err != nil || len(page.Changes) != 0 || page.Next != 2 {
		t.Fatalf("follow %v %+v", err, page)
	}
}

func TestMySQLChangeOrder(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := migrated(ctx, t)
	svc := items.New(store.NewMySQL(db), &directory{names: map[string]string{"user-ada": "Ada"}})
	const n = 8
	var wg sync.WaitGroup
	wg.Add(n)
	for i := 0; i < n; i++ {
		go func() {
			defer wg.Done()
			if _, err := svc.Create(ctx, "user-ada", item.Input{Title: "c"}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if t.Failed() {
		return
	}
	feed := changes.New(store.NewChangeFeed(db))
	after, seen := "0", 0
	var last int64
	for {
		page, err := feed.List(ctx, &after, strPtr("3"))
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range page.Changes {
			seen++
			if e.Seq != last+1 || e.Kind != changes.KindItemChanged {
				t.Fatalf("seq %d", e.Seq)
			}
			last = e.Seq
		}
		after = strconv.FormatInt(page.Next, 10)
		if len(page.Changes) == 0 {
			break
		}
	}
	if seen != n || last != int64(n) {
		t.Fatalf("seen %d last %d", seen, last)
	}
}

func migrated(ctx context.Context, t *testing.T) *sql.DB {
	t.Helper()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	return db
}

func tablesNamed(ctx context.Context, t *testing.T, db *sql.DB, names ...string) int {
	t.Helper()
	return schemaCount(ctx, t, db, `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = DATABASE() AND table_name IN ('`+names[0]+`', '`+names[1]+`')`)
}

func feedAll(ctx context.Context, t *testing.T, svc *changes.Service) []changes.Entry {
	t.Helper()
	page, err := svc.List(ctx, nil, strPtr("500"))
	if err != nil {
		t.Fatal(err)
	}
	return page.Changes
}

func one(got []changes.Entry, i int, kind, itemID, station string, at time.Time) bool {
	if i < 0 || i >= len(got) || got[i].Kind != kind || got[i].ItemID != itemID {
		return false
	}
	e := got[i]
	if (station == "" && e.StationID != nil) || (station != "" && (e.StationID == nil || *e.StationID != station)) {
		return false
	}
	return at.IsZero() || e.At.Equal(at)
}

func strPtr(s string) *string { return &s }
