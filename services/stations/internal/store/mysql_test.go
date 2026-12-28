package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	gosql "github.com/go-sql-driver/mysql"
	"github.com/golang-migrate/migrate/v4"
	migmysql "github.com/golang-migrate/migrate/v4/database/mysql"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/testcontainers/testcontainers-go/modules/mysql"

	"github.com/Izmno/assemble/services/stations/internal/agents" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/stations/internal/line"   // pragma: allowlist secret
)

var testDSN string

func TestMain(m *testing.M) {
	local := "assemble:assemble@tcp(127.0.0.1:3306)/assemble?parseTime=true"
	if pingMySQL(local) {
		testDSN = local
		os.Exit(m.Run())
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	mysqlC, err := mysql.Run(ctx, "mysql:8.4",
		mysql.WithDatabase("assemble"),
		mysql.WithUsername("assemble"),
		mysql.WithPassword("assemble"),
	)
	if err != nil {
		fmt.Fprintf(os.Stderr, "mysql: %v\n", err)
		os.Exit(1)
	}
	testDSN, err = mysqlC.ConnectionString(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "dsn: %v\n", err)
		_ = mysqlC.Terminate(context.Background())
		os.Exit(1)
	}
	code := m.Run()
	_ = mysqlC.Terminate(context.Background())
	os.Exit(code)
}

func pingMySQL(dsn string) bool {
	db, err := Open(dsn)
	if err != nil {
		return false
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return db.PingContext(ctx) == nil
}

func TestMigrationUpDownAndIdempotent(t *testing.T) {
	db := reset(t)
	var lockRows int
	if err := db.QueryRow(`SELECT COUNT(*) FROM stations_line_lock`).Scan(&lockRows); err != nil {
		t.Fatal(err)
	}
	if lockRows != 1 {
		t.Fatalf("lock rows %d", lockRows)
	}
	var configs int
	if err := db.QueryRow(`
		SELECT COUNT(*) FROM information_schema.tables
		WHERE table_schema = DATABASE() AND table_name = 'stations_station_configs'`).Scan(&configs); err != nil {
		t.Fatal(err)
	}
	if configs != 1 {
		t.Fatalf("stations_station_configs %d", configs)
	}
	var revisions int
	if err := db.QueryRow(`
		SELECT COUNT(*) FROM information_schema.tables
		WHERE table_schema = DATABASE() AND table_name = 'stations_config_revisions'`).Scan(&revisions); err != nil {
		t.Fatal(err)
	}
	if revisions != 1 {
		t.Fatalf("stations_config_revisions %d", revisions)
	}
	var version int
	if err := db.QueryRow(`SELECT version FROM stations_schema_migrations`).Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != 11 {
		t.Fatalf("version %d", version)
	}
	if err := Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	if err := apply(testDSN, false); err != nil {
		t.Fatal(err)
	}
	var tables int
	if err := db.QueryRow(`
		SELECT COUNT(*) FROM information_schema.tables
		WHERE table_schema = DATABASE() AND table_name IN (
			'stations', 'line_lock', 'station_configs',
			'stations_stations', 'stations_line_lock', 'stations_station_configs',
			'stations_config_revisions', 'stations_agents', 'stations_agent_lock',
			'stations_lines', 'stations_lines_lock')`).Scan(&tables); err != nil {
		t.Fatal(err)
	}
	if tables != 0 {
		t.Fatalf("tables left %d", tables)
	}
	if err := Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
}

func TestMySQLInsertShiftsAndRejectsDuplicates(t *testing.T) {
	svc := newService(t)
	ctx := context.Background()
	for _, name := range []string{"Input", "Proposed change", "Spec"} {
		if _, err := svc.Add(ctx, line.Create{Name: name, Artifact: name + " artifact"}); err != nil {
			t.Fatal(err)
		}
	}
	pos := 2
	got, err := svc.Add(ctx, line.Create{Name: "Implementation", Artifact: "Pull request", Position: &pos})
	if err != nil {
		t.Fatal(err)
	}
	if got.Position != 2 {
		t.Fatalf("position %d", got.Position)
	}
	rows, err := svc.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Input", "Implementation", "Proposed change", "Spec"}
	if len(rows) != len(want) {
		t.Fatalf("len %d", len(rows))
	}
	for i, row := range rows {
		if row.Name != want[i] || row.Position != i+1 {
			t.Fatalf("row %d %+v", i, row)
		}
	}
	if _, err := svc.Add(ctx, line.Create{Name: "  spec ", Artifact: "Spec page"}); !errors.Is(err, line.ErrNameTaken) {
		t.Fatalf("duplicate %v", err)
	}
	rows, err = svc.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 4 || rows[3].Name != "Spec" {
		t.Fatalf("after duplicate %+v", rows)
	}
}

func TestMySQLRoundTripUnicodeAndReopen(t *testing.T) {
	db := reset(t)
	svc := line.New(NewMySQL(db))
	name := strings.Repeat("ü", 64)
	artifact := strings.Repeat("界", 64)
	got, err := svc.Add(context.Background(), line.Create{Name: "  " + name + "  ", Artifact: artifact})
	if err != nil {
		t.Fatal(err)
	}
	if utf8.RuneCountInString(got.Name) != 64 || got.Artifact != artifact || got.Position != 1 {
		t.Fatalf("got %+v", got)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(testDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	rows, err := line.New(NewMySQL(reopened)).List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].ID != got.ID || rows[0].Name != name || rows[0].Position != 1 {
		t.Fatalf("reopened %+v", rows)
	}
	if !rows[0].CreatedAt.Equal(got.CreatedAt) {
		t.Fatalf("created %s want %s", rows[0].CreatedAt, got.CreatedAt)
	}
}

func TestMySQLConcurrentAddsKeepPositions(t *testing.T) {
	svc := newService(t)
	ctx := context.Background()
	for i := 0; i < line.MaxStations-1; i++ {
		if _, err := svc.Add(ctx, line.Create{Name: fmt.Sprintf("Station %02d", i), Artifact: "artifact"}); err != nil {
			t.Fatal(err)
		}
	}
	var wg sync.WaitGroup
	errs := make([]error, 2)
	start := make(chan struct{})
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			_, errs[i] = svc.Add(ctx, line.Create{Name: fmt.Sprintf("Extra %d", i), Artifact: "artifact"})
		}(i)
	}
	close(start)
	wg.Wait()
	var ok, bad int
	for _, err := range errs {
		switch {
		case err == nil:
			ok++
		case errors.Is(err, line.ErrInvalid):
			bad++
		default:
			t.Fatalf("err %v", err)
		}
	}
	if ok != 1 || bad != 1 {
		t.Fatalf("ok %d bad %d (%v)", ok, bad, errs)
	}
	rows, err := svc.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != line.MaxStations {
		t.Fatalf("len %d", len(rows))
	}
	seen := map[int]bool{}
	for _, row := range rows {
		if row.Position < 1 || row.Position > line.MaxStations || seen[row.Position] {
			t.Fatalf("position %d", row.Position)
		}
		seen[row.Position] = true
	}
}

