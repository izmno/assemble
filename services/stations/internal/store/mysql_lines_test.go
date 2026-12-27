package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Izmno/assemble/services/stations/internal/agents" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/stations/internal/line"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/stations/internal/lines"  // pragma: allowlist secret
)

func TestLinesMigrationCreatesMainLineAndKeepsStations(t *testing.T) {
	wipe(t)
	steps(t, 9)
	db := mustOpen(t)
	when := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	ids := []string{
		"11111111-1111-4111-8111-111111111111",
		"22222222-2222-4222-8222-222222222222",
		"33333333-3333-4333-8333-333333333333",
	}
	mustExec(t, db, `INSERT INTO stations_stations (id, name, name_key, artifact, position, created_at, wip_limit) VALUES (?, 'Input', 'input', 'entry', 1, ?, 3)`, ids[0], when)
	mustExec(t, db, `INSERT INTO stations_stations (id, name, name_key, artifact, position, created_at) VALUES (?, 'Spec', 'spec', 'page', 2, ?)`, ids[1], when)
	mustExec(t, db, `INSERT INTO stations_stations (id, name, name_key, artifact, position, created_at, deleted_at) VALUES (?, 'Gone', 'gone', 'old', 1, ?, ?)`, ids[2], when, when)
	mustExec(t, db, `INSERT INTO stations_station_configs (station_id, guidelines, builder_instructions, inspector_enabled, inspector_instructions, inspector_blocks_approval, send_back, revision, updated_at) VALUES (?, 'keep', '', 0, '', 0, 'none', 2, ?)`, ids[0], when)
	mustExec(t, db, `INSERT INTO stations_config_revisions (station_id, revision, guidelines, builder_instructions, inspector_enabled, inspector_instructions, inspector_blocks_approval, send_back, saved_by, saved_at, changed) VALUES (?, 2, 'keep', '', 0, '', 0, 'none', NULL, ?, 'guidelines')`, ids[0], when)
	db.Close()

	steps(t, 1)
	db = mustOpen(t)
	t.Cleanup(func() { _ = db.Close() })

	var version int
	mustScan(t, db, `SELECT version FROM stations_schema_migrations`, []any{&version})
	if version != 10 {
		t.Fatalf("version %d", version)
	}
	var id, name string
	var first int
	var created time.Time
	mustScan(t, db, `SELECT id, name, is_first, created_at FROM stations_lines`, []any{&id, &name, &first, &created})
	if id != lines.FirstID || name != lines.FirstName || first != 1 || created.IsZero() {
		t.Fatalf("main %s %s first %d at %s", id, name, first, created)
	}
	var n int
	mustScan(t, db, `SELECT COUNT(*) FROM stations_lines`, []any{&n})
	if n != 1 {
		t.Fatalf("lines %d", n)
	}

	for _, stationID := range ids {
		var lineID, gotName, artifact string
		var position int
		var gotCreated time.Time
		var wip sql.NullInt16
		var deleted sql.NullTime
		mustScan(t, db, `SELECT line_id, name, artifact, position, created_at, wip_limit, deleted_at FROM stations_stations WHERE id = ?`,
			[]any{&lineID, &gotName, &artifact, &position, &gotCreated, &wip, &deleted}, stationID)
		if lineID != lines.FirstID || !gotCreated.Equal(when) {
			t.Fatalf("station %s line %s created %s", stationID, lineID, gotCreated)
		}
		switch stationID {
		case ids[0]:
			if gotName != "Input" || artifact != "entry" || position != 1 || !wip.Valid || wip.Int16 != 3 || deleted.Valid {
				t.Fatalf("input %s %s %d %+v %+v", gotName, artifact, position, wip, deleted)
			}
		case ids[1]:
			if gotName != "Spec" || artifact != "page" || position != 2 || wip.Valid || deleted.Valid {
				t.Fatalf("spec %s %s %d %+v %+v", gotName, artifact, position, wip, deleted)
			}
		case ids[2]:
			if gotName != "Gone" || !deleted.Valid {
				t.Fatalf("gone %s %+v", gotName, deleted)
			}
		}
	}
	var guidelines string
	var revision int
	mustScan(t, db, `SELECT guidelines, revision FROM stations_station_configs WHERE station_id = ?`, []any{&guidelines, &revision}, ids[0])
	if guidelines != "keep" || revision != 2 {
		t.Fatalf("config %s %d", guidelines, revision)
	}
	mustScan(t, db, `SELECT COUNT(*) FROM stations_config_revisions WHERE station_id = ?`, []any{&n}, ids[0])
	if n != 1 {
		t.Fatalf("history %d", n)
	}

	svc := line.New(NewMySQL(db))
	rows, err := svc.List(context.Background())
	if err != nil || len(rows) != 2 || rows[0].ID != ids[0] || rows[1].ID != ids[1] || rows[0].Position != 1 || rows[1].Position != 2 {
		t.Fatalf("list %+v %v", rows, err)
	}
	if rows[0].WipLimit == nil || *rows[0].WipLimit != 3 {
		t.Fatalf("wip %+v", rows[0])
	}
	cfg, err := svc.Config(context.Background(), ids[0])
	if err != nil || cfg.Guidelines != "keep" || cfg.Revision != 2 {
		t.Fatalf("svc config %+v %v", cfg, err)
	}

	listed, err := lines.New(NewLines(db)).List(context.Background())
	if err != nil || len(listed) != 1 || listed[0].ID != lines.FirstID || listed[0].Name != lines.FirstName {
		t.Fatalf("lines %+v %v", listed, err)
	}

	steps(t, -1)
	db2 := mustOpen(t)
	t.Cleanup(func() { _ = db2.Close() })
	mustScan(t, db2, `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = DATABASE() AND table_name IN ('stations_lines', 'stations_lines_lock')`, []any{&n})
	if n != 0 {
		t.Fatalf("down tables %d", n)
	}
	mustScan(t, db2, `SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = 'stations_stations' AND column_name = 'line_id'`, []any{&n})
	if n != 0 {
		t.Fatal("line_id left")
	}
	var kept string
	mustScan(t, db2, `SELECT name FROM stations_stations WHERE id = ?`, []any{&kept}, ids[0])
	if kept != "Input" {
		t.Fatalf("down name %s", kept)
	}
}

