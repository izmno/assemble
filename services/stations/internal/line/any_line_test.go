package line

import (
	"context"
	"errors"
	"testing"

	"github.com/Izmno/assemble/services/stations/internal/lines" // pragma: allowlist secret
)

func TestAddToChosenLineCountsPositionOnThatLine(t *testing.T) {
	svc := New(NewMemory())
	if _, err := svc.Add(context.Background(), Create{Name: "Input", Artifact: "entry"}); err != nil {
		t.Fatal(err)
	}
	other := "5b7e5b7e-5b7e-45b7-85b7-5b7e5b7e5b7e"
	created, err := svc.Add(context.Background(), Create{Name: "Spec", Artifact: "Spec", LineID: &other})
	if err != nil {
		t.Fatal(err)
	}
	if created.LineID != other || created.Position != 1 {
		t.Fatalf("created %+v", created)
	}
	first, err := svc.List(context.Background())
	if err != nil || len(first) != 1 || first[0].Name != "Input" || first[0].Position != 1 {
		t.Fatalf("first %+v %v", first, err)
	}
	rows, err := svc.ListLine(context.Background(), other)
	if err != nil || len(rows) != 1 || rows[0].ID != created.ID {
		t.Fatalf("other %+v %v", rows, err)
	}
}

func TestNamesAndLimitArePerLine(t *testing.T) {
	svc := New(NewMemory())
	if _, err := svc.Add(context.Background(), Create{Name: "Spec", Artifact: "page"}); err != nil {
		t.Fatal(err)
	}
	other := "5b7e5b7e-5b7e-45b7-85b7-5b7e5b7e5b7e"
	if _, err := svc.Add(context.Background(), Create{Name: "Spec", Artifact: "Spec", LineID: &other}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Add(context.Background(), Create{Name: "spec", Artifact: "other", LineID: &other}); !errors.Is(err, ErrNameTaken) {
		t.Fatalf("dup %v", err)
	}
	for i := 0; i < MaxStations; i++ {
		if i == 0 {
			continue
		}
		if _, err := svc.Add(context.Background(), Create{Name: nameN(i), Artifact: "artifact"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := svc.Add(context.Background(), Create{Name: "Full", Artifact: "full"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("full first %v", err)
	}
	if _, err := svc.Add(context.Background(), Create{Name: "Build", Artifact: "Build", LineID: &other}); err != nil {
		t.Fatal(err)
	}
}

func TestRemoveAndMoveStayOnOwnLine(t *testing.T) {
	svc := New(NewMemory())
	kept, err := svc.Add(context.Background(), Create{Name: "Input", Artifact: "entry"})
	if err != nil {
		t.Fatal(err)
	}
	other := "5b7e5b7e-5b7e-45b7-85b7-5b7e5b7e5b7e"
	build, err := svc.Add(context.Background(), Create{Name: "Build", Artifact: "Build", LineID: &other})
	if err != nil {
		t.Fatal(err)
	}
	release, err := svc.Add(context.Background(), Create{Name: "Release", Artifact: "Release", LineID: &other})
	if err != nil {
		t.Fatal(err)
	}
	pos := 1
	moved, err := svc.Update(context.Background(), release.ID, UpdateStation{Position: &pos})
	if err != nil || moved.Position != 1 || moved.LineID != other {
		t.Fatalf("moved %+v %v", moved, err)
	}
	if err := svc.Remove(context.Background(), release.ID); err != nil {
		t.Fatal(err)
	}
	rows, err := svc.ListLine(context.Background(), other)
	if err != nil || len(rows) != 1 || rows[0].ID != build.ID || rows[0].Position != 1 {
		t.Fatalf("other %+v %v", rows, err)
	}
	first, err := svc.List(context.Background())
	if err != nil || len(first) != 1 || first[0].ID != kept.ID || first[0].Position != 1 {
		t.Fatalf("first %+v %v", first, err)
	}
}

func TestListAllFollowsLineOrderThenPosition(t *testing.T) {
	svc := New(NewMemory())
	first, err := svc.Add(context.Background(), Create{Name: "Input", Artifact: "entry"})
	if err != nil {
		t.Fatal(err)
	}
	other := "5b7e5b7e-5b7e-45b7-85b7-5b7e5b7e5b7e"
	later, err := svc.Add(context.Background(), Create{Name: "Build", Artifact: "Build", LineID: &other})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := svc.ListAll(context.Background(), []string{lines.FirstID, other})
	if err != nil || len(rows) != 2 || rows[0].ID != first.ID || rows[1].ID != later.ID {
		t.Fatalf("all %+v %v", rows, err)
	}
}