func TestMySQLConcurrentFrontInsertsStayContiguous(t *testing.T) {
	svc := newService(t)
	ctx := context.Background()
	const n = 8
	var wg sync.WaitGroup
	errs := make([]error, n)
	start := make(chan struct{})
	pos := 1
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			_, errs[i] = svc.Add(ctx, line.Create{
				Name:     fmt.Sprintf("Mid %02d", i),
				Artifact: "artifact",
				Position: &pos,
			})
		}(i)
	}
	close(start)
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("add %d: %v", i, err)
		}
	}
	rows, err := svc.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != n {
		t.Fatalf("len %d", len(rows))
	}
	for i, row := range rows {
		if row.Position != i+1 {
			t.Fatalf("position %d = %d", i, row.Position)
		}
	}
}

func TestMySQLConfigPersistsAndConflicts(t *testing.T) {
	db := reset(t)
	svc := line.New(NewMySQL(db))
	ctx := context.Background()
	created, err := svc.Add(ctx, line.Create{Name: "Proposal", Artifact: "proposal"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := svc.Config(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Revision != 0 || got.UpdatedAt != nil || got.SendBack != "any_earlier" || got.Guidelines != "" {
		t.Fatalf("default %+v", got)
	}
	guidelines := strings.Repeat("ü", 20000)
	saved, err := svc.SaveConfig(ctx, created.ID, line.ConfigUpdate{
		Guidelines: guidelines,
		Builder:    line.Builder{Instructions: "Draft"},
		Inspector: line.Inspector{
			Enabled:        true,
			Instructions:   "Check",
			BlocksApproval: true,
		},
		SendBack: "previous_only",
		Revision: 0,
	})
	if err != nil {
		t.Fatal(err)
	}
	if saved.Revision != 1 || saved.UpdatedAt == nil || saved.Guidelines != guidelines {
		t.Fatalf("saved %+v", saved.Revision)
	}
	if _, err := svc.SaveConfig(ctx, created.ID, line.ConfigUpdate{SendBack: "none", Revision: 0}); !errors.Is(err, line.ErrRevisionConflict) {
		t.Fatalf("conflict %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(testDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	again, err := line.New(NewMySQL(reopened)).Config(context.Background(), created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if again.Guidelines != guidelines || again.Revision != 1 || again.SendBack != "previous_only" || !again.Inspector.BlocksApproval {
		t.Fatalf("reopened %+v", again)
	}
	if again.UpdatedAt == nil || !again.UpdatedAt.Equal(saved.UpdatedAt.UTC()) {
		t.Fatalf("updated %v want %v", again.UpdatedAt, saved.UpdatedAt)
	}
	if _, err := line.New(NewMySQL(reopened)).Config(context.Background(), "00000000-0000-4000-8000-000000000000"); !errors.Is(err, line.ErrNotFound) {
		t.Fatalf("missing %v", err)
	}
}

func TestMySQLUpdateMoveAndSoftDelete(t *testing.T) {
	db := reset(t)
	svc := line.New(NewMySQL(db))
	ctx := context.Background()
	names := []string{"Alpha", "Bravo", "Charlie", "Delta"}
	ids := make([]string, len(names))
	var created time.Time
	for i, name := range names {
		got, err := svc.Add(ctx, line.Create{Name: name, Artifact: name + " art"})
		if err != nil {
			t.Fatal(err)
		}
		ids[i] = got.ID
		if name == "Bravo" {
			created = got.CreatedAt
		}
	}
	if _, err := svc.SaveConfig(ctx, ids[1], line.ConfigUpdate{Guidelines: "keep-bravo", SendBack: "none"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SaveConfig(ctx, ids[2], line.ConfigUpdate{Guidelines: "keep-charlie", SendBack: "previous_only"}); err != nil {
		t.Fatal(err)
	}
	pos := 4
	moved, err := svc.Update(ctx, ids[1], line.UpdateStation{Position: &pos})
	if err != nil || moved.Position != 4 || moved.ID != ids[1] || !moved.CreatedAt.Equal(created) {
		t.Fatalf("down %+v %v", moved, err)
	}
	wantNames(t, svc, "Alpha", "Charlie", "Delta", "Bravo")
	pos = 1
	name, art := "  bRaVo ", " renamed "
	moved, err = svc.Update(ctx, ids[1], line.UpdateStation{Name: &name, Artifact: &art, Position: &pos})
	if err != nil || moved.Name != "bRaVo" || moved.Artifact != "renamed" || moved.Position != 1 || !moved.CreatedAt.Equal(created) {
		t.Fatalf("up %+v %v", moved, err)
	}
	wantNames(t, svc, "bRaVo", "Alpha", "Charlie", "Delta")
	cfg, err := svc.Config(ctx, ids[1])
	if err != nil || cfg.Guidelines != "keep-bravo" || cfg.Revision != 1 {
		t.Fatalf("config %+v %v", cfg, err)
	}
	if err := svc.Remove(ctx, ids[2]); err != nil {
		t.Fatal(err)
	}
	wantNames(t, svc, "bRaVo", "Alpha", "Delta")
	var deleted sql.NullTime
	if err := db.QueryRow(`SELECT deleted_at FROM stations_stations WHERE id = ?`, ids[2]).Scan(&deleted); err != nil {
		t.Fatal(err)
	}
	if !deleted.Valid || deleted.Time.IsZero() {
		t.Fatalf("deleted_at %v", deleted)
	}
	var guidelines string
	if err := db.QueryRow(`SELECT guidelines FROM stations_station_configs WHERE station_id = ?`, ids[2]).Scan(&guidelines); err != nil {
		t.Fatal(err)
	}
	if guidelines != "keep-charlie" {
		t.Fatalf("config %q", guidelines)
	}
	if _, err := svc.Config(ctx, ids[2]); !errors.Is(err, line.ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := svc.Update(ctx, ids[2], line.UpdateStation{}); !errors.Is(err, line.ErrNotFound) {
		t.Fatal(err)
	}
	if err := svc.Remove(ctx, ids[2]); !errors.Is(err, line.ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := svc.SaveConfig(ctx, ids[2], line.ConfigUpdate{SendBack: "none", Revision: 1}); !errors.Is(err, line.ErrNotFound) {
		t.Fatal(err)
	}
	pos = 2
	again, err := svc.Add(ctx, line.Create{Name: "Charlie", Artifact: "fresh", Position: &pos})
	if err != nil || again.ID == ids[2] {
		t.Fatalf("reuse %+v %v", again, err)
	}
	wantNames(t, svc, "bRaVo", "Charlie", "Alpha", "Delta")
	var active, dead int
	if err := db.QueryRow(`SELECT (SELECT COUNT(*) FROM stations_stations WHERE name_key = 'charlie' AND deleted_at IS NULL), (SELECT COUNT(*) FROM stations_stations WHERE name_key = 'charlie' AND deleted_at IS NOT NULL)`).Scan(&active, &dead); err != nil {
		t.Fatal(err)
	}
	if active != 1 || dead != 1 {
		t.Fatalf("active %d dead %d", active, dead)
	}
}

func TestMySQLLimitIgnoresSoftDeleted(t *testing.T) {
	db := reset(t)
	svc := line.New(NewMySQL(db))
	ctx := context.Background()
	var first string
	for i := 0; i < line.MaxStations; i++ {
		got, err := svc.Add(ctx, line.Create{Name: fmt.Sprintf("S%02d", i), Artifact: "a"})
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			first = got.ID
		}
	}
	if _, err := svc.Add(ctx, line.Create{Name: "Extra", Artifact: "a"}); !errors.Is(err, line.ErrInvalid) {
		t.Fatal(err)
	}
	if err := svc.Remove(ctx, first); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Add(ctx, line.Create{Name: "Extra", Artifact: "a"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Add(ctx, line.Create{Name: "Overflow", Artifact: "a"}); !errors.Is(err, line.ErrInvalid) {
		t.Fatal(err)
	}
	var total, active int
	if err := db.QueryRow(`SELECT (SELECT COUNT(*) FROM stations_stations), (SELECT COUNT(*) FROM stations_stations WHERE deleted_at IS NULL)`).Scan(&total, &active); err != nil {
		t.Fatal(err)
	}
	if total != line.MaxStations+1 || active != line.MaxStations {
		t.Fatalf("total %d active %d", total, active)
	}
}

func TestMySQLConcurrentEditsStayContiguous(t *testing.T) {
	svc := newService(t)
	ctx := context.Background()
	const n = 10
	ids := make([]string, n)
	for i := 0; i < n; i++ {
		got, err := svc.Add(ctx, line.Create{Name: fmt.Sprintf("C%02d", i), Artifact: "a"})
		if err != nil {
			t.Fatal(err)
		}
		ids[i] = got.ID
	}
	var wg sync.WaitGroup
	errs := make([]error, 8)
	start := make(chan struct{})
	pos := 1
	run := func(i int, fn func() error) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs[i] = fn()
		}()
	}
	for i := 0; i < 4; i++ {
		id := ids[i]
		run(i, func() error {
			_, err := svc.Update(ctx, id, line.UpdateStation{Position: &pos})
			return err
		})
	}
	run(4, func() error { return svc.Remove(ctx, ids[4]) })
	run(5, func() error { return svc.Remove(ctx, ids[5]) })
	run(6, func() error {
		_, err := svc.Add(ctx, line.Create{Name: "NewA", Artifact: "a", Position: &pos})
		return err
	})
	run(7, func() error {
		_, err := svc.Add(ctx, line.Create{Name: "NewB", Artifact: "a"})
		return err
	})
	close(start)
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("op %d: %v", i, err)
		}
	}
	rows, err := svc.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != n {
		t.Fatalf("len %d", len(rows))
	}
	seen := map[string]bool{}
	for i, row := range rows {
		if row.Position != i+1 || seen[strings.ToLower(row.Name)] {
			t.Fatalf("row %d %+v", i, row)
		}
		seen[strings.ToLower(row.Name)] = true
	}
}

func TestMySQLWipLimitRoundTripAndReuse(t *testing.T) {
	db := reset(t)
	svc := line.New(NewMySQL(db))
	ctx := context.Background()
	plain, err := svc.Add(ctx, line.Create{Name: "Input", Artifact: "entry"})
	if err != nil || plain.WipLimit != nil {
		t.Fatalf("plain %+v %v", plain, err)
	}
	one := 1
	low, err := svc.Add(ctx, line.Create{Name: "Spec", Artifact: "page", WipLimit: &one})
	if err != nil || low.WipLimit == nil || *low.WipLimit != 1 {
		t.Fatalf("one %+v %v", low, err)
	}
	ninety := 99
	top, err := svc.Add(ctx, line.Create{Name: "Review", Artifact: "notes", WipLimit: &ninety})
	if err != nil || top.WipLimit == nil || *top.WipLimit != 99 {
		t.Fatalf("top %+v %v", top, err)
	}
	if got := wipColumn(t, db, plain.ID); got.Valid {
		t.Fatalf("null column %+v", got)
	}
	if got := wipColumn(t, db, low.ID); !got.Valid || got.Int16 != 1 {
		t.Fatalf("column %+v", got)
	}
	if _, err := svc.SaveConfig(ctx, top.ID, line.ConfigUpdate{Guidelines: "keep", SendBack: "none"}); err != nil {
		t.Fatal(err)
	}

	for _, n := range []int{0, -1, 100} {
		bad := n
		if _, err := svc.Update(ctx, low.ID, line.UpdateStation{Name: sp("Renamed"), WipLimit: line.OptionalInt{Set: true, Value: &bad}}); !errors.Is(err, line.ErrInvalid) {
			t.Fatalf("update %d: %v", n, err)
		}
	}
	if got := wipColumn(t, db, low.ID); !got.Valid || got.Int16 != 1 {
		t.Fatalf("rejected write %+v", got)
	}
	renamed, err := svc.Update(ctx, low.ID, line.UpdateStation{Name: sp("  SPEC ")})
	if err != nil || renamed.Name != "SPEC" || renamed.WipLimit == nil || *renamed.WipLimit != 1 {
		t.Fatalf("preserve %+v %v", renamed, err)
	}
	pos := 1
	moved, err := svc.Update(ctx, low.ID, line.UpdateStation{Position: &pos})
	if err != nil || moved.Position != 1 || moved.WipLimit == nil || *moved.WipLimit != 1 {
		t.Fatalf("move %+v %v", moved, err)
	}
	cleared, err := svc.Update(ctx, low.ID, line.UpdateStation{WipLimit: line.OptionalInt{Set: true}})
	if err != nil || cleared.WipLimit != nil {
		t.Fatalf("clear %+v %v", cleared, err)
	}
	if got := wipColumn(t, db, low.ID); got.Valid {
		t.Fatalf("cleared %+v", got)
	}
	four := 4
	set, err := svc.Update(ctx, top.ID, line.UpdateStation{WipLimit: line.OptionalInt{Set: true, Value: &four}})
	if err != nil || set.WipLimit == nil || *set.WipLimit != 4 || set.Position != 3 {
		t.Fatalf("set %+v %v", set, err)
	}

	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(testDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	svc = line.New(NewMySQL(reopened))
	rows, err := svc.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 || rows[0].Name != "SPEC" || rows[0].WipLimit != nil || rows[2].Name != "Review" || rows[2].WipLimit == nil || *rows[2].WipLimit != 4 {
		t.Fatalf("reopened %+v", rows)
	}
	cfg, err := svc.Config(ctx, top.ID)
	if err != nil || cfg.Guidelines != "keep" || cfg.Revision != 1 {
		t.Fatalf("config %+v %v", cfg, err)
	}
	if err := svc.Remove(ctx, top.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Update(ctx, top.ID, line.UpdateStation{WipLimit: line.OptionalInt{Set: true, Value: &one}}); !errors.Is(err, line.ErrNotFound) {
		t.Fatal(err)
	}
	if got := wipColumn(t, reopened, top.ID); !got.Valid || got.Int16 != 4 {
		t.Fatalf("deleted column %+v", got)
	}
	again, err := svc.Add(ctx, line.Create{Name: "Review", Artifact: "fresh"})
	if err != nil || again.ID == top.ID || again.WipLimit != nil {
		t.Fatalf("reuse %+v %v", again, err)
	}
	if got := wipColumn(t, reopened, again.ID); got.Valid {
		t.Fatalf("new column %+v", got)
	}
	var active, dead int
	if err := reopened.QueryRow(`SELECT (SELECT COUNT(*) FROM stations_stations WHERE name_key = 'review' AND deleted_at IS NULL), (SELECT COUNT(*) FROM stations_stations WHERE name_key = 'review' AND deleted_at IS NOT NULL)`).Scan(&active, &dead); err != nil {
		t.Fatal(err)
	}
	if active != 1 || dead != 1 {
		t.Fatalf("active %d dead %d", active, dead)
	}
}

func TestWipLimitMigrationLeavesExistingNull(t *testing.T) {
	wipe(t)
	steps(t, 4)
	db := mustOpen(t)
	created := time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC)
	ids := []string{
		"11111111-1111-4111-8111-111111111111",
		"22222222-2222-4222-8222-222222222222",
		"33333333-3333-4333-8333-333333333333",
		"44444444-4444-4444-8444-444444444444",
	}
	mustExec(t, db, `INSERT INTO stations_stations (id, name, name_key, artifact, position, created_at) VALUES (?, 'Spec', 'spec', 'page', 1, ?)`, ids[0], created)
	mustExec(t, db, `INSERT INTO stations_stations (id, name, name_key, artifact, position, created_at) VALUES (?, 'Build', 'build', 'change', 2, ?)`, ids[1], created)
	mustExec(t, db, `INSERT INTO stations_stations (id, name, name_key, artifact, position, created_at) VALUES (?, 'Review', 'review', 'notes', 3, ?)`, ids[2], created)
	mustExec(t, db, `INSERT INTO stations_stations (id, name, name_key, artifact, position, created_at, deleted_at) VALUES (?, 'Old', 'old', 'gone', 1, ?, ?)`, ids[3], created, created)
	mustExec(t, db, `INSERT INTO stations_station_configs (station_id, guidelines, builder_instructions, inspector_enabled, inspector_instructions, inspector_blocks_approval, send_back, revision, updated_at) VALUES (?, 'keep', '', 0, '', 0, 'any_earlier', 4, ?)`, ids[0], created)
	db.Close()

	steps(t, 1)
	db = mustOpen(t)
	var dataType, nullable string
	mustScan(t, db, `SELECT DATA_TYPE, IS_NULLABLE FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = 'stations_stations' AND column_name = 'wip_limit'`, []any{&dataType, &nullable})
	if dataType != "smallint" || nullable != "YES" {
		t.Fatalf("column %s nullable %s", dataType, nullable)
	}
	var nulls int
	mustScan(t, db, `SELECT COUNT(*) FROM stations_stations WHERE wip_limit IS NOT NULL`, []any{&nulls})
	if nulls != 0 {
		t.Fatal(nulls)
	}
	var guidelines string
	var revision int
	var updated time.Time
	mustScan(t, db, `SELECT guidelines, revision, updated_at FROM stations_station_configs WHERE station_id = ?`, []any{&guidelines, &revision, &updated}, ids[0])
	if guidelines != "keep" || revision != 4 || !updated.Equal(created) {
		t.Fatalf("config %s %d %s", guidelines, revision, updated)
	}
	db.Close()

	if err := Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	db = mustOpen(t)
	svc := line.New(NewMySQL(db))
	rows, err := svc.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("len %d", len(rows))
	}
	for i, row := range rows {
		if row.WipLimit != nil || row.Worker != nil || row.Name != []string{"Spec", "Build", "Review"}[i] {
			t.Fatalf("row %d %+v", i, row)
		}
	}
	db.Close()

	steps(t, -7)
	db = mustOpen(t)
	t.Cleanup(func() { _ = db.Close() })
	var column, stations int
	mustScan(t, db, `SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = 'stations_stations' AND column_name = 'wip_limit'`, []any{&column})
	mustScan(t, db, `SELECT COUNT(*) FROM stations_stations`, []any{&stations})
	mustScan(t, db, `SELECT guidelines, revision, updated_at FROM stations_station_configs WHERE station_id = ?`, []any{&guidelines, &revision, &updated}, ids[0])
	if column != 0 || stations != 4 || guidelines != "keep" || revision != 4 || !updated.Equal(created) {
		t.Fatalf("down column %d stations %d config %s %d %s", column, stations, guidelines, revision, updated)
	}
}

func TestMySQLConfigRevisions(t *testing.T) {
	db := reset(t)
	svc := line.New(NewMySQL(db))
	ctx := context.Background()
	created, err := svc.Add(ctx, line.Create{Name: "Proposal", Artifact: "proposal"})
	if err != nil {
		t.Fatal(err)
	}
	user := "user-ada"
	saved, err := svc.SaveConfig(ctx, created.ID, line.ConfigUpdate{Guidelines: "A", SendBack: "none", SavedBy: &user})
	if err != nil {
		t.Fatal(err)
	}
	var gotUser sql.NullString
	var changed string
	var revision int
	var savedAt, updatedAt time.Time
	mustScan(t, db, `
		SELECT r.saved_by, r.changed, r.revision, r.saved_at, c.updated_at
		FROM stations_config_revisions r
		JOIN stations_station_configs c ON c.station_id = r.station_id AND c.revision = r.revision
		WHERE r.station_id = ?`, []any{&gotUser, &changed, &revision, &savedAt, &updatedAt}, created.ID)
	if !gotUser.Valid || gotUser.String != user || changed != "guidelines,sendBack" || revision != 1 || !savedAt.Equal(updatedAt) || saved.UpdatedAt == nil || !savedAt.Equal(saved.UpdatedAt.UTC()) {
		t.Fatalf("row %v %s %d %s %s", gotUser, changed, revision, savedAt, updatedAt)
	}
	if _, err := svc.SaveConfig(ctx, created.ID, line.ConfigUpdate{Guidelines: "B", SendBack: "none"}); !errors.Is(err, line.ErrRevisionConflict) {
		t.Fatal(err)
	}
	var n int
	mustScan(t, db, `SELECT COUNT(*) FROM stations_config_revisions WHERE station_id = ?`, []any{&n}, created.ID)
	var guidelines string
	mustScan(t, db, `SELECT guidelines FROM stations_station_configs WHERE station_id = ?`, []any{&guidelines}, created.ID)
	if n != 1 || guidelines != "A" {
		t.Fatalf("conflict rows %d guidelines %s", n, guidelines)
	}

	race, err := svc.Add(ctx, line.Create{Name: "Race", Artifact: "race"})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make([]error, 8)
	start := make(chan struct{})
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			_, errs[i] = svc.SaveConfig(ctx, race.ID, line.ConfigUpdate{Guidelines: fmt.Sprintf("g%d", i), SendBack: "any_earlier"})
		}(i)
	}
	close(start)
	wg.Wait()
	var ok, conflict int
	for _, err := range errs {
		switch {
		case err == nil:
			ok++
		case errors.Is(err, line.ErrRevisionConflict):
			conflict++
		default:
			t.Fatal(err)
		}
	}
	mustScan(t, db, `SELECT COUNT(*) FROM stations_config_revisions WHERE station_id = ?`, []any{&n}, race.ID)
	if ok != 1 || conflict != 7 || n != 1 {
		t.Fatalf("ok %d conflict %d rows %d %v", ok, conflict, n, errs)
	}

	bulk, err := svc.Add(ctx, line.Create{Name: "Bulk", Artifact: "bulk"})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 105; i++ {
		if _, err := svc.SaveConfig(ctx, bulk.ID, line.ConfigUpdate{Guidelines: fmt.Sprintf("g%d", i), SendBack: "any_earlier", Revision: i}); err != nil {
			t.Fatalf("save %d: %v", i, err)
		}
	}
	hist, err := svc.History(ctx, bulk.ID)
	if err != nil || len(hist) != 100 || hist[0].Number != 105 || hist[99].Number != 6 || hist[0].SavedBy != nil || len(hist[0].Changed) != 1 || hist[0].Changed[0] != "guidelines" {
		t.Fatalf("hist %d %v", len(hist), err)
	}
	old, err := svc.ConfigAt(ctx, bulk.ID, 1)
	if err != nil || old.Guidelines != "g0" || old.Revision != 1 || old.UpdatedAt == nil {
		t.Fatalf("old %+v %v", old, err)
	}
	if err := svc.Remove(ctx, bulk.ID); err != nil {
		t.Fatal(err)
	}
	mustScan(t, db, `SELECT COUNT(*) FROM stations_config_revisions WHERE station_id = ?`, []any{&n}, bulk.ID)
	if n != 105 {
		t.Fatalf("kept %d", n)
	}
	if _, err := svc.History(ctx, bulk.ID); !errors.Is(err, line.ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := svc.ConfigAt(ctx, bulk.ID, 1); !errors.Is(err, line.ErrNotFound) || errors.Is(err, line.ErrRevisionNotFound) {
		t.Fatal(err)
	}
}

func TestConfigRevisionMigrationBackfill(t *testing.T) {
	wipe(t)
	steps(t, 5)
	db := mustOpen(t)
	const id = "11111111-1111-4111-8111-111111111111"
	when := time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)
	mustExec(t, db, `INSERT INTO stations_stations (id, name, name_key, artifact, position, created_at) VALUES (?, 'Spec', 'spec', 'page', 1, ?)`, id, when)
	mustExec(t, db, `INSERT INTO stations_station_configs (station_id, guidelines, builder_instructions, inspector_enabled, inspector_instructions, inspector_blocks_approval, send_back, revision, updated_at) VALUES (?, 'keep', 'draft', 1, 'check', 0, 'previous_only', 4, ?)`, id, when)
	db.Close()

	steps(t, 1)
	db = mustOpen(t)
	var version, revision, enabled int
	mustScan(t, db, `SELECT version FROM stations_schema_migrations`, []any{&version})
	var guidelines, builder, sendBack, changed string
	var savedBy sql.NullString
	var savedAt time.Time
	mustScan(t, db, `SELECT guidelines, builder_instructions, inspector_enabled, send_back, revision, saved_by, saved_at, changed FROM stations_config_revisions WHERE station_id = ?`, []any{&guidelines, &builder, &enabled, &sendBack, &revision, &savedBy, &savedAt, &changed}, id)
	if version != 6 || guidelines != "keep" || builder != "draft" || enabled != 1 || sendBack != "previous_only" || revision != 4 || savedBy.Valid || changed != "" || !savedAt.Equal(when) {
		t.Fatalf("backfill version %d %s %s enabled %d %s rev %d by %v at %s changed %q", version, guidelines, builder, enabled, sendBack, revision, savedBy, savedAt, changed)
	}
	db.Close()

	steps(t, -1)
	db = mustOpen(t)
	t.Cleanup(func() { _ = db.Close() })
	var tables int
	mustScan(t, db, `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = DATABASE() AND table_name = 'stations_config_revisions'`, []any{&tables})
	mustScan(t, db, `SELECT version FROM stations_schema_migrations`, []any{&version})
	mustScan(t, db, `SELECT guidelines, revision FROM stations_station_configs WHERE station_id = ?`, []any{&guidelines, &revision}, id)
	if tables != 0 || version != 5 || guidelines != "keep" || revision != 4 {
		t.Fatalf("down tables %d version %d %s rev %d", tables, version, guidelines, revision)
	}
}

func wipColumn(t *testing.T, db *sql.DB, id string) sql.NullInt16 {
	t.Helper()
	var v sql.NullInt16
	if err := db.QueryRow(`SELECT wip_limit FROM stations_stations WHERE id = ?`, id).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func sp(s string) *string { return &s }

func TestExistingRowsSurviveSoftDeleteMigration(t *testing.T) {
	wipe(t)
	steps(t, 2)
	db := mustOpen(t)
	const id, extra = "11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222"
	created := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	mustExec(t, db, `INSERT INTO stations (id, name, name_key, artifact, position, created_at) VALUES (?, 'Spec', 'spec', 'Spec page', 1, ?)`, id, created)
	mustExec(t, db, `INSERT INTO station_configs (station_id, guidelines, builder_instructions, inspector_enabled, inspector_instructions, inspector_blocks_approval, send_back, revision, updated_at) VALUES (?, 'keep', '', 0, '', 0, 'any_earlier', 3, ?)`, id, created)
	db.Close()
	steps(t, 1)
	db = mustOpen(t)
	var name string
	var position, revision, n int
	var gotCreated time.Time
	var deleted sql.NullTime
	mustScan(t, db, `SELECT name, position, created_at, deleted_at FROM stations WHERE id = ?`, []any{&name, &position, &gotCreated, &deleted}, id)
	if name != "Spec" || position != 1 || deleted.Valid || !gotCreated.Equal(created) {
		t.Fatalf("up %s %d %v %v", name, position, gotCreated, deleted)
	}
	mustScan(t, db, `SELECT revision FROM station_configs WHERE station_id = ?`, []any{&revision}, id)
	if revision != 3 {
		t.Fatal(revision)
	}
	indexColumn(t, db, "stations_name_key", "active_name_key")
	indexColumn(t, db, "stations_position", "active_position")
	mustExec(t, db, `INSERT INTO stations (id, name, name_key, artifact, position, created_at, deleted_at) VALUES (?, 'Spec', 'spec', 'old', 1, ?, ?)`, extra, created, created)
	db.Close()
	steps(t, -1)
	db = mustOpen(t)
	t.Cleanup(func() { _ = db.Close() })
	mustScan(t, db, `SELECT name FROM stations WHERE id = ?`, []any{&name}, id)
	mustScan(t, db, `SELECT COUNT(*) FROM stations WHERE id = ?`, []any{&n}, extra)
	if name != "Spec" || n != 0 {
		t.Fatalf("down name %s extra %d", name, n)
	}
	mustScan(t, db, `SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = 'stations' AND column_name IN ('deleted_at', 'active_name_key', 'active_position')`, []any{&n})
	if n != 0 {
		t.Fatal(n)
	}
	indexColumn(t, db, "stations_name_key", "name_key")
	indexColumn(t, db, "stations_position", "position")
	mustScan(t, db, `SELECT revision FROM station_configs WHERE station_id = ?`, []any{&revision}, id)
	if revision != 3 {
		t.Fatal(revision)
	}
}

func newService(t *testing.T) *line.Service {
	t.Helper()
	db := reset(t)
	return line.New(NewMySQL(db))
}

func wantNames(t *testing.T, svc *line.Service, names ...string) {
	t.Helper()
	rows, err := svc.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != len(names) {
		t.Fatalf("len %d %+v", len(rows), rows)
	}
	for i, row := range rows {
		if row.Name != names[i] || row.Position != i+1 {
			t.Fatalf("row %d %+v want %s", i, row, names[i])
		}
	}
}

func indexColumn(t *testing.T, db *sql.DB, index, column string) {
	t.Helper()
	var n int
	err := db.QueryRow(`
		SELECT COUNT(*) FROM information_schema.statistics
		WHERE table_schema = DATABASE() AND table_name = 'stations' AND index_name = ? AND column_name = ?`, index, column).Scan(&n)
	if err != nil || n != 1 {
		t.Fatalf("index %s column %s count %d err %v", index, column, n, err)
	}
}

func wipe(t *testing.T) {
	t.Helper()
	db, err := Open(testDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, stmt := range []string{
		`DROP TABLE IF EXISTS stations_config_revisions`,
		`DROP TABLE IF EXISTS stations_station_configs`,
		`DROP TABLE IF EXISTS stations_stations`,
		`DROP TABLE IF EXISTS stations_agents`,
		`DROP TABLE IF EXISTS stations_agent_lock`,
		`DROP TABLE IF EXISTS stations_lines`,
		`DROP TABLE IF EXISTS stations_lines_lock`,
		`DROP TABLE IF EXISTS stations_line_lock`,
		// Left by tests that step down below 000004_prefix_tables.
		`DROP TABLE IF EXISTS station_configs`,
		`DROP TABLE IF EXISTS stations`,
		`DROP TABLE IF EXISTS line_lock`,
		`DROP TABLE IF EXISTS stations_schema_migrations`,
		`DROP PROCEDURE IF EXISTS stations_migrate_builder_to_agents`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
}

func mustOpen(t *testing.T) *sql.DB {
	t.Helper()
	db, err := Open(testDSN)
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func mustExec(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatal(err)
	}
}

func mustScan(t *testing.T, db *sql.DB, query string, dest []any, args ...any) {
	t.Helper()
	if err := db.QueryRow(query, args...).Scan(dest...); err != nil {
		t.Fatal(err)
	}
}

func steps(t *testing.T, n int) {
	t.Helper()
	cfg, err := gosql.ParseDSN(testDSN)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ParseTime, cfg.MultiStatements = true, true
	if cfg.Loc == nil {
		cfg.Loc = time.UTC
	}
	db, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	src, err := iofs.New(migrations, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	driver, err := migmysql.WithInstance(db, &migmysql.Config{MigrationsTable: migrationsTable})
	if err != nil {
		t.Fatal(err)
	}
	m, err := migrate.NewWithInstance("iofs", src, "mysql", driver)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err := m.Steps(n); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		t.Fatal(err)
	}
}

func reset(t *testing.T) *sql.DB {
	t.Helper()
	wipe(t)
	if err := Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	db, err := Open(testDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestStationWorkerMigrationUpDown(t *testing.T) {
	wipe(t)
	steps(t, 7)
	db := mustOpen(t)
	created := time.Date(2026, 12, 25, 8, 0, 0, 0, time.UTC)
	const id = "11111111-1111-4111-8111-111111111111"
	mustExec(t, db, `INSERT INTO stations_stations (id, name, name_key, artifact, position, created_at) VALUES (?, 'Spec', 'spec', 'page', 1, ?)`, id, created)
	db.Close()

	steps(t, 1)
	db = mustOpen(t)
	var dataType, nullable string
	mustScan(t, db, `SELECT DATA_TYPE, IS_NULLABLE FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = 'stations_stations' AND column_name = 'worker_id'`, []any{&dataType, &nullable})
	if dataType != "char" || nullable != "YES" {
		t.Fatalf("column %s nullable %s", dataType, nullable)
	}
	var worker sql.NullString
	mustScan(t, db, `SELECT worker_id FROM stations_stations WHERE id = ?`, []any{&worker}, id)
	if worker.Valid {
		t.Fatalf("existing %+v", worker)
	}
	var fk int
	mustScan(t, db, `SELECT COUNT(*) FROM information_schema.table_constraints WHERE table_schema = DATABASE() AND table_name = 'stations_stations' AND constraint_name = 'stations_stations_worker_fk' AND constraint_type = 'FOREIGN KEY'`, []any{&fk})
	if fk != 1 {
		t.Fatalf("fk %d", fk)
	}
	db.Close()

	if err := Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	db = mustOpen(t)
	svc := line.New(NewMySQL(db))
	rows, err := svc.List(context.Background())
	if err != nil || len(rows) != 1 || rows[0].Worker != nil || rows[0].Name != "Spec" {
		t.Fatalf("list %+v %v", rows, err)
	}
	db.Close()

	steps(t, -4)
	db = mustOpen(t)
	t.Cleanup(func() { _ = db.Close() })
	var column, stations int
	mustScan(t, db, `SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = 'stations_stations' AND column_name = 'worker_id'`, []any{&column})
	mustScan(t, db, `SELECT COUNT(*) FROM stations_stations`, []any{&stations})
	if column != 0 || stations != 1 {
		t.Fatalf("down column %d stations %d", column, stations)
	}
}

func TestMySQLStationWorkerAssignJoinAndRollback(t *testing.T) {
	db := reset(t)
	svc := line.New(NewMySQL(db))
	named := agents.New(NewAgents(db))
	ctx := context.Background()
	spec, err := svc.Add(ctx, line.Create{Name: "Spec", Artifact: "page"})
	if err != nil || spec.Worker != nil {
		t.Fatalf("spec %+v %v", spec, err)
	}
	review, err := svc.Add(ctx, line.Create{Name: "Review", Artifact: "notes", WipLimit: ptrLimit(3)})
	if err != nil {
		t.Fatal(err)
	}
	writer, err := named.Create(ctx, "Writer", "")
	if err != nil {
		t.Fatal(err)
	}
	reader, err := named.Create(ctx, "Reader", "")
	if err != nil {
		t.Fatal(err)
	}

	assigned, err := svc.Update(ctx, spec.ID, line.UpdateStation{HasWorkerID: true, WorkerID: sp(writer.ID)})
	if err != nil || assigned.Worker == nil || assigned.Worker.ID != writer.ID || assigned.Worker.Name != "Writer" {
		t.Fatalf("assign %+v %v", assigned, err)
	}
	shared, err := svc.Update(ctx, review.ID, line.UpdateStation{HasWorkerID: true, WorkerID: sp(writer.ID)})
	if err != nil || shared.Worker == nil || shared.Worker.ID != writer.ID {
		t.Fatalf("shared %+v %v", shared, err)
	}
	kept, err := svc.Update(ctx, spec.ID, line.UpdateStation{WipLimit: line.OptionalInt{Set: true, Value: ptrLimit(4)}})
	if err != nil || kept.Worker == nil || kept.Worker.ID != writer.ID || kept.WipLimit == nil || *kept.WipLimit != 4 {
		t.Fatalf("omit %+v %v", kept, err)
	}
	replaced, err := svc.Update(ctx, spec.ID, line.UpdateStation{HasWorkerID: true, WorkerID: sp(reader.ID)})
	if err != nil || replaced.Worker == nil || replaced.Worker.Name != "Reader" {
		t.Fatalf("replace %+v %v", replaced, err)
	}
	cleared, err := svc.Update(ctx, spec.ID, line.UpdateStation{HasWorkerID: true})
	if err != nil || cleared.Worker != nil {
		t.Fatalf("clear %+v %v", cleared, err)
	}
	if _, err := svc.Update(ctx, spec.ID, line.UpdateStation{HasWorkerID: true, WorkerID: sp(writer.ID)}); err != nil {
		t.Fatal(err)
	}
	if _, err := named.Update(ctx, writer.ID, agents.Patch{Revision: 1, HasName: true, Name: sp("Lead writer")}); err != nil {
		t.Fatal(err)
	}
	rows, err := svc.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if rows[0].Worker == nil || rows[0].Worker.Name != "Lead writer" || rows[1].Worker == nil || rows[1].Worker.Name != "Lead writer" {
		t.Fatalf("join %+v", rows)
	}

	unknown := "00000000-0000-4000-8000-000000000000"
	if _, err := svc.Update(ctx, spec.ID, line.UpdateStation{Name: sp("Nope"), HasWorkerID: true, WorkerID: sp(unknown)}); !errors.Is(err, line.ErrInvalid) {
		t.Fatalf("unknown %v", err)
	}
	if _, err := svc.Update(ctx, spec.ID, line.UpdateStation{Name: sp("Nope"), HasWorkerID: true, WorkerID: sp("not-a-uuid")}); !errors.Is(err, line.ErrInvalid) {
		t.Fatalf("malformed %v", err)
	}
	rows, err = svc.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if rows[0].Name != "Spec" || rows[0].WipLimit == nil || *rows[0].WipLimit != 4 || rows[0].Worker == nil || rows[0].Worker.ID != writer.ID {
		t.Fatalf("rollback %+v", rows[0])
	}

	_, err = db.Exec(`UPDATE stations_stations SET worker_id = ? WHERE id = ?`, unknown, spec.ID)
	if err == nil {
		t.Fatal("fk accepted unknown worker")
	}

	if err := svc.Remove(ctx, review.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Update(ctx, review.ID, line.UpdateStation{HasWorkerID: true}); !errors.Is(err, line.ErrNotFound) {
		t.Fatal(err)
	}
}

func ptrLimit(n int) *int { return &n }
