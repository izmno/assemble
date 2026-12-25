package line

import (
	"context"
	"testing"

	"github.com/Izmno/assemble/services/stations/internal/agents" // pragma: allowlist secret
)

func TestMemoryWorkerHistoryFollowsEffectiveText(t *testing.T) {
	workers, svc := wiredMemory()
	ctx := context.Background()
	spec := addStation(t, svc, "Spec", "page")
	review := addStation(t, svc, "Review", "notes")
	writer, err := workers.CreateWorker("Writer", "Do X", svc.now())
	if err != nil {
		t.Fatal(err)
	}
	empty, err := workers.CreateWorker("Empty", "", svc.now())
	if err != nil {
		t.Fatal(err)
	}
	same, err := workers.CreateWorker("Same", "Do X", svc.now())
	if err != nil {
		t.Fatal(err)
	}
	user := "u2"
	if _, err := svc.Update(ctx, spec.ID, UpdateStation{HasWorkerID: true, WorkerID: sp(writer), SavedBy: &user}); err != nil {
		t.Fatal(err)
	}
	cfg, err := svc.Config(ctx, spec.ID)
	if err != nil || cfg.Revision != 1 || cfg.Builder.Instructions != "Do X" {
		t.Fatalf("assign %+v %v", cfg, err)
	}
	if _, err := svc.Update(ctx, spec.ID, UpdateStation{HasWorkerID: true, WorkerID: sp(same)}); err != nil {
		t.Fatal(err)
	}
	cfg, err = svc.Config(ctx, spec.ID)
	if err != nil || cfg.Revision != 1 {
		t.Fatalf("same %+v %v", cfg, err)
	}
	if _, err := svc.Update(ctx, spec.ID, UpdateStation{HasWorkerID: true}); err != nil {
		t.Fatal(err)
	}
	cfg, err = svc.Config(ctx, spec.ID)
	if err != nil || cfg.Revision != 2 || cfg.Builder.Instructions != "" {
		t.Fatalf("clear %+v %v", cfg, err)
	}
	blank := addStation(t, svc, "Blank", "none")
	if _, err := svc.Update(ctx, blank.ID, UpdateStation{HasWorkerID: true, WorkerID: sp(empty)}); err != nil {
		t.Fatal(err)
	}
	cfg, err = svc.Config(ctx, blank.ID)
	if err != nil || cfg.Revision != 0 {
		t.Fatalf("empty %+v %v", cfg, err)
	}

	if _, err := svc.Update(ctx, spec.ID, UpdateStation{HasWorkerID: true, WorkerID: sp(writer)}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Update(ctx, review.ID, UpdateStation{HasWorkerID: true, WorkerID: sp(writer)}); err != nil {
		t.Fatal(err)
	}
	named := agents.New(workers)
	if _, err := named.Update(ctx, writer, agents.Patch{Revision: 1, HasInstructions: true, Instructions: sp("shared"), SavedBy: &user}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{spec.ID, review.ID} {
		cfg, err := svc.Config(ctx, id)
		if err != nil || cfg.Builder.Instructions != "shared" {
			t.Fatalf("shared %s %+v %v", id, cfg, err)
		}
		hist, err := svc.History(ctx, id)
		if err != nil || len(hist) == 0 || hist[0].Changed[0] != "builder" || hist[0].SavedBy == nil || *hist[0].SavedBy != user {
			t.Fatalf("hist %s %+v %v", id, hist, err)
		}
	}
}
