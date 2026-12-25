package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/Izmno/assemble/services/stations/internal/agents" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/stations/internal/line"   // pragma: allowlist secret
)

func TestMySQLWorkerHistoryPropagationAndSoftDelete(t *testing.T) {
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
	gone, err := svc.Add(ctx, line.Create{Name: "Gone", Artifact: "old"})
	if err != nil {
		t.Fatal(err)
	}
	writer, err := named.Create(ctx, "Writer", "old")
	if err != nil {
		t.Fatal(err)
	}
	user := "u1"
	for _, id := range []string{spec.ID, review.ID, gone.ID} {
		if _, err := svc.Update(ctx, id, line.UpdateStation{HasWorkerID: true, WorkerID: sp(writer.ID), SavedBy: &user}); err != nil {
			t.Fatal(err)
		}
	}
	if err := svc.Remove(ctx, gone.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := named.Update(ctx, writer.ID, agents.Patch{Revision: 1, HasInstructions: true, Instructions: sp("Do X"), SavedBy: &user}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{spec.ID, review.ID} {
		cfg, err := svc.Config(ctx, id)
		if err != nil || cfg.Revision != 2 || cfg.Builder.Instructions != "Do X" {
			t.Fatalf("config %s %+v %v", id, cfg, err)
		}
		hist, err := svc.History(ctx, id)
		if err != nil || len(hist) != 2 || hist[0].SavedBy == nil || *hist[0].SavedBy != user || len(hist[0].Changed) != 1 || hist[0].Changed[0] != "builder" {
			t.Fatalf("history %s %+v %v", id, hist, err)
		}
		prev, err := svc.ConfigAt(ctx, id, 1)
		if err != nil || prev.Builder.Instructions != "old" {
			t.Fatalf("snapshot %s %+v %v", id, prev, err)
		}
	}
	var goneRows int
	mustScan(t, db, `SELECT COUNT(*) FROM stations_config_revisions WHERE station_id = ?`, []any{&goneRows}, gone.ID)
	if goneRows != 1 {
		t.Fatalf("deleted station history %d", goneRows)
	}
	if _, err := named.Update(ctx, writer.ID, agents.Patch{Revision: 2, HasName: true, Name: sp("Lead writer")}); err != nil {
		t.Fatal(err)
	}
	cfg, err := svc.Config(ctx, spec.ID)
	if err != nil || cfg.Revision != 2 {
		t.Fatalf("rename %+v %v", cfg, err)
	}
}

func TestMySQLWorkerHistoryAtomicity(t *testing.T) {
	db := reset(t)
	svc := line.New(NewMySQL(db))
	named := agents.New(NewAgents(db))
	ctx := context.Background()
	spec, err := svc.Add(ctx, line.Create{Name: "Spec", Artifact: "page"})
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
	// Occupy the next revision so the history insert fails without a trigger,
	// which the testcontainer user cannot create.
	mustExec(t, db, `INSERT INTO stations_config_revisions (station_id, revision, guidelines, builder_instructions, inspector_enabled, inspector_instructions, inspector_blocks_approval, send_back, saved_by, saved_at, changed) VALUES (?, 2, '', 'blocked', 0, '', 0, 'none', NULL, UTC_TIMESTAMP(6), 'builder')`, spec.ID)

	if _, err := named.Update(ctx, writer.ID, agents.Patch{Revision: 1, HasInstructions: true, Instructions: sp("new")}); err == nil {
		t.Fatal("expected history failure")
	}
	got, err := named.List(ctx)
	if err != nil || len(got) != 1 || got[0].Instructions != "old" || got[0].Revision != 1 {
		t.Fatalf("agent rolled back %+v %v", got, err)
	}
	cfg, err := svc.Config(ctx, spec.ID)
	if err != nil || cfg.Revision != 1 || cfg.Builder.Instructions != "old" {
		t.Fatalf("station rolled back %+v %v", cfg, err)
	}
	var n int
	var blocked string
	mustScan(t, db, `SELECT COUNT(*) FROM stations_config_revisions WHERE station_id = ?`, []any{&n}, spec.ID)
	mustScan(t, db, `SELECT builder_instructions FROM stations_config_revisions WHERE station_id = ? AND revision = 2`, []any{&blocked}, spec.ID)
	if n != 2 || blocked != "blocked" {
		t.Fatalf("history rows %d blocked %s", n, blocked)
	}

	if _, err := svc.Update(ctx, spec.ID, line.UpdateStation{HasWorkerID: true}); err == nil {
		t.Fatal("expected clear failure")
	}
	rows, err := svc.List(ctx)
	if err != nil || rows[0].Worker == nil || rows[0].Worker.ID != writer.ID {
		t.Fatalf("worker rolled back %+v %v", rows, err)
	}
}

func TestMySQLSharedWorkerSaveConflictAndLocks(t *testing.T) {
	db := reset(t)
	svc := line.New(NewMySQL(db))
	named := agents.New(NewAgents(db))
	ctx := context.Background()
	a, err := svc.Add(ctx, line.Create{Name: "A", Artifact: "a"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := svc.Add(ctx, line.Create{Name: "B", Artifact: "b"})
	if err != nil {
		t.Fatal(err)
	}
	writer, err := named.Create(ctx, "Writer", "old")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Update(ctx, a.ID, line.UpdateStation{HasWorkerID: true, WorkerID: sp(writer.ID)}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Update(ctx, b.ID, line.UpdateStation{HasWorkerID: true, WorkerID: sp(writer.ID)}); err != nil {
		t.Fatal(err)
	}
	user := "u3"
	if _, err := svc.SaveConfig(ctx, a.ID, line.ConfigUpdate{Guidelines: "keep-a", Builder: line.Builder{Instructions: "new"}, SendBack: "any_earlier", Revision: 1, SavedBy: &user}); err != nil {
		t.Fatal(err)
	}
	other, err := svc.Config(ctx, b.ID)
	if err != nil || other.Revision != 2 || other.Builder.Instructions != "new" {
		t.Fatalf("sibling %+v %v", other, err)
	}
	if _, err := svc.SaveConfig(ctx, b.ID, line.ConfigUpdate{Builder: line.Builder{Instructions: "new"}, SendBack: "any_earlier", Revision: 1}); !errors.Is(err, line.ErrRevisionConflict) {
		t.Fatalf("stale %v", err)
	}

	var wg sync.WaitGroup
	errs := make([]error, 8)
	start := make(chan struct{})
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			if i%2 == 0 {
				_, errs[i] = named.Update(ctx, writer.ID, agents.Patch{Revision: 2, HasInstructions: true, Instructions: sp(fmt.Sprintf("race-%d", i)), SavedBy: &user})
				return
			}
			_, errs[i] = svc.SaveConfig(ctx, a.ID, line.ConfigUpdate{Guidelines: fmt.Sprintf("g%d", i), Builder: line.Builder{Instructions: fmt.Sprintf("save-%d", i)}, SendBack: "any_earlier", Revision: 2, SavedBy: &user})
		}(i)
	}
	close(start)
	wg.Wait()
	for _, err := range errs {
		if err != nil && !errors.Is(err, agents.ErrRevisionConflict) && !errors.Is(err, line.ErrRevisionConflict) {
			t.Fatal(err)
		}
	}
	cfgA, err := svc.Config(ctx, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	cfgB, err := svc.Config(ctx, b.ID)
	if err != nil {
		t.Fatal(err)
	}
	if cfgA.Builder.Instructions != cfgB.Builder.Instructions {
		t.Fatalf("diverged A %+v B %+v", cfgA, cfgB)
	}
}

func TestMySQLAssignAndAgentEditSerialize(t *testing.T) {
	db := reset(t)
	svc := line.New(NewMySQL(db))
	named := agents.New(NewAgents(db))
	ctx := context.Background()
	for i := 0; i < 20; i++ {
		spec, err := svc.Add(ctx, line.Create{Name: fmt.Sprintf("Spec%d", i), Artifact: "page"})
		if err != nil {
			t.Fatal(err)
		}
		writer, err := named.Create(ctx, fmt.Sprintf("Writer%d", i), "old")
		if err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		errs := make([]error, 2)
		start := make(chan struct{})
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			_, errs[0] = svc.Update(ctx, spec.ID, line.UpdateStation{HasWorkerID: true, WorkerID: sp(writer.ID)})
		}()
		go func() {
			defer wg.Done()
			<-start
			_, errs[1] = named.Update(ctx, writer.ID, agents.Patch{Revision: 1, HasInstructions: true, Instructions: sp("new")})
		}()
		close(start)
		wg.Wait()
		if errs[0] != nil || errs[1] != nil {
			t.Fatalf("race %d assign %v edit %v", i, errs[0], errs[1])
		}
		cfg, err := svc.Config(ctx, spec.ID)
		if err != nil || cfg.Builder.Instructions != "new" {
			t.Fatalf("config %d %+v %v", i, cfg, err)
		}
		hist, err := svc.History(ctx, spec.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(hist) == 0 {
			t.Fatalf("missing history %d", i)
		}
		snap, err := svc.ConfigAt(ctx, spec.ID, hist[0].Number)
		if err != nil || snap.Builder.Instructions != "new" {
			t.Fatalf("history %d %+v %+v %v", i, hist, snap, err)
		}
		if err := svc.Remove(ctx, spec.ID); err != nil {
			t.Fatal(err)
		}
	}
}

func TestMySQLNeverSavedWorkerAssignInitializesConfig(t *testing.T) {
	db := reset(t)
	svc := line.New(NewMySQL(db))
	named := agents.New(NewAgents(db))
	ctx := context.Background()
	spec, err := svc.Add(ctx, line.Create{Name: "Spec", Artifact: "page"})
	if err != nil {
		t.Fatal(err)
	}
	writer, err := named.Create(ctx, "Writer", "Do X")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Update(ctx, spec.ID, line.UpdateStation{HasWorkerID: true, WorkerID: sp(writer.ID)}); err != nil {
		t.Fatal(err)
	}
	cfg, err := svc.Config(ctx, spec.ID)
	if err != nil || cfg.Revision != 1 || cfg.SendBack != "none" || cfg.Builder.Instructions != "Do X" || cfg.Guidelines != "" {
		t.Fatalf("init %+v %v", cfg, err)
	}
	var sendBack, changed string
	var revision int
	var savedBy sql.NullString
	mustScan(t, db, `SELECT send_back, revision, saved_by, changed FROM stations_config_revisions WHERE station_id = ?`, []any{&sendBack, &revision, &savedBy, &changed}, spec.ID)
	if sendBack != "none" || revision != 1 || savedBy.Valid || changed != "builder" {
		t.Fatalf("row %s %d %v %s", sendBack, revision, savedBy, changed)
	}
}
