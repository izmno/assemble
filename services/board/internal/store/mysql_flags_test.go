package store_test

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/board/internal/artifacts" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/flags"     // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items"     // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/links"     // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/review"    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/store"     // pragma: allowlist secret
)

func TestMigrateFlags(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	flagTable := func() int {
		return schemaCount(ctx, t, db, `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = DATABASE() AND table_name = 'board_item_flags'`)
	}
	unique := schemaCount(ctx, t, db, `SELECT COUNT(DISTINCT index_name) FROM information_schema.statistics WHERE table_schema = DATABASE() AND table_name = 'board_item_flags' AND index_name = 'board_item_flags_source' AND non_unique = 0`)
	if version, dirty := migrationVersion(ctx, t, db); version != 27 || dirty || flagTable() != 1 || unique != 1 {
		t.Fatalf("version %d dirty %v table %d unique %d", version, dirty, flagTable(), unique)
	}
	if err := store.Steps(testDSN, -11); err != nil {
		t.Fatal(err)
	}
	if version, dirty := migrationVersion(ctx, t, db); version != 16 || dirty || flagTable() != 0 || linkTable(ctx, t, db) != 1 {
		t.Fatalf("down %d dirty %v table %d", version, dirty, flagTable())
	}
	if err := store.Migrate(testDSN); err != nil || flagTable() != 1 {
		t.Fatal(err)
	}
}

