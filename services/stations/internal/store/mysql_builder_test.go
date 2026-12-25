package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/stations/internal/agents" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/stations/internal/line"   // pragma: allowlist secret
)

func TestBuilderMigrationCopiesActiveStations(t *testing.T) {
	wipe(t)
	steps(t, 8)
	db := mustOpen(t)
	when := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	ids := []string{
		"11111111-1111-4111-8111-111111111111",
		"22222222-2222-4222-8222-222222222222",
		"33333333-3333-4333-8333-333333333333",
		"44444444-4444-4444-8444-444444444444",
		"55555555-5555-4555-8555-555555555555",
	}
	mustExec(t, db, `INSERT INTO stations_agents (id, name, name_key, instructions, revision, updated_at) VALUES (?, 'Spec worker', 'spec worker', 'kept', 1, ?)`, ids[4], when)
	mustExec(t, db, `INSERT INTO stations_stations (id, name, name_key, artifact, position, created_at) VALUES (?, 'Spec', 'spec', 'page', 1, ?)`, ids[0], when)
	mustExec(t, db, `INSERT INTO stations_stations (id, name, name_key, artifact, position, created_at) VALUES (?, 'Empty', 'empty', 'none', 2, ?)`, ids[1], when)
	mustExec(t, db, `INSERT INTO stations_stations (id, name, name_key, artifact, position, created_at, worker_id) VALUES (?, 'Assigned', 'assigned', 'job', 3, ?, ?)`, ids[2], when, ids[4])
	mustExec(t, db, `INSERT INTO stations_stations (id, name, name_key, artifact, position, created_at, deleted_at) VALUES (?, 'Gone', 'gone', 'old', 1, ?, ?)`, ids[3], when, when)
	mustExec(t, db, `INSERT INTO stations_station_configs (station_id, guidelines, builder_instructions, inspector_enabled, inspector_instructions, inspector_blocks_approval, send_back, revision, updated_at) VALUES (?, 'g', 'Draft the spec', 0, '', 0, 'none', 2, ?)`, ids[0], when)
	mustExec(t, db, `INSERT INTO stations_station_configs (station_id, guidelines, builder_instructions, inspector_enabled, inspector_instructions, inspector_blocks_approval, send_back, revision, updated_at) VALUES (?, '', '', 0, '', 0, 'any_earlier', 1, ?)`, ids[1], when)
	mustExec(t, db, `INSERT INTO stations_station_configs (station_id, guidelines, builder_instructions, inspector_enabled, inspector_instructions, inspector_blocks_approval, send_back, revision, updated_at) VALUES (?, '', 'Assigned text', 0, '', 0, 'any_earlier', 1, ?)`, ids[2], when)
	mustExec(t, db, `INSERT INTO stations_station_configs (station_id, guidelines, builder_instructions, inspector_enabled, inspector_instructions, inspector_blocks_approval, send_back, revision, updated_at) VALUES (?, '', 'Deleted text', 0, '', 0, 'any_earlier', 1, ?)`, ids[3], when)
	mustExec(t, db, `INSERT INTO stations_config_revisions (station_id, revision, guidelines, builder_instructions, inspector_enabled, inspector_instructions, inspector_blocks_approval, send_back, saved_by, saved_at, changed) VALUES (?, 2, 'g', 'Draft the spec', 0, '', 0, 'none', NULL, ?, 'builder')`, ids[0], when)
	db.Close()

	steps(t, 1)
	db = mustOpen(t)
	t.Cleanup(func() { _ = db.Close() })

	var worker sql.NullString
	mustScan(t, db, `SELECT worker_id FROM stations_stations WHERE id = ?`, []any{&worker}, ids[0])
	if !worker.Valid {
		t.Fatal("spec worker missing")
	}
	var name, instructions string
	var revision int
	var updated time.Time
	mustScan(t, db, `SELECT name, instructions, revision, updated_at FROM stations_agents WHERE id = ?`, []any{&name, &instructions, &revision, &updated}, worker.String)
	if name != "Spec worker 2" || instructions != "Draft the spec" || revision != 1 || !updated.Equal(when) {
		t.Fatalf("migrated %s %q rev %d at %s", name, instructions, revision, updated)
	}

	mustScan(t, db, `SELECT worker_id FROM stations_stations WHERE id = ?`, []any{&worker}, ids[1])
	if worker.Valid {
		t.Fatalf("empty assigned %+v", worker)
	}
	mustScan(t, db, `SELECT worker_id FROM stations_stations WHERE id = ?`, []any{&worker}, ids[2])
	if !worker.Valid || worker.String != ids[4] {
		t.Fatalf("assigned changed %+v", worker)
	}
	mustScan(t, db, `SELECT worker_id FROM stations_stations WHERE id = ?`, []any{&worker}, ids[3])
	if worker.Valid {
		t.Fatalf("deleted migrated %+v", worker)
	}
	var agentsN, history int
	mustScan(t, db, `SELECT COUNT(*) FROM stations_agents`, []any{&agentsN})
	mustScan(t, db, `SELECT COUNT(*) FROM stations_config_revisions WHERE station_id = ? AND builder_instructions = 'Draft the spec'`, []any{&history}, ids[0])
	if agentsN != 2 || history != 1 {
		t.Fatalf("agents %d history %d", agentsN, history)
	}

	svc := line.New(NewMySQL(db))
	cfg, err := svc.Config(context.Background(), ids[0])
	if err != nil || cfg.Builder.Instructions != "Draft the spec" || cfg.Guidelines != "g" || cfg.Revision != 2 {
		t.Fatalf("config %+v %v", cfg, err)
	}
	snap, err := svc.ConfigAt(context.Background(), ids[0], 2)
	if err != nil || snap.Builder.Instructions != "Draft the spec" {
		t.Fatalf("snapshot %+v %v", snap, err)
	}
	empty, err := svc.Config(context.Background(), ids[1])
	if err != nil || empty.Builder.Instructions != "" {
		t.Fatalf("empty %+v %v", empty, err)
	}

	steps(t, -1)
	db2 := mustOpen(t)
	t.Cleanup(func() { _ = db2.Close() })
	mustScan(t, db2, `SELECT COUNT(*) FROM stations_agents`, []any{&agentsN})
	mustScan(t, db2, `SELECT worker_id FROM stations_stations WHERE id = ?`, []any{&worker}, ids[0])
	if agentsN != 2 || !worker.Valid {
		t.Fatalf("down agents %d worker %+v", agentsN, worker)
	}
}

