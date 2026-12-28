package store_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/Izmno/assemble/pkg/item"                          // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/artifacts" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/claims"    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/stations"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/store"     // pragma: allowlist secret
)

func TestMySQLArtifactAgent(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	if err := store.Steps(testDSN, -1); err != nil {
		t.Fatal(err)
	}
	if schemaCount(ctx, t, db, `SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = 'board_artifacts' AND column_name = 'agent_id'`) != 0 {
		t.Fatal("agent_id present before upgrade")
	}
	const ada, station = "user-ada", "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	users := &directory{names: map[string]string{ada: "Ada"}}
	id := placeItem(ctx, t, db, users, station, "in_progress")
	if _, err := db.ExecContext(ctx, `
		INSERT INTO board_artifacts (id, item_id, station_id, version, type, status, created_by, created_at, artifact_id, artifact_version)
		VALUES ('aaaaaaaa-1111-4111-8111-111111111111', ?, ?, 1, 'text', 'current', ?, '2026-12-11 12:00:00.123456', '99999999-9999-4999-8999-999999999999', 1)`,
		id, station, ada); err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	if schemaCount(ctx, t, db, `SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = 'board_artifacts' AND column_name IN ('agent_id','agent_name')`) != 2 {
		t.Fatal("agent columns missing")
	}

	arts := artifacts.New(store.NewArtifacts(db), users)
	arts.SetDocs(&stubDocs{})
	line := namedStations{agents: []stations.Agent{
		{ID: "7a10aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", Name: "Proposal writer"},
		{ID: "7a10bbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb", Name: "Spec writer"},
	}}
	arts.SetStations(line)
	legacy, err := arts.Get(ctx, id, station, 1)
	if err != nil || legacy.Agent != nil {
		t.Fatalf("legacy %v %+v", err, legacy)
	}
	listed, err := arts.List(ctx, id)
	if err != nil || len(listed) != 1 || listed[0].Agent != nil {
		t.Fatalf("legacy list %v %+v", err, listed)
	}

	if _, err := db.ExecContext(ctx, `UPDATE board_items SET status = 'changes_requested' WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	name := "  proposal WRITER  "
	got, err := arts.Create(ctx, id, artifacts.Input{UserID: ada, Content: "# Draft", Agent: &name})
	if err != nil || got.Agent == nil || got.Agent.ID != "7a10aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa" || got.Agent.Name != "Proposal writer" || got.Version != 2 {
		t.Fatalf("named %v %+v", err, got)
	}
	var storedID, storedName sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT agent_id, agent_name FROM board_artifacts WHERE item_id = ? AND version = 2`, id).Scan(&storedID, &storedName); err != nil || storedID.String != "7a10aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa" || storedName.String != "Proposal writer" {
		t.Fatalf("stored %v %v %v", err, storedID, storedName)
	}

	arts.SetStations(namedStations{agents: []stations.Agent{
		{ID: "7a10aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", Name: "Spec writer"},
	}})
	listed, err = arts.List(ctx, id)
	if err != nil || listed[0].Version != 2 || listed[0].Agent == nil || listed[0].Agent.Name != "Proposal writer" {
		t.Fatalf("rename list %v %+v", err, listed)
	}
	read, err := arts.Get(ctx, id, station, 2)
	if err != nil || read.Agent == nil || read.Agent.Name != "Proposal writer" {
		t.Fatalf("rename get %v %+v", err, read)
	}

	if err := store.Steps(testDSN, -1); err != nil {
		t.Fatal(err)
	}
	if schemaCount(ctx, t, db, `SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = 'board_artifacts' AND column_name = 'agent_id'`) != 0 {
		t.Fatal("down left agent_id")
	}
}

func TestMySQLArtifactAgentClaims(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	const ada, grace, station = "user-ada", "user-grace", "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	users := &directory{names: map[string]string{ada: "Ada", grace: "Grace"}}
	line := namedStations{agents: []stations.Agent{
		{ID: "7a10aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", Name: "Proposal writer"},
		{ID: "7a10bbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb", Name: "Spec writer"},
	}}
	jobs := claims.New(store.NewClaims(db), users, line)
	arts := artifacts.New(store.NewArtifacts(db), users)
	arts.SetDocs(&stubDocs{})
	arts.SetStations(line)

	held := placeItem(ctx, t, db, users, station, "in_progress")
	agentA := "Proposal writer"
	if _, err := jobs.Claim(ctx, held, claims.RoleBuilder, ada, &agentA); err != nil {
		t.Fatal(err)
	}
	agentB := "Spec writer"
	if _, err := arts.Create(ctx, held, artifacts.Input{UserID: ada, Content: "no", Agent: &agentB}); !errors.Is(err, artifacts.ErrAlreadyClaimed) || rows(ctx, t, db, `SELECT COUNT(*) FROM board_artifacts WHERE item_id = ?`, held) != 0 {
		t.Fatal(err)
	}
	if _, err := arts.Create(ctx, held, artifacts.Input{UserID: grace, Content: "no"}); !errors.Is(err, artifacts.ErrAlreadyClaimed) || rows(ctx, t, db, `SELECT COUNT(*) FROM board_artifacts WHERE item_id = ?`, held) != 0 {
		t.Fatal(err)
	}
	got, err := arts.Create(ctx, held, artifacts.Input{UserID: ada, Content: "yes"})
	if err != nil || got.Agent != nil || rows(ctx, t, db, `SELECT COUNT(*) FROM board_claims WHERE item_id = ?`, held) != 0 {
		t.Fatalf("agentless %v %+v", err, got)
	}

	open := placeItem(ctx, t, db, users, station, "in_progress")
	if _, err := jobs.Claim(ctx, open, claims.RoleBuilder, ada, nil); err != nil {
		t.Fatal(err)
	}
	named, err := arts.Create(ctx, open, artifacts.Input{UserID: ada, Content: "named", Agent: &agentA})
	if err != nil || named.Agent == nil || named.Agent.Name != "Proposal writer" || rows(ctx, t, db, `SELECT COUNT(*) FROM board_claims WHERE item_id = ?`, open) != 0 {
		t.Fatalf("agentless claim %v %+v", err, named)
	}

	same := placeItem(ctx, t, db, users, station, "in_progress")
	if _, err := jobs.Claim(ctx, same, claims.RoleBuilder, ada, &agentA); err != nil {
		t.Fatal(err)
	}
	kept, err := arts.Create(ctx, same, artifacts.Input{UserID: ada, Content: "same", Agent: &agentA})
	if err != nil || kept.Version != 1 || kept.CreatedBy != "Ada" || kept.Agent == nil || kept.Agent.ID != "7a10aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa" || rows(ctx, t, db, `SELECT COUNT(*) FROM board_claims WHERE item_id = ?`, same) != 0 {
		t.Fatalf("same agent %v %+v", err, kept)
	}
	var status string
	if err := db.QueryRowContext(ctx, `SELECT status FROM board_items WHERE id = ?`, same).Scan(&status); err != nil || status != "inspecting" {
		t.Fatalf("status %v %s", err, status)
	}

	unknown := placeItem(ctx, t, db, users, station, "in_progress")
	ghost := "Ghost"
	if _, err := arts.Create(ctx, unknown, artifacts.Input{UserID: ada, Content: "no", Agent: &ghost}); err == nil || rows(ctx, t, db, `SELECT COUNT(*) FROM board_artifacts WHERE item_id = ?`, unknown) != 0 {
		t.Fatal(err)
	} else {
		var inv *item.Invalid
		if !errors.As(err, &inv) {
			t.Fatal(err)
		}
	}
}
