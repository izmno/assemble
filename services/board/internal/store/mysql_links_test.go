package store_test

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Izmno/assemble/pkg/item"                      // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/links" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/store" // pragma: allowlist secret
)

func TestMigrateLinks(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	if version, dirty := migrationVersion(ctx, t, db); version != 29 || dirty || linkTable(ctx, t, db) != 1 {
		t.Fatalf("version %d dirty %v table %d", version, dirty, linkTable(ctx, t, db))
	}
	indexes := linkIndexes(ctx, t, db)
	if !strings.Contains(indexes, "board_item_links_from") || !strings.Contains(indexes, "board_item_links_to") || linkForeignKeys(ctx, t, db) != 2 {
		t.Fatalf("indexes %s fks %d", indexes, linkForeignKeys(ctx, t, db))
	}
	if err := store.Steps(testDSN, -14); err != nil {
		t.Fatal(err)
	}
	if version, dirty := migrationVersion(ctx, t, db); version != 15 || dirty || linkTable(ctx, t, db) != 0 {
		t.Fatalf("down %d dirty %v table %d", version, dirty, linkTable(ctx, t, db))
	}
	if err := store.Migrate(testDSN); err != nil || linkTable(ctx, t, db) != 1 {
		t.Fatal(err)
	}
}

func TestMySQLLinks(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := migrated(ctx, t)
	users := &directory{names: map[string]string{"user-ada": "Ada Lovelace"}}
	itemsSvc := items.New(store.NewMySQL(db), users)
	linkSvc := links.New(store.NewMySQL(db), users)
	when := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	linkSvc.SetClock(func() time.Time { return when })
	a := makeItem(ctx, t, itemsSvc, "Proposal")
	b := makeItem(ctx, t, itemsSvc, "Spec")
	c := makeItem(ctx, t, itemsSvc, "Follow-up")
	beforeA := changeCount(ctx, t, db, a.ID, "item.changed")
	beforeB := changeCount(ctx, t, db, b.ID, "item.changed")
	if _, err := linkSvc.Add(ctx, a.ID, links.Input{UserID: "user-ada", Type: links.TypeDependsOn, TargetID: b.ID}); err != nil {
		t.Fatal(err)
	}
	linkSvc.SetClock(func() time.Time { return when.Add(time.Second) })
	if _, err := linkSvc.Add(ctx, a.ID, links.Input{UserID: "user-ada", Type: links.TypeDependsOn, TargetID: c.ID}); err != nil {
		t.Fatal(err)
	}
	if changeCount(ctx, t, db, a.ID, "item.changed") != beforeA+2 || changeCount(ctx, t, db, b.ID, "item.changed") != beforeB+1 || changeCount(ctx, t, db, c.ID, "item.changed") != 2 {
		t.Fatal("changes")
	}
	lists, err := linkSvc.For(ctx, a.ID)
	if err != nil || len(lists.DependsOn) != 2 || lists.DependsOn[0] != b.ID || lists.DependsOn[1] != c.ID {
		t.Fatalf("%v %+v", err, lists)
	}
	if _, err := linkSvc.Add(ctx, b.ID, links.Input{UserID: "user-ada", Type: links.TypeDependsOn, TargetID: c.ID}); err != nil {
		t.Fatal(err)
	}
	rows := linkRows(ctx, t, db)
	if _, err := linkSvc.Add(ctx, c.ID, links.Input{UserID: "user-ada", Type: links.TypeDependsOn, TargetID: a.ID}); !errors.Is(err, links.ErrCycle) || linkRows(ctx, t, db) != rows {
		t.Fatalf("%v rows %d", err, linkRows(ctx, t, db))
	}
	if _, err := linkSvc.Add(ctx, a.ID, links.Input{UserID: "user-ada", Type: links.TypeDerivedFrom, TargetID: b.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := linkSvc.Add(ctx, a.ID, links.Input{UserID: "user-ada", Type: links.TypeDerivedFrom, TargetID: c.ID}); !errors.Is(err, links.ErrParent) {
		t.Fatal(err)
	}
	if _, err := linkSvc.Add(ctx, a.ID, links.Input{UserID: "user-ada", Type: links.TypeDependsOn, TargetID: b.ID}); !errors.Is(err, links.ErrExists) {
		t.Fatal(err)
	}
	beforeA = changeCount(ctx, t, db, a.ID, "item.changed")
	beforeB = changeCount(ctx, t, db, b.ID, "item.changed")
	if err := linkSvc.Remove(ctx, a.ID, links.TypeDependsOn, b.ID, "user-ada"); err != nil {
		t.Fatal(err)
	}
	if changeCount(ctx, t, db, a.ID, "item.changed") != beforeA+1 || changeCount(ctx, t, db, b.ID, "item.changed") != beforeB+1 {
		t.Fatal("remove changes")
	}
	lists, err = linkSvc.For(ctx, b.ID)
	if err != nil || len(lists.DependedOnBy) != 0 {
		t.Fatalf("%v %+v", err, lists)
	}
	rejected := makeItem(ctx, t, itemsSvc, "Retired")
	if _, err := itemsSvc.Reject(ctx, rejected.ID, "user-ada", "Not now"); err != nil {
		t.Fatal(err)
	}
	if _, err := linkSvc.Add(ctx, rejected.ID, links.Input{UserID: "user-ada", Type: links.TypeDerivedFrom, TargetID: b.ID}); err != nil {
		t.Fatal(err)
	}
	if err := linkSvc.Remove(ctx, rejected.ID, links.TypeDerivedFrom, b.ID, "user-ada"); err != nil {
		t.Fatal(err)
	}
}

func TestMySQLConcurrentLinkCycle(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := migrated(ctx, t)
	users := &directory{names: map[string]string{"user-ada": "Ada Lovelace"}}
	itemsSvc := items.New(store.NewMySQL(db), users)
	linkSvc := links.New(store.NewMySQL(db), users)
	a := makeItem(ctx, t, itemsSvc, "Left")
	b := makeItem(ctx, t, itemsSvc, "Right")
	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(2)
	var errA, errB error
	go func() {
		defer wg.Done()
		<-start
		_, errA = linkSvc.Add(ctx, a.ID, links.Input{UserID: "user-ada", Type: links.TypeDependsOn, TargetID: b.ID})
	}()
	go func() {
		defer wg.Done()
		<-start
		_, errB = linkSvc.Add(ctx, b.ID, links.Input{UserID: "user-ada", Type: links.TypeDependsOn, TargetID: a.ID})
	}()
	close(start)
	wg.Wait()
	ok, cyc := 0, 0
	for _, err := range []error{errA, errB} {
		switch {
		case err == nil:
			ok++
		case errors.Is(err, links.ErrCycle):
			cyc++
		default:
			t.Fatal(err)
		}
	}
	if ok != 1 || cyc != 1 || linkRows(ctx, t, db) != 1 {
		t.Fatalf("ok %d cycle %d rows %d a %v b %v", ok, cyc, linkRows(ctx, t, db), errA, errB)
	}
}

func TestMySQLLinkIDCase(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := migrated(ctx, t)
	users := &directory{names: map[string]string{"user-ada": "Ada Lovelace"}}
	itemsSvc := items.New(store.NewMySQL(db), users)
	linkSvc := links.New(store.NewMySQL(db), users)
	a := makeItem(ctx, t, itemsSvc, "Proposal")
	b := makeItem(ctx, t, itemsSvc, "Spec")
	c := makeItem(ctx, t, itemsSvc, "Follow-up")
	beforeA := changeCount(ctx, t, db, a.ID, "item.changed")
	beforeB := changeCount(ctx, t, db, b.ID, "item.changed")
	got, err := linkSvc.Add(ctx, strings.ToUpper(a.ID), links.Input{UserID: "user-ada", Type: links.TypeDependsOn, TargetID: strings.ToUpper(b.ID)})
	if err != nil || got.TargetID != b.ID {
		t.Fatalf("%v %+v", err, got)
	}
	var itemID, targetID string
	if err := db.QueryRowContext(ctx, `SELECT item_id, target_id FROM board_item_links`).Scan(&itemID, &targetID); err != nil || itemID != a.ID || targetID != b.ID {
		t.Fatalf("%v stored %q %q", err, itemID, targetID)
	}
	lists, err := linkSvc.For(ctx, a.ID)
	other, err2 := linkSvc.For(ctx, b.ID)
	if err != nil || err2 != nil || len(lists.DependsOn) != 1 || lists.DependsOn[0] != b.ID || len(other.DependedOnBy) != 1 || other.DependedOnBy[0] != a.ID {
		t.Fatalf("%v %v %+v %+v", err, err2, lists, other)
	}
	if _, err := linkSvc.Add(ctx, strings.ToUpper(b.ID), links.Input{UserID: "user-ada", Type: links.TypeDependsOn, TargetID: strings.ToUpper(a.ID)}); !errors.Is(err, links.ErrCycle) || linkRows(ctx, t, db) != 1 {
		t.Fatalf("%v rows %d", err, linkRows(ctx, t, db))
	}
	var invalid *links.Invalid
	if _, err := linkSvc.Add(ctx, strings.ToUpper(a.ID), links.Input{UserID: "user-ada", Type: links.TypeDependsOn, TargetID: a.ID}); !errors.As(err, &invalid) {
		t.Fatal(err)
	}
	if _, err := linkSvc.Add(ctx, strings.ToUpper(a.ID), links.Input{UserID: "user-ada", Type: links.TypeDerivedFrom, TargetID: strings.ToUpper(b.ID)}); err != nil {
		t.Fatal(err)
	}
	if _, err := linkSvc.Add(ctx, a.ID, links.Input{UserID: "user-ada", Type: links.TypeDerivedFrom, TargetID: strings.ToUpper(c.ID)}); !errors.Is(err, links.ErrParent) || linkRows(ctx, t, db) != 2 {
		t.Fatalf("%v rows %d", err, linkRows(ctx, t, db))
	}
	if err := linkSvc.Remove(ctx, strings.ToUpper(a.ID), links.TypeDependsOn, strings.ToLower(b.ID), "user-ada"); err != nil {
		t.Fatal(err)
	}
	var changed string
	if err := db.QueryRowContext(ctx, `SELECT item_id FROM board_changes WHERE kind = 'item.changed' ORDER BY seq DESC LIMIT 1`).Scan(&changed); err != nil || changed != b.ID {
		t.Fatalf("%v %q", err, changed)
	}
	if lists, err = linkSvc.For(ctx, a.ID); err != nil || len(lists.DependsOn) != 0 || len(lists.DerivedFrom) != 1 || lists.DerivedFrom[0] != b.ID || changeCount(ctx, t, db, a.ID, "item.changed") != beforeA+3 || changeCount(ctx, t, db, b.ID, "item.changed") != beforeB+3 {
		t.Fatalf("%v %+v", err, lists)
	}
}

func TestMySQLConcurrentDisjointCycle(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := migrated(ctx, t)
	users := &directory{names: map[string]string{"user-ada": "Ada Lovelace"}}
	itemsSvc := items.New(store.NewMySQL(db), users)
	linkSvc := links.New(store.NewMySQL(db), users)
	a := makeItem(ctx, t, itemsSvc, "A")
	b := makeItem(ctx, t, itemsSvc, "B")
	c := makeItem(ctx, t, itemsSvc, "C")
	d := makeItem(ctx, t, itemsSvc, "D")
	if _, err := linkSvc.Add(ctx, a.ID, links.Input{UserID: "user-ada", Type: links.TypeDependsOn, TargetID: b.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := linkSvc.Add(ctx, c.ID, links.Input{UserID: "user-ada", Type: links.TypeDependsOn, TargetID: d.ID}); err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(2)
	var errBC, errDA error
	go func() {
		defer wg.Done()
		<-start
		_, errBC = linkSvc.Add(ctx, b.ID, links.Input{UserID: "user-ada", Type: links.TypeDependsOn, TargetID: c.ID})
	}()
	go func() {
		defer wg.Done()
		<-start
		_, errDA = linkSvc.Add(ctx, d.ID, links.Input{UserID: "user-ada", Type: links.TypeDependsOn, TargetID: a.ID})
	}()
	close(start)
	wg.Wait()
	ok, cyc := 0, 0
	for _, err := range []error{errBC, errDA} {
		switch {
		case err == nil:
			ok++
		case errors.Is(err, links.ErrCycle):
			cyc++
		default:
			t.Fatal(err)
		}
	}
	if ok != 1 || cyc != 1 || linkRows(ctx, t, db) != 3 {
		t.Fatalf("ok %d cycle %d rows %d bc %v da %v", ok, cyc, linkRows(ctx, t, db), errBC, errDA)
	}
}

func TestMySQLConcurrentDerivedParent(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := migrated(ctx, t)
	users := &directory{names: map[string]string{"user-ada": "Ada Lovelace"}}
	itemsSvc := items.New(store.NewMySQL(db), users)
	linkSvc := links.New(store.NewMySQL(db), users)
	a := makeItem(ctx, t, itemsSvc, "Child")
	b := makeItem(ctx, t, itemsSvc, "Left")
	c := makeItem(ctx, t, itemsSvc, "Right")
	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(2)
	var errB, errC error
	go func() {
		defer wg.Done()
		<-start
		_, errB = linkSvc.Add(ctx, a.ID, links.Input{UserID: "user-ada", Type: links.TypeDerivedFrom, TargetID: b.ID})
	}()
	go func() {
		defer wg.Done()
		<-start
		_, errC = linkSvc.Add(ctx, strings.ToUpper(a.ID), links.Input{UserID: "user-ada", Type: links.TypeDerivedFrom, TargetID: c.ID})
	}()
	close(start)
	wg.Wait()
	ok, parent := 0, 0
	for _, err := range []error{errB, errC} {
		switch {
		case err == nil:
			ok++
		case errors.Is(err, links.ErrParent):
			parent++
		default:
			t.Fatal(err)
		}
	}
	lists, err := linkSvc.For(ctx, a.ID)
	if ok != 1 || parent != 1 || err != nil || len(lists.DerivedFrom) != 1 || linkRows(ctx, t, db) != 1 {
		t.Fatalf("ok %d parent %d rows %d b %v c %v %+v", ok, parent, linkRows(ctx, t, db), errB, errC, lists)
	}
}

func TestMySQLDeleteDropsLink(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := migrated(ctx, t)
	users := &directory{names: map[string]string{"user-ada": "Ada Lovelace"}}
	itemsSvc := items.New(store.NewMySQL(db), users)
	linkSvc := links.New(store.NewMySQL(db), users)
	a := makeItem(ctx, t, itemsSvc, "Gone")
	b := makeItem(ctx, t, itemsSvc, "Stays")
	if _, err := linkSvc.Add(ctx, a.ID, links.Input{UserID: "user-ada", Type: links.TypeDependsOn, TargetID: b.ID}); err != nil {
		t.Fatal(err)
	}
	beforeB := changeCount(ctx, t, db, b.ID, "item.changed")
	if err := itemsSvc.Delete(ctx, a.ID, "user-ada"); err != nil {
		t.Fatal(err)
	}
	lists, err := linkSvc.For(ctx, b.ID)
	if err != nil || linkRows(ctx, t, db) != 0 || len(lists.DependedOnBy) != 0 || changeCount(ctx, t, db, b.ID, "item.changed") != beforeB+1 {
		t.Fatalf("%v rows %d changes %d %+v", err, linkRows(ctx, t, db), changeCount(ctx, t, db, b.ID, "item.changed"), lists)
	}
}

func makeItem(ctx context.Context, t *testing.T, svc *items.Service, title string) items.Item {
	t.Helper()
	got, err := svc.Create(ctx, "user-ada", item.Input{Title: title})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func linkTable(ctx context.Context, t *testing.T, db *sql.DB) int {
	t.Helper()
	return schemaCount(ctx, t, db, `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = DATABASE() AND table_name = 'board_item_links'`)
}

func linkForeignKeys(ctx context.Context, t *testing.T, db *sql.DB) int {
	t.Helper()
	return schemaCount(ctx, t, db, `SELECT COUNT(*) FROM information_schema.referential_constraints WHERE constraint_schema = DATABASE() AND table_name = 'board_item_links'`)
}

func linkIndexes(ctx context.Context, t *testing.T, db *sql.DB) string {
	t.Helper()
	rows, err := db.QueryContext(ctx, `SELECT DISTINCT index_name FROM information_schema.statistics WHERE table_schema = DATABASE() AND table_name = 'board_item_links'`)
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
	return strings.Join(names, ",")
}

func linkRows(ctx context.Context, t *testing.T, db *sql.DB) int {
	t.Helper()
	var n int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM board_item_links`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
