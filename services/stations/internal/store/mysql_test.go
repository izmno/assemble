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

	"github.com/testcontainers/testcontainers-go/modules/mysql"

	"github.com/Izmno/assemble/services/stations/internal/line" // pragma: allowlist secret
)

var testDSN string

func TestMain(m *testing.M) {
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
			'stations_stations', 'stations_line_lock', 'stations_station_configs')`).Scan(&tables); err != nil {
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

func newService(t *testing.T) *line.Service {
	t.Helper()
	db := reset(t)
	return line.New(NewMySQL(db))
}

func reset(t *testing.T) *sql.DB {
	t.Helper()
	db, err := Open(testDSN)
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`DROP TABLE IF EXISTS stations_station_configs`,
		`DROP TABLE IF EXISTS stations_stations`,
		`DROP TABLE IF EXISTS stations_line_lock`,
		`DROP TABLE IF EXISTS stations_schema_migrations`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			_ = db.Close()
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	db, err = Open(testDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}
