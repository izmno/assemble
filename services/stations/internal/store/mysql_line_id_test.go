package store

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/stations/internal/line"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/stations/internal/lines" // pragma: allowlist secret
)

func TestMySQLStationsReportFirstLineID(t *testing.T) {
	db := reset(t)
	svc := line.New(NewMySQL(db))
	named := lines.New(NewLines(db))
	ctx := context.Background()
	if _, err := named.Create(ctx, "Discovery"); err != nil {
		t.Fatal(err)
	}
	created, err := svc.Add(ctx, line.Create{Name: "QA", Artifact: "Report"})
	if err != nil {
		t.Fatal(err)
	}
	if created.LineID != lines.FirstID {
		t.Fatalf("created %+v", created)
	}
	rows, err := svc.List(ctx)
	if err != nil || len(rows) != 1 || rows[0].ID != created.ID || rows[0].LineID != lines.FirstID {
		t.Fatalf("list %+v %v", rows, err)
	}
	name := "Proposal"
	updated, err := svc.Update(ctx, created.ID, line.UpdateStation{Name: &name})
	if err != nil || updated.LineID != lines.FirstID || updated.Name != "Proposal" {
		t.Fatalf("updated %+v %v", updated, err)
	}
	var stored string
	mustScan(t, db, `SELECT line_id FROM stations_stations WHERE id = ?`, []any{&stored}, created.ID)
	if stored != lines.FirstID {
		t.Fatalf("stored %s", stored)
	}
}

func TestMySQLRemovedStationKeepsFirstLineID(t *testing.T) {
	db := reset(t)
	svc := line.New(NewMySQL(db))
	ctx := context.Background()
	kept, err := svc.Add(ctx, line.Create{Name: "Input", Artifact: "entry"})
	if err != nil {
		t.Fatal(err)
	}
	gone, err := svc.Add(ctx, line.Create{Name: "Gone", Artifact: "old"})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Remove(ctx, gone.ID); err != nil {
		t.Fatal(err)
	}
	var lineID string
	var deleted sql.NullTime
	mustScan(t, db, `SELECT line_id, deleted_at FROM stations_stations WHERE id = ?`, []any{&lineID, &deleted}, gone.ID)
	if lineID != lines.FirstID || !deleted.Valid {
		t.Fatalf("removed line %s deleted %+v", lineID, deleted)
	}
	rows, err := svc.List(ctx)
	if err != nil || len(rows) != 1 || rows[0].ID != kept.ID || rows[0].LineID != lines.FirstID {
		t.Fatalf("list %+v %v", rows, err)
	}
}

func TestMySQLPreviouslyRemovedStationKeepsFirstLineID(t *testing.T) {
	wipe(t)
	steps(t, 9)
	db := mustOpen(t)
	when := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	gone := "44444444-4444-4444-8444-444444444444"
	kept := "55555555-5555-4555-8555-555555555555"
	mustExec(t, db, `INSERT INTO stations_stations (id, name, name_key, artifact, position, created_at) VALUES (?, 'Input', 'input', 'entry', 1, ?)`, kept, when)
	mustExec(t, db, `INSERT INTO stations_stations (id, name, name_key, artifact, position, created_at, deleted_at) VALUES (?, 'Gone', 'gone', 'old', 1, ?, ?)`, gone, when, when)
	db.Close()

	steps(t, 1)
	db = mustOpen(t)
	t.Cleanup(func() { _ = db.Close() })

	var lineID string
	var deleted sql.NullTime
	mustScan(t, db, `SELECT line_id, deleted_at FROM stations_stations WHERE id = ?`, []any{&lineID, &deleted}, gone)
	if lineID != lines.FirstID || !deleted.Valid {
		t.Fatalf("removed line %s deleted %+v", lineID, deleted)
	}
	svc := line.New(NewMySQL(db))
	rows, err := svc.List(context.Background())
	if err != nil || len(rows) != 1 || rows[0].ID != kept || rows[0].LineID != lines.FirstID {
		t.Fatalf("list %+v %v", rows, err)
	}
}
