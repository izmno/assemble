package line

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/Izmno/assemble/services/stations/internal/agents" // pragma: allowlist secret
)

func TestConfigReadsWorkerInstructions(t *testing.T) {
	workers, svc := wiredMemory()
	ctx := context.Background()
	spec := addStation(t, svc, "Spec", "page")
	id, err := workers.CreateWorker("Writer", "Text B", svc.now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SaveConfig(ctx, spec.ID, ConfigUpdate{Guidelines: "keep", Builder: Builder{Instructions: "Text A"}, SendBack: sendBackNone}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Update(ctx, spec.ID, UpdateStation{HasWorkerID: true, WorkerID: sp(id)}); err != nil {
		t.Fatal(err)
	}
	got, err := svc.Config(ctx, spec.ID)
	if err != nil || got.Builder.Instructions != "Text B" || got.Guidelines != "keep" {
		t.Fatalf("got %+v %v", got, err)
	}

	if _, err := svc.Update(ctx, spec.ID, UpdateStation{HasWorkerID: true}); err != nil {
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

func TestSaveConfigWritesSharedWorker(t *testing.T) {
	workers, svc := wiredMemory()
	ctx := context.Background()
	spec := addStation(t, svc, "Spec", "page")
	review := addStation(t, svc, "Review", "notes")
	id, err := workers.CreateWorker("Writer", "old", svc.now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Update(ctx, spec.ID, UpdateStation{HasWorkerID: true, WorkerID: sp(id)}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Update(ctx, review.ID, UpdateStation{HasWorkerID: true, WorkerID: sp(id)}); err != nil {
		t.Fatal(err)
	}
	saved, err := svc.SaveConfig(ctx, spec.ID, ConfigUpdate{Builder: Builder{Instructions: "new"}, SendBack: sendBackAnyEarlier, Revision: 1})
	if err != nil || saved.Builder.Instructions != "new" || saved.Revision != 2 {
		t.Fatalf("saved %+v %v", saved, err)
	}
	text, _ := workers.Instructions(id)
	if text != "new" {
		t.Fatalf("worker %q", text)
	}
	other, err := svc.Config(ctx, review.ID)
	if err != nil || other.Builder.Instructions != "new" {
		t.Fatalf("shared %+v %v", other, err)
	}
	before := agentRevision(t, workers, id)
	if _, err := svc.SaveConfig(ctx, spec.ID, ConfigUpdate{Guidelines: "g", Builder: Builder{Instructions: "new"}, SendBack: sendBackAnyEarlier, Revision: 2}); err != nil {
		t.Fatal(err)
	}
	if agentRevision(t, workers, id) != before {
		t.Fatalf("revision bumped")
	}
	got, err := svc.Config(ctx, spec.ID)
	if err != nil || got.Revision != 3 || got.Guidelines != "g" {
		t.Fatalf("station %+v %v", got, err)
	}
}

func TestSaveConfigCreatesWorkerAndHonorsLimit(t *testing.T) {
	workers, svc := wiredMemory()
	ctx := context.Background()
	spec := addStation(t, svc, "Spec", "page")
	if _, err := svc.SaveConfig(ctx, spec.ID, ConfigUpdate{SendBack: sendBackNone}); err != nil {
		t.Fatal(err)
	}
	rows, err := svc.List(ctx)
	if err != nil || rows[0].Worker != nil {
		t.Fatalf("empty %+v %v", rows, err)
	}
	if workers.Count() != 0 {
		t.Fatalf("created %d", workers.Count())
	}

	if _, err := workers.CreateWorker("Spec worker", "", svc.now()); err != nil {
		t.Fatal(err)
	}
	saved, err := svc.SaveConfig(ctx, spec.ID, ConfigUpdate{Builder: Builder{Instructions: "draft"}, SendBack: sendBackNone, Revision: 1})
	if err != nil || saved.Builder.Instructions != "draft" {
		t.Fatalf("save %+v %v", saved, err)
	}
	rows, err = svc.List(ctx)
	if err != nil || rows[0].Worker == nil || rows[0].Worker.Name != "Spec worker 2" {
		t.Fatalf("assigned %+v %v", rows, err)
	}

	full := addStation(t, svc, "Full", "full")
	for i := workers.Count(); i < maxWorkers; i++ {
		if _, err := workers.CreateWorker(fmt.Sprintf("N%03d", i), "", svc.now()); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := svc.SaveConfig(ctx, full.ID, ConfigUpdate{Builder: Builder{Instructions: "nope"}, SendBack: sendBackNone}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("limit %v", err)
	}
	got, err := svc.Config(ctx, full.ID)
	if err != nil || got.Revision != 0 || got.Builder.Instructions != "" {
		t.Fatalf("rolled %+v %v", got, err)
	}
	rows, err = svc.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.ID == full.ID && row.Worker != nil {
			t.Fatalf("worker assigned %+v", row)
		}
	}
}

func TestSaveConfigEmptyBuilderLeavesWorkerUnset(t *testing.T) {
	_, svc := wiredMemory()
	created := addStation(t, svc, "Spec", "page")
	if _, err := svc.SaveConfig(context.Background(), created.ID, ConfigUpdate{Guidelines: "g", SendBack: sendBackNone}); err != nil {
		t.Fatal(err)
	}
	got, err := svc.Config(context.Background(), created.ID)
	if err != nil || got.Builder.Instructions != "" || got.Guidelines != "g" {
		t.Fatalf("got %+v %v", got, err)
	}
	rows, err := svc.List(context.Background())
	if err != nil || rows[0].Worker != nil {
		t.Fatalf("worker %+v %v", rows, err)
	}
}

func wiredMemory() (*agents.Memory, *Service) {
	mem := NewMemory()
	workers := agents.NewMemory()
	mem.SetAgents(workers.Name)
	mem.SetWorkers(workers)
	workers.SetHistory(mem)
	return workers, New(mem)
}

func agentRevision(t *testing.T, workers *agents.Memory, id string) int {
	t.Helper()
	list, err := workers.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range list {
		if row.ID == id {
			return row.Revision
		}
	}
	t.Fatalf("missing %s", id)
	return 0
}
