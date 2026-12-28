package line

import (
	"context"
	"testing"

	"github.com/Izmno/assemble/services/stations/internal/lines" // pragma: allowlist secret
)

func TestAddAndListReportFirstLineID(t *testing.T) {
	svc := New(NewMemory())
	first, err := svc.Add(context.Background(), Create{Name: "Input", Artifact: "entry"})
	if err != nil {
		t.Fatal(err)
	}
	if first.LineID != lines.FirstID {
		t.Fatalf("created %+v", first)
	}
	second, err := svc.Add(context.Background(), Create{Name: "Spec", Artifact: "page"})
	if err != nil {
		t.Fatal(err)
	}
	if second.LineID != lines.FirstID {
		t.Fatalf("second %+v", second)
	}
	rows, err := svc.List(context.Background())
	if err != nil || len(rows) != 2 {
		t.Fatalf("list %+v %v", rows, err)
	}
	if rows[0].ID != first.ID || rows[1].ID != second.ID || rows[0].LineID != lines.FirstID || rows[1].LineID != lines.FirstID {
		t.Fatalf("rows %+v", rows)
	}
	name := "Proposal"
	updated, err := svc.Update(context.Background(), first.ID, UpdateStation{Name: &name})
	if err != nil || updated.LineID != lines.FirstID || updated.Name != "Proposal" || updated.ID != first.ID {
		t.Fatalf("updated %+v %v", updated, err)
	}
}