func TestMySQLBuilderReadsWorkerAndLegacyColumn(t *testing.T) {
	db := reset(t)
	svc := line.New(NewMySQL(db))
	named := agents.New(NewAgents(db))
	ctx := context.Background()
	spec, err := svc.Add(ctx, line.Create{Name: "Spec", Artifact: "page"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SaveConfig(ctx, spec.ID, line.ConfigUpdate{Guidelines: "keep", Builder: line.Builder{Instructions: "Text A"}, SendBack: "none"}); err != nil {
		t.Fatal(err)
	}
	writer, err := named.Create(ctx, "Writer", "Text B")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE stations_station_configs SET builder_instructions = 'Text A' WHERE station_id = ?`, spec.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Update(ctx, spec.ID, line.UpdateStation{HasWorkerID: true, WorkerID: sp(writer.ID)}); err != nil {
		t.Fatal(err)
	}
	got, err := svc.Config(ctx, spec.ID)
	if err != nil || got.Builder.Instructions != "Text B" {
		t.Fatalf("got %+v %v", got, err)
	}
	if _, err := svc.Update(ctx, spec.ID, line.UpdateStation{HasWorkerID: true}); err != nil {
		t.Fatal(err)
	}
	got, err = svc.Config(ctx, spec.ID)
	if err != nil || got.Builder.Instructions != "" {
		t.Fatalf("cleared %+v %v", got, err)
	}
	hist, err := svc.ConfigAt(ctx, spec.ID, 1)
	if err != nil || hist.Builder.Instructions != "Text A" {
		t.Fatalf("history %+v %v", hist, err)
	}
}

func TestMySQLBuilderSaveUpdatesSharedWorker(t *testing.T) {
	db := reset(t)
	svc := line.New(NewMySQL(db))
	named := agents.New(NewAgents(db))
	ctx := context.Background()
	spec, err := svc.Add(ctx, line.Create{Name: "Spec", Artifact: "page"})
	if err != nil {
		t.Fatal(err)
	}
	review, err := svc.Add(ctx, line.Create{Name: "Review", Artifact: "notes"})
	if err != nil {
		t.Fatal(err)
	}
	writer, err := named.Create(ctx, "Writer", "old")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Update(ctx, spec.ID, line.UpdateStation{HasWorkerID: true, WorkerID: sp(writer.ID)}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Update(ctx, review.ID, line.UpdateStation{HasWorkerID: true, WorkerID: sp(writer.ID)}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SaveConfig(ctx, spec.ID, line.ConfigUpdate{Builder: line.Builder{Instructions: "new"}, SendBack: "any_earlier", Revision: 1}); err != nil {
		t.Fatal(err)
	}
	got, err := named.List(ctx)
	if err != nil || len(got) != 1 || got[0].Instructions != "new" || got[0].Revision != 2 {
		t.Fatalf("worker %+v %v", got, err)
	}
	other, err := svc.Config(ctx, review.ID)
	if err != nil || other.Builder.Instructions != "new" {
		t.Fatalf("shared %+v %v", other, err)
	}
	if _, err := svc.SaveConfig(ctx, spec.ID, line.ConfigUpdate{Guidelines: "g", Builder: line.Builder{Instructions: "new"}, SendBack: "any_earlier", Revision: 2}); err != nil {
		t.Fatal(err)
	}
	got, err = named.List(ctx)
	if err != nil || got[0].Revision != 2 {
		t.Fatalf("revision %+v %v", got, err)
	}
	cfg, err := svc.Config(ctx, spec.ID)
	if err != nil || cfg.Revision != 3 || cfg.Guidelines != "g" {
		t.Fatalf("station %+v %v", cfg, err)
	}
}

func TestMySQLBuilderCreatesWorkerAndLimit(t *testing.T) {
	db := reset(t)
	svc := line.New(NewMySQL(db))
	named := agents.New(NewAgents(db))
	ctx := context.Background()
	spec, err := svc.Add(ctx, line.Create{Name: "Spec", Artifact: "page"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SaveConfig(ctx, spec.ID, line.ConfigUpdate{SendBack: "none"}); err != nil {
		t.Fatal(err)
	}
	rows, err := svc.List(ctx)
	if err != nil || rows[0].Worker != nil {
		t.Fatalf("empty %+v %v", rows, err)
	}
	if _, err := named.Create(ctx, "Spec worker", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SaveConfig(ctx, spec.ID, line.ConfigUpdate{Builder: line.Builder{Instructions: "draft"}, SendBack: "none", Revision: 1}); err != nil {
		t.Fatal(err)
	}
	rows, err = svc.List(ctx)
	if err != nil || rows[0].Worker == nil || rows[0].Worker.Name != "Spec worker 2" {
		t.Fatalf("collision %+v %v", rows, err)
	}

	full, err := svc.Add(ctx, line.Create{Name: "Full", Artifact: "full"})
	if err != nil {
		t.Fatal(err)
	}
	list, err := named.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for i := len(list); i < agents.MaxAgents; i++ {
		if _, err := named.Create(ctx, fmt.Sprintf("N%03d", i), ""); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := svc.SaveConfig(ctx, full.ID, line.ConfigUpdate{Guidelines: "keep", Builder: line.Builder{Instructions: "nope"}, SendBack: "none"}); !errors.Is(err, line.ErrInvalid) {
		t.Fatalf("limit %v", err)
	}
	cfg, err := svc.Config(ctx, full.ID)
	if err != nil || cfg.Revision != 0 || cfg.Guidelines != "" || cfg.Builder.Instructions != "" {
		t.Fatalf("rolled %+v %v", cfg, err)
	}
	rows, err = svc.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.ID == full.ID && row.Worker != nil {
			t.Fatalf("assigned %+v", row)
		}
	}
}