func TestMySQLLinesInsertListAndDuplicate(t *testing.T) {
	db := reset(t)
	svc := lines.New(NewLines(db))
	ctx := context.Background()
	now := time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)
	svc.SetClock(func() time.Time { return now })
	name := strings.Repeat("ü", lines.MaxName)
	got, err := svc.Create(ctx, "  "+name+"  ")
	if err != nil {
		t.Fatal(err)
	}
	if utf8.RuneCountInString(got.Name) != lines.MaxName || got.ID == lines.FirstID {
		t.Fatalf("got %+v", got)
	}
	svc.SetClock(func() time.Time { return now.Add(time.Second) })
	if _, err := svc.Create(ctx, "zebra"); err != nil {
		t.Fatal(err)
	}
	svc.SetClock(func() time.Time { return now.Add(2 * time.Second) })
	if _, err := svc.Create(ctx, "Alpha"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(ctx, "  ALPHA "); !errors.Is(err, lines.ErrNameTaken) {
		t.Fatalf("dup %v", err)
	}
	list, err := svc.List(ctx)
	if err != nil || len(list) != 4 {
		t.Fatalf("list %+v %v", list, err)
	}
	if list[0].ID != lines.FirstID || list[0].Name != lines.FirstName || list[1].Name != name || list[2].Name != "zebra" || list[3].Name != "Alpha" {
		t.Fatalf("order %+v", list)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(testDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	again, err := lines.New(NewLines(reopened)).List(ctx)
	if err != nil || len(again) != 4 || again[1].Name != name || !again[1].CreatedAt.Equal(now) {
		t.Fatalf("reopened %+v %v", again, err)
	}
}

func TestMySQLLinesFirstAfterRenameAndNewLineHasNoStations(t *testing.T) {
	db := reset(t)
	stations := line.New(NewMySQL(db))
	named := lines.New(NewLines(db))
	ctx := context.Background()
	input, err := stations.Add(ctx, line.Create{Name: "Input", Artifact: "entry"})
	if err != nil {
		t.Fatal(err)
	}
	spec, err := stations.Add(ctx, line.Create{Name: "Spec", Artifact: "page"})
	if err != nil {
		t.Fatal(err)
	}
	created, err := named.Create(ctx, "Discovery")
	if err != nil {
		t.Fatal(err)
	}
	var onNew int
	mustScan(t, db, `SELECT COUNT(*) FROM stations_stations WHERE line_id = ?`, []any{&onNew}, created.ID)
	if onNew != 0 {
		t.Fatalf("new line stations %d", onNew)
	}
	rows, err := stations.List(ctx)
	if err != nil || len(rows) != 2 || rows[0].ID != input.ID || rows[1].ID != spec.ID {
		t.Fatalf("stations %+v %v", rows, err)
	}
	var onFirst int
	mustScan(t, db, `SELECT COUNT(*) FROM stations_stations WHERE line_id = ? AND deleted_at IS NULL`, []any{&onFirst}, lines.FirstID)
	if onFirst != 2 {
		t.Fatalf("first line stations %d", onFirst)
	}

	if _, err := db.Exec(`UPDATE stations_lines SET name = 'Renamed', name_key = 'renamed' WHERE id = ?`, lines.FirstID); err != nil {
		t.Fatal(err)
	}
	if _, err := named.Create(ctx, "Later"); err != nil {
		t.Fatal(err)
	}
	list, err := named.List(ctx)
	if err != nil || len(list) != 3 || list[0].ID != lines.FirstID || list[0].Name != "Renamed" || list[1].Name != "Discovery" || list[2].Name != "Later" {
		t.Fatalf("order %+v %v", list, err)
	}
}

func TestMySQLLinesLimitAndConcurrentCreates(t *testing.T) {
	db := reset(t)
	svc := lines.New(NewLines(db))
	ctx := context.Background()
	var wg sync.WaitGroup
	errs := make([]error, 2)
	start := make(chan struct{})
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			_, errs[i] = svc.Create(ctx, "SameName")
		}(i)
	}
	close(start)
	wg.Wait()
	var created, taken int
	for _, err := range errs {
		switch {
		case err == nil:
			created++
		case errors.Is(err, lines.ErrNameTaken):
			taken++
		default:
			t.Fatalf("err %v", err)
		}
	}
	if created != 1 || taken != 1 {
		t.Fatalf("created %d taken %d %v", created, taken, errs)
	}

	for i := 2; i < lines.MaxLines-1; i++ {
		if _, err := svc.Create(ctx, fmt.Sprintf("N%02d", i)); err != nil {
			t.Fatal(err)
		}
	}
	list, err := svc.List(ctx)
	if err != nil || len(list) != lines.MaxLines-1 {
		t.Fatalf("filled %d %v", len(list), err)
	}
	errs = make([]error, 2)
	start = make(chan struct{})
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			_, errs[i] = svc.Create(ctx, fmt.Sprintf("Race%d", i))
		}(i)
	}
	close(start)
	wg.Wait()
	var ok, limit int
	for _, err := range errs {
		var invalid *lines.Invalid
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
		t.Fatalf("ok %d limit %d %v", ok, limit, errs)
	}
	_, err = svc.Create(ctx, "SameName")
	var invalid *lines.Invalid
	if !errors.As(err, &invalid) {
		t.Fatalf("limit before taken: %v", err)
	}
	list, err = svc.List(ctx)
	if err != nil || len(list) != lines.MaxLines {
		t.Fatalf("len %d %v", len(list), err)
	}
}

