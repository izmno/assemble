package store

import (
	"context"
	"testing"

	"github.com/Izmno/assemble/services/stations/internal/line"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/stations/internal/lines" // pragma: allowlist secret
)

func TestMySQLCopyLineStoresStationsAndRollsBack(t *testing.T) {
	db := reset(t)
	stations := line.New(NewMySQL(db))
	namedStore := NewLines(db)
	named := lines.New(namedStore)
	ctx := context.Background()

	first, err := stations.Add(ctx, line.Create{Name: "Spec", Artifact: "page"})
	if err != nil {
		t.Fatal(err)
	}
	copied, err := named.CreateFrom(ctx, "Groundwork line", lines.FirstID)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := stations.ListLine(ctx, copied.ID)
	if err != nil || len(rows) != 1 || rows[0].Name != "Spec" || rows[0].ID == first.ID {
		t.Fatalf("copied %+v %v", rows, err)
	}
	cfg, err := stations.Config(ctx, rows[0].ID)
	if err != nil || cfg.Revision != 1 {
		t.Fatalf("config %+v %v", cfg, err)
	}
	hist, err := stations.History(ctx, rows[0].ID)
	if err != nil || len(hist) != 1 {
		t.Fatalf("history %+v %v", hist, err)
	}

	namedStore.SetCopyFailAfter(1)
	if _, err := named.CreateFrom(ctx, "Broken line", lines.FirstID); err == nil {
		t.Fatal("expected copy failure")
	}
	listed, err := named.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range listed {
		if row.Name == "Broken line" {
			t.Fatalf("failed copy stored %+v", listed)
		}
	}
	all, err := stations.ListAll(ctx, []string{lines.FirstID, copied.ID})
	if err != nil || len(all) != 2 {
		t.Fatalf("stations after failure %+v %v", all, err)
	}
}

func TestMySQLCopyLineUnknownSource(t *testing.T) {
	db := reset(t)
	named := lines.New(NewLines(db))
	_, err := named.CreateFrom(context.Background(), "Groundwork line", "9f9f9f9f-9f9f-4f9f-8f9f-9f9f9f9f9f9f")
	if err == nil {
		t.Fatal("expected unknown source")
	}
	listed, listErr := named.List(context.Background())
	if listErr != nil || len(listed) != 1 {
		t.Fatalf("lines %+v %v", listed, listErr)
	}
}