func TestMySQLFlagsOnNewVersion(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := migrated(ctx, t)
	users := &directory{names: map[string]string{"user-ada": "Ada", "user-grace": "Grace"}}
	itemSvc := items.New(store.NewMySQL(db), users)
	linkSvc := links.New(store.NewMySQL(db), users)
	flagSvc := flags.New(store.NewFlags(db), users)
	arts := artifacts.New(store.NewArtifacts(db), users)
	arts.SetDocs(&stubDocs{})
	when := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	arts.SetClock(func() time.Time { return when })

	a, b, c := makeItem(ctx, t, itemSvc, "Proposal"), makeItem(ctx, t, itemSvc, "Spec"), makeItem(ctx, t, itemSvc, "Plan")
	d, both, derived := makeItem(ctx, t, itemSvc, "Build"), makeItem(ctx, t, itemSvc, "Both"), makeItem(ctx, t, itemSvc, "Copy")
	link := func(from, typ, to string) {
		t.Helper()
		if _, err := linkSvc.Add(ctx, from, links.Input{UserID: "user-ada", Type: typ, TargetID: to}); err != nil {
			t.Fatal(err)
		}
	}
	link(b.ID, links.TypeDependsOn, a.ID)
	link(c.ID, links.TypeDependsOn, b.ID)
	link(d.ID, links.TypeDependsOn, c.ID)
	link(both.ID, links.TypeDependsOn, a.ID)
	link(both.ID, links.TypeDependsOn, b.ID)
	link(derived.ID, links.TypeDerivedFrom, a.ID)
	all := []string{a.ID, b.ID, c.ID, d.ID, both.ID, derived.ID}
	read := func() map[string][]flags.Flag {
		t.Helper()
		got, err := flagSvc.ForItems(ctx, all)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	place := func(station, status string) {
		t.Helper()
		if _, err := db.ExecContext(ctx, `UPDATE board_items SET station_id = ?, status = ? WHERE id = ?`, station, status, a.ID); err != nil {
			t.Fatal(err)
		}
	}
	submit := func() (artifacts.Artifact, error) {
		return arts.Create(ctx, a.ID, artifacts.Input{UserID: "user-ada", Content: "text"})
	}

	place(revA, "in_progress")
	if art, err := submit(); err != nil || art.Version != 1 {
		t.Fatalf("first %v %+v", err, art)
	}
	for id, list := range read() {
		if len(list) != 0 {
			t.Fatalf("first version flagged %s %+v", id, list)
		}
	}

	beforeB, beforeBoth := changeCount(ctx, t, db, b.ID, "item.changed"), changeCount(ctx, t, db, both.ID, "item.changed")
	place(revA, "changes_requested")
	if art, err := submit(); err != nil || art.Version != 2 {
		t.Fatalf("second %v %+v", err, art)
	}
	got := read()
	for _, id := range []string{b.ID, c.ID, d.ID, both.ID} {
		list := got[id]
		if len(list) != 1 || list[0].Kind != flags.KindUpstreamChanged || list[0].Reason != flags.ReasonNewVersion ||
			list[0].SourceItemID != a.ID || list[0].Message != `"Proposal" has a new version (v2)` || !list[0].At.Equal(when) {
			t.Fatalf("dependent %s %+v", id, list)
		}
	}
	for _, id := range []string{a.ID, derived.ID} {
		if len(got[id]) != 0 {
			t.Fatalf("not a dependent %s %+v", id, got[id])
		}
	}
	if changeCount(ctx, t, db, b.ID, "item.changed") != beforeB+1 || changeCount(ctx, t, db, both.ID, "item.changed") != beforeBoth+1 {
		t.Fatal("one change entry per flagged item")
	}
	firstID := got[b.ID][0].ID

	later := when.Add(time.Hour)
	arts.SetClock(func() time.Time { return later })
	place(revA, "changes_requested")
	if _, err := submit(); err != nil {
		t.Fatal(err)
	}
	got = read()
	if list := got[b.ID]; len(list) != 1 || list[0].ID != firstID || list[0].Message != `"Proposal" has a new version (v3)` || !list[0].At.Equal(later) {
		t.Fatalf("updated %+v", list)
	}
	if flagRows(ctx, t, db) != 4 {
		t.Fatalf("rows %d", flagRows(ctx, t, db))
	}

	arts.SetClock(func() time.Time { return later.Add(time.Hour) })
	place(revB, "in_progress")
	if art, err := submit(); err != nil || art.Version != 1 {
		t.Fatalf("advance %v %+v", err, art)
	}
	if list := read()[b.ID]; len(list) != 1 || !list[0].At.Equal(later) {
		t.Fatalf("advancement raised %+v", list)
	}

	place(revB, "changes_requested")
	putClaim(ctx, t, db, a.ID, revB, "user-grace", time.Now().Add(time.Hour))
	beforeB = changeCount(ctx, t, db, b.ID, "item.changed")
	if _, err := submit(); !errors.Is(err, artifacts.ErrAlreadyClaimed) {
		t.Fatalf("claimed %v", err)
	}
	if list := read()[b.ID]; len(list) != 1 || !list[0].At.Equal(later) || changeCount(ctx, t, db, b.ID, "item.changed") != beforeB {
		t.Fatalf("failed submit raised %+v", list)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM board_claims WHERE item_id = ?`, a.ID); err != nil {
		t.Fatal(err)
	}

	title := "Proposal two"
	current, err := itemSvc.Get(ctx, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := itemSvc.Edit(ctx, a.ID, items.Edit{UserID: "user-ada", Revision: current.Revision, Title: &title}); err != nil {
		t.Fatal(err)
	}
	if list := read()[b.ID]; len(list) != 1 || !list[0].At.Equal(later) {
		t.Fatalf("edit raised %+v", list)
	}

	var wg sync.WaitGroup
	start := make(chan struct{})
	errs := make([]error, 2)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, errs[i] = submit()
		}()
	}
	close(start)
	wg.Wait()
	okN := 0
	for _, err := range errs {
		switch {
		case err == nil:
			okN++
		case !errors.Is(err, artifacts.ErrNotAccepting):
			t.Fatal(err)
		}
	}
	if list := read()[b.ID]; okN != 1 || len(list) != 1 || list[0].ID != firstID || list[0].Message != `"Proposal two" has a new version (v2)` || flagRows(ctx, t, db) != 4 {
		t.Fatalf("race ok %d %+v rows %d", okN, list, flagRows(ctx, t, db))
	}
}

func TestMySQLFlagsOnSendBackAndClear(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := migrated(ctx, t)
	users := &directory{names: map[string]string{revAda: "Ada", "user-grace": "Grace"}}
	itemSvc := items.New(store.NewMySQL(db), users)
	linkSvc := links.New(store.NewMySQL(db), users)
	flagSvc := flags.New(store.NewFlags(db), users)
	when := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	revs := newReview(db)
	revs.SetClock(func() time.Time { return when })

	source := seedAwaiting(ctx, t, db, revB)
	waiting := seedAwaiting(ctx, t, db, revA)
	rejected := makeItem(ctx, t, itemSvc, "Dropped")
	if _, err := itemSvc.Reject(ctx, rejected.ID, revAda, "not now"); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{waiting, rejected.ID} {
		if _, err := linkSvc.Add(ctx, id, links.Input{UserID: revAda, Type: links.TypeDependsOn, TargetID: source}); err != nil {
			t.Fatal(err)
		}
	}
	beforeWaiting := changeCount(ctx, t, db, waiting, "item.changed")
	comment, target := "redo", revA
	if _, err := revs.Decide(ctx, source, review.Input{UserID: revAda, Decision: review.DecisionSendBack, Comment: &comment, TargetStationID: &target}); err != nil {
		t.Fatal(err)
	}
	got, err := flagSvc.ForItems(ctx, []string{waiting, rejected.ID, source})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{waiting, rejected.ID} {
		if list := got[id]; len(list) != 1 || list[0].Reason != flags.ReasonSentBack || list[0].Message != `"Dark mode" was sent back` || list[0].SourceItemID != source {
			t.Fatalf("sent back %s %+v", id, list)
		}
	}
	if len(got[source]) != 0 || changeCount(ctx, t, db, waiting, "item.changed") != beforeWaiting+1 {
		t.Fatalf("source flagged %+v", got[source])
	}

	moved, err := revs.Decide(ctx, waiting, review.Input{UserID: revAda, Decision: review.DecisionApprove})
	if err != nil || moved.StationID == nil || *moved.StationID != revB {
		t.Fatalf("approve flagged %v %+v", err, moved)
	}
	got, err = flagSvc.ForItems(ctx, []string{waiting, rejected.ID})
	if err != nil || len(got[waiting]) != 1 {
		t.Fatalf("flag kept %v %+v", err, got)
	}
	flag, otherFlag, missing := got[waiting][0], got[rejected.ID][0], "00000000-0000-4000-8000-000000000000"
	for _, tc := range []struct {
		item, flag string
		want       error
	}{{waiting, otherFlag.ID, flags.ErrNotFound}, {waiting, missing, flags.ErrNotFound}, {missing, flag.ID, flags.ErrItemNotFound}} {
		if err := flagSvc.Clear(ctx, tc.item, tc.flag, revAda); !errors.Is(err, tc.want) {
			t.Fatalf("clear %+v %v", tc, err)
		}
	}
	beforeChanged := changeCount(ctx, t, db, waiting, "item.changed")
	if err := flagSvc.Clear(ctx, waiting, flag.ID, revAda); err != nil {
		t.Fatal(err)
	}
	got, err = flagSvc.ForItems(ctx, []string{waiting})
	if err != nil || len(got[waiting]) != 0 || changeCount(ctx, t, db, waiting, "item.changed") != beforeChanged+1 {
		t.Fatalf("cleared %v %+v", err, got)
	}
	if msg := clearedComment(ctx, t, db, waiting); msg != revB+`|comment|human|user-ada|Cleared: "Dark mode" was sent back` {
		t.Fatalf("comment %s", msg)
	}
	if err := flagSvc.Clear(ctx, waiting, flag.ID, revAda); !errors.Is(err, flags.ErrNotFound) {
		t.Fatalf("cleared twice %v", err)
	}
	if err := flagSvc.Clear(ctx, rejected.ID, otherFlag.ID, revAda); err != nil {
		t.Fatal(err)
	}
	if msg := clearedComment(ctx, t, db, rejected.ID); msg != `inbox|comment|human|user-ada|Cleared: "Dark mode" was sent back` {
		t.Fatalf("inbox comment %s", msg)
	}
}

func clearedComment(ctx context.Context, t *testing.T, db *sql.DB, id string) string {
	t.Helper()
	var msg string
	if err := db.QueryRowContext(ctx, `SELECT CONCAT(IFNULL(station_id,'inbox'),'|',kind,'|',role,'|',created_by,'|',body) FROM board_messages WHERE item_id = ? AND body LIKE 'Cleared:%'`, id).Scan(&msg); err != nil {
		t.Fatal(err)
	}
	return msg
}

func flagRows(ctx context.Context, t *testing.T, db *sql.DB) int {
	t.Helper()
	return schemaCount(ctx, t, db, `SELECT COUNT(*) FROM board_item_flags`)
}
