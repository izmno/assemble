package store_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/board/internal/projects" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/store"    // pragma: allowlist secret
)

func TestBD_PRL_MySQLMigrationAndDefault(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	if version, dirty := migrationVersion(ctx, t, db); version != 29 || dirty {
		t.Fatalf("version %d dirty %v", version, dirty)
	}
	if schemaCount(ctx, t, db, `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = DATABASE() AND table_name = 'board_project_rules'`) != 1 {
		t.Fatal("missing table")
	}
	svc := projects.New(store.NewProjects(db))
	created, err := svc.Create(ctx, "Rules", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := store.NewProjects(db).GetRules(ctx, created.ID)
	if err != nil || got.Rules != "" || got.Revision != 0 {
		t.Fatalf("default %v %+v", err, got)
	}
	if n := schemaCount(ctx, t, db, `SELECT COUNT(*) FROM board_project_rules`); n != 0 {
		t.Fatalf("backfill %d", n)
	}
	if err := store.Steps(testDSN, -9); err != nil {
		t.Fatal(err)
	}
	if version, dirty := migrationVersion(ctx, t, db); version != 20 || dirty || schemaCount(ctx, t, db, `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = DATABASE() AND table_name = 'board_project_rules'`) != 0 {
		t.Fatalf("down %d dirty %v", version, dirty)
	}
}

func TestBD_PRL_MySQLWriteClearNoopAndStale(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	svc := projects.New(store.NewProjects(db))
	created, err := svc.Create(ctx, "Rules", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	st := store.NewProjects(db)
	got, err := st.PutRules(ctx, created.ID, "", 0, nil)
	if err != nil || got.Rules != "" || got.Revision != 0 {
		t.Fatalf("initial noop %v %+v", err, got)
	}
	if n := schemaCount(ctx, t, db, `SELECT COUNT(*) FROM board_project_rules`); n != 0 {
		t.Fatalf("noop wrote %d", n)
	}
	text := "  keep\nspaces  "
	got, err = st.PutRules(ctx, created.ID, text, 0, nil)
	if err != nil || got.Rules != text || got.Revision != 1 {
		t.Fatalf("create %v %+v", err, got)
	}
	got, err = st.PutRules(ctx, created.ID, text, 1, nil)
	if err != nil || got.Rules != text || got.Revision != 1 {
		t.Fatalf("noop %v %+v", err, got)
	}
	_, err = st.PutRules(ctx, created.ID, text, 0, nil)
	if !errors.Is(err, projects.ErrStaleRevision) {
		t.Fatalf("stale same text %v", err)
	}
	_, err = st.PutRules(ctx, created.ID, "other", 2, nil)
	if !errors.Is(err, projects.ErrStaleRevision) {
		t.Fatalf("future %v", err)
	}
	got, err = st.GetRules(ctx, created.ID)
	if err != nil || got.Rules != text || got.Revision != 1 {
		t.Fatalf("unchanged %v %+v", err, got)
	}
	got, err = st.PutRules(ctx, created.ID, "", 1, nil)
	if err != nil || got.Rules != "" || got.Revision != 2 {
		t.Fatalf("clear %v %+v", err, got)
	}
	_, err = st.GetRules(ctx, "55555555-5555-4555-8555-555555555555")
	if !errors.Is(err, projects.ErrNotFound) {
		t.Fatalf("missing get %v", err)
	}
	_, err = st.PutRules(ctx, "55555555-5555-4555-8555-555555555555", "x", 0, nil)
	if !errors.Is(err, projects.ErrNotFound) {
		t.Fatalf("missing put %v", err)
	}
}

func TestBD_PRL_MySQLConcurrentPutRules(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	svc := projects.New(store.NewProjects(db))
	created, err := svc.Create(ctx, "Race", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	st := store.NewProjects(db)
	start := make(chan struct{})
	var wg sync.WaitGroup
	errs := make([]error, 2)
	texts := []string{"one", "two"}
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			_, errs[i] = st.PutRules(ctx, created.ID, texts[i], 0, nil)
		}(i)
	}
	close(start)
	wg.Wait()
	var ok, stale int
	for _, err := range errs {
		switch {
		case err == nil:
			ok++
		case errors.Is(err, projects.ErrStaleRevision):
			stale++
		default:
			t.Fatalf("err %v", err)
		}
	}
	if ok != 1 || stale != 1 {
		t.Fatalf("ok %d stale %d errs %v", ok, stale, errs)
	}
	got, err := st.GetRules(ctx, created.ID)
	if err != nil || got.Revision != 1 || (got.Rules != "one" && got.Rules != "two") {
		t.Fatalf("winner %v %+v", err, got)
	}
}
