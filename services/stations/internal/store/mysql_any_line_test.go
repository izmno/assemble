package store

import (
	"context"
	"testing"

	"github.com/Izmno/assemble/services/stations/internal/line"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/stations/internal/lines" // pragma: allowlist secret
)

func TestMySQLStationsOnTwoLinesShareNamesAndPositions(t *testing.T) {
	db := reset(t)
	svc := line.New(NewMySQL(db))
	named := lines.New(NewLines(db))
	ctx := context.Background()
	second, err := named.Create(ctx, "Discovery")
	if err != nil {
		t.Fatal(err)
	}
	first, err := svc.Add(ctx, line.Create{Name: "Spec", Artifact: "page"})
	if err != nil {
		t.Fatal(err)
	}
	other, err := svc.Add(ctx, line.Create{Name: "Spec", Artifact: "Spec", LineID: &second.ID})
	if err != nil {
		t.Fatal(err)
	}
	if first.Position != 1 || other.Position != 1 || other.LineID != second.ID {
		t.Fatalf("created %+v %+v", first, other)
	}
	if _, err := svc.Add(ctx, line.Create{Name: "spec", Artifact: "other", LineID: &second.ID}); err == nil {
		t.Fatal("duplicate name on the same line")
	}
	listed, err := svc.ListLine(ctx, second.ID)
	if err != nil || len(listed) != 1 || listed[0].ID != other.ID {
		t.Fatalf("list %+v %v", listed, err)
	}
	if err := svc.Remove(ctx, other.ID); err != nil {
		t.Fatal(err)
	}
	kept, err := svc.List(ctx)
	if err != nil || len(kept) != 1 || kept[0].ID != first.ID || kept[0].Position != 1 {
		t.Fatalf("first %+v %v", kept, err)
	}
}

func TestMySQLPerLineUniqueMigration(t *testing.T) {
	wipe(t)
	steps(t, 10)
	db := mustOpen(t)
	var version int
	mustScan(t, db, `SELECT version FROM stations_schema_migrations`, []any{&version})
	if version != 10 {
		t.Fatalf("version %d", version)
	}
	db.Close()

	steps(t, 1)
	db = mustOpen(t)
	t.Cleanup(func() { _ = db.Close() })
	mustScan(t, db, `SELECT version FROM stations_schema_migrations`, []any{&version})
	if version != 11 {
		t.Fatalf("version %d", version)
	}
	var n int
	mustScan(t, db, `
		SELECT COUNT(*) FROM information_schema.statistics
		WHERE table_schema = DATABASE() AND table_name = 'stations_stations'
		  AND index_name = 'stations_name_key' AND column_name = 'line_id'`, []any{&n})
	if n != 1 {
		t.Fatalf("name index line_id %d", n)
	}
	mustScan(t, db, `
		SELECT COUNT(*) FROM information_schema.statistics
		WHERE table_schema = DATABASE() AND table_name = 'stations_stations'
		  AND index_name = 'stations_position' AND column_name = 'line_id'`, []any{&n})
	if n != 1 {
		t.Fatalf("position index line_id %d", n)
	}
	mustScan(t, db, `
		SELECT COUNT(*) FROM information_schema.table_constraints
		WHERE table_schema = DATABASE() AND table_name = 'stations_stations'
		  AND constraint_name = 'stations_stations_line_fk'`, []any{&n})
	if n != 1 {
		t.Fatalf("line fk %d", n)
	}
}