func TestMySQLLinesLeaveStationAndAgentCallsUnchanged(t *testing.T) {
	db := reset(t)
	stations := line.New(NewMySQL(db))
	named := agents.New(NewAgents(db))
	listed := lines.New(NewLines(db))
	ctx := context.Background()
	created, err := stations.Add(ctx, line.Create{Name: "Input", Artifact: "entry"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := listed.Create(ctx, "Discovery"); err != nil {
		t.Fatal(err)
	}
	if _, err := stations.Add(ctx, line.Create{Name: "Spec", Artifact: "page"}); err != nil {
		t.Fatal(err)
	}
	if _, err := stations.Update(ctx, created.ID, line.UpdateStation{Name: sp("Inbox")}); err != nil {
		t.Fatal(err)
	}
	if _, err := named.Create(ctx, "Writer", "draft"); err != nil {
		t.Fatal(err)
	}
	rows, err := stations.List(ctx)
	if err != nil || len(rows) != 2 || rows[0].Name != "Inbox" || rows[1].Name != "Spec" {
		t.Fatalf("stations %+v %v", rows, err)
	}
	agentsList, err := named.List(ctx)
	if err != nil || len(agentsList) != 1 || agentsList[0].Name != "Writer" {
		t.Fatalf("agents %+v %v", agentsList, err)
	}
}

func TestMySQLLinesRenameKeepsIdentityOrderAndStations(t *testing.T) {
	db := reset(t)
	stations := line.New(NewMySQL(db))
	named := lines.New(NewLines(db))
	ctx := context.Background()
	input, err := stations.Add(ctx, line.Create{Name: "Input", Artifact: "entry"})
	if err != nil {
		t.Fatal(err)
	}
	spec, err := stations.Add(ctx, line.Create{Name: "Spec", Artifact: "page"})
	if err != nil {
		t.Fatal(err)
	}
	created, err := named.Create(ctx, "Discovery")
	if err != nil {
		t.Fatal(err)
	}
	got, err := named.Update(ctx, created.ID, lines.Patch{HasName: true, Name: sp("  Delivery  ")})
	if err != nil || got.ID != created.ID || got.Name != "Delivery" || !got.CreatedAt.Equal(created.CreatedAt) {
		t.Fatalf("renamed %+v %v", got, err)
	}
	cased, err := named.Update(ctx, created.ID, lines.Patch{HasName: true, Name: sp("DELIVERY")})
	if err != nil || cased.Name != "DELIVERY" {
		t.Fatalf("case %+v %v", cased, err)
	}
	empty, err := named.Update(ctx, created.ID, lines.Patch{})
	if err != nil || empty.Name != "DELIVERY" || empty.ID != created.ID {
		t.Fatalf("empty %+v %v", empty, err)
	}
	first, err := named.Update(ctx, lines.FirstID, lines.Patch{HasName: true, Name: sp("Primary")})
	if err != nil || first.ID != lines.FirstID || first.Name != "Primary" || !first.First {
		t.Fatalf("first %+v %v", first, err)
	}
	if _, err := named.Update(ctx, created.ID, lines.Patch{HasName: true, Name: sp("PRIMARY")}); !errors.Is(err, lines.ErrNameTaken) {
		t.Fatalf("taken %v", err)
	}
	if _, err := named.Update(ctx, created.ID, lines.Patch{HasName: true, Name: sp("   ")}); !errors.Is(err, lines.ErrInvalid) {
		t.Fatalf("invalid %v", err)
	}
	if _, err := named.Update(ctx, "00000000-0000-4000-8000-000000000000", lines.Patch{}); !errors.Is(err, lines.ErrNotFound) {
		t.Fatalf("unknown %v", err)
	}
	if _, err := named.Update(ctx, "missing", lines.Patch{HasName: true, Name: sp("Nope")}); !errors.Is(err, lines.ErrInvalid) {
		t.Fatalf("malformed %v", err)
	}

	list, err := named.List(ctx)
	if err != nil || len(list) != 2 || list[0].ID != lines.FirstID || list[0].Name != "Primary" || list[1].Name != "DELIVERY" {
		t.Fatalf("list %+v %v", list, err)
	}
	rows, err := stations.List(ctx)
	if err != nil || len(rows) != 2 || rows[0].ID != input.ID || rows[1].ID != spec.ID {
		t.Fatalf("stations %+v %v", rows, err)
	}
	var onFirst int
	mustScan(t, db, `SELECT COUNT(*) FROM stations_stations WHERE line_id = ? AND deleted_at IS NULL`, []any{&onFirst}, lines.FirstID)
	if onFirst != 2 {
		t.Fatalf("first line stations %d", onFirst)
	}
	var nameKey string
	mustScan(t, db, `SELECT name_key FROM stations_lines WHERE id = ?`, []any{&nameKey}, created.ID)
	if nameKey != "delivery" {
		t.Fatalf("name_key %s", nameKey)
	}

	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(testDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	again, err := lines.New(NewLines(reopened)).List(ctx)
	if err != nil || len(again) != 2 || again[0].Name != "Primary" || again[1].Name != "DELIVERY" {
		t.Fatalf("reopened %+v %v", again, err)
	}
}

func TestMySQLLinesConcurrentRenames(t *testing.T) {
	db := reset(t)
	svc := lines.New(NewLines(db))
	ctx := context.Background()
	created, err := svc.Create(ctx, "Discovery")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make([]error, 2)
	names := []string{"Alpha", "Beta"}
	start := make(chan struct{})
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			_, errs[i] = svc.Update(ctx, created.ID, lines.Patch{HasName: true, Name: &names[i]})
		}(i)
	}
	close(start)
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatalf("err %v", err)
		}
	}
	list, err := svc.List(ctx)
	if err != nil || len(list) != 2 || (list[1].Name != "Alpha" && list[1].Name != "Beta") {
		t.Fatalf("stored %+v %v", list, err)
	}

	other, err := svc.Create(ctx, "Delivery")
	if err != nil {
		t.Fatal(err)
	}
	errs = make([]error, 2)
	ids := []string{created.ID, other.ID}
	start = make(chan struct{})
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			_, errs[i] = svc.Update(ctx, ids[i], lines.Patch{HasName: true, Name: sp("Same")})
		}(i)
	}
	close(start)
	wg.Wait()
	var ok, taken int
	for _, err := range errs {
		switch {
		case err == nil:
			ok++
		case errors.Is(err, lines.ErrNameTaken):
			taken++
		default:
			t.Fatalf("err %v", err)
		}
	}
	if ok != 1 || taken != 1 {
		t.Fatalf("ok %d taken %d %v", ok, taken, errs)
	}
}
