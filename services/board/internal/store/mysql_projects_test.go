package store_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/board/internal/projects" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/store"    // pragma: allowlist secret
)

func TestBD_PRJ_04_MySQLConcurrentSameName(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	svc := projects.New(store.NewProjects(db))
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, errs[i] = svc.Create(ctx, "SameName", nil, nil)
		}(i)
	}
	wg.Wait()
	var created, taken int
	for _, err := range errs {
		switch {
		case err == nil:
			created++
		case errors.Is(err, projects.ErrNameTaken):
			taken++
		default:
			t.Fatalf("err %v", err)
		}
	}
	if created != 1 || taken != 1 {
		t.Fatalf("created %d taken %d errs %v", created, taken, errs)
	}
	list, err := svc.List(ctx)
	if err != nil || len(list) != 1 || list[0].Name != "SameName" {
		t.Fatalf("%v %+v", err, list)
	}
}

func TestBD_PRJ_05_MySQLLimitAndUniqueIndex(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	if version, dirty := migrationVersion(ctx, t, db); version != 29 || dirty {
		t.Fatalf("version %d dirty %v", version, dirty)
	}
	unique := schemaCount(ctx, t, db, `SELECT COUNT(DISTINCT index_name) FROM information_schema.statistics WHERE table_schema = DATABASE() AND table_name = 'board_projects' AND index_name = 'board_projects_name' AND non_unique = 0`)
	if unique != 1 {
		t.Fatalf("unique index %d", unique)
	}
	svc := projects.New(store.NewProjects(db))
	for i := 0; i < 99; i++ {
		if _, err := svc.Create(ctx, fmt.Sprintf("N%03d", i), nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, errs[i] = svc.Create(ctx, fmt.Sprintf("Race%d", i), nil, nil)
		}(i)
	}
	wg.Wait()
	var ok, limit int
	for _, err := range errs {
		var invalid *projects.Invalid
		switch {
		case err == nil:
			ok++
		case errors.As(err, &invalid):
			limit++
		default:
			t.Fatalf("err %v", err)
		}
	}
	if ok != 1 || limit != 1 {
		t.Fatalf("ok %d limit %d errs %v", ok, limit, errs)
	}
	_, err := svc.Create(ctx, "N000", nil, nil)
	var invalid *projects.Invalid
	if !errors.As(err, &invalid) {
		t.Fatalf("limit before taken: %v", err)
	}
	list, err := svc.List(ctx)
	if err != nil || len(list) != 100 {
		t.Fatalf("len %d %v", len(list), err)
	}
	if err := store.Steps(testDSN, -11); err != nil {
		t.Fatal(err)
	}
	if version, dirty := migrationVersion(ctx, t, db); version != 18 || dirty || schemaCount(ctx, t, db, `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = DATABASE() AND table_name = 'board_projects'`) != 0 {
		t.Fatalf("down %d dirty %v", version, dirty)
	}
}

func TestBD_PRJ_04_MySQLAccentSensitiveNames(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	var collation string
	if err := db.QueryRowContext(ctx, `SELECT collation_name FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = 'board_projects' AND column_name = 'name'`).Scan(&collation); err != nil {
		t.Fatal(err)
	}
	if collation != "utf8mb4_0900_as_ci" {
		t.Fatalf("collation %s", collation)
	}
	svc := projects.New(store.NewProjects(db))
	if _, err := svc.Create(ctx, "cafe", nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(ctx, "café", nil, nil); err != nil {
		t.Fatalf("accent %v", err)
	}
	_, err := svc.Create(ctx, "Cafe", nil, nil)
	if !errors.Is(err, projects.ErrNameTaken) {
		t.Fatalf("case %v", err)
	}
	list, err := svc.List(ctx)
	if err != nil || len(list) != 2 {
		t.Fatalf("%v %+v", err, list)
	}
}

func TestBD_PRJ_07_MySQLConcurrentPatchKeepsBothFields(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	svc := projects.New(store.NewProjects(db))
	old := "old"
	created, err := svc.Create(ctx, "Keep", &old, nil)
	if err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	var wg sync.WaitGroup
	errs := make([]error, 2)
	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start
		name := "Renamed"
		_, errs[0] = svc.Update(ctx, created.ID, projects.Patch{HasName: true, Name: &name})
	}()
	go func() {
		defer wg.Done()
		<-start
		desc := "new"
		_, errs[1] = svc.Update(ctx, created.ID, projects.Patch{HasDescription: true, Description: &desc})
	}()
	close(start)
	wg.Wait()
	if errs[0] != nil || errs[1] != nil {
		t.Fatalf("patch %v", errs)
	}
	got, err := store.NewProjects(db).Get(ctx, created.ID)
	if err != nil || got.Name != "Renamed" || got.Description == nil || *got.Description != "new" {
		t.Fatalf("lost update %v %+v", err, got)
	}
}
