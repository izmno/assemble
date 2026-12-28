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
	"github.com/Izmno/assemble/services/board/internal/review"    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/stations"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/store"     // pragma: allowlist secret
)

const (
	sizeAgentID = "51d0aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	factAgentID = "c3f8bbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
)

func TestMySQLInspectionAgent(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	if err := store.Steps(testDSN, -1); err != nil {
		t.Fatal(err)
	}
	if schemaCount(ctx, t, db, `SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = 'board_inspections' AND column_name = 'agent_id'`) != 0 {
		t.Fatal("agent_id present before upgrade")
	}
	const ada, station = "user-ada", "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	users := &directory{names: map[string]string{ada: "Ada"}}
	id := placeItem(ctx, t, db, users, station, "awaiting_review")
	if _, err := db.ExecContext(ctx, `
		INSERT INTO board_artifacts (id, item_id, station_id, version, type, status, created_by, created_at, artifact_id, artifact_version)
		VALUES ('aaaaaaaa-1111-4111-8111-111111111111', ?, ?, 1, 'text', 'current', ?, '2026-12-11 12:00:00.123456', '99999999-9999-4999-8999-999999999999', 1)`,
		id, station, ada); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO board_inspections (id, item_id, station_id, artifact_version, created_by, kind, verdict, findings, major_findings, created_at)
		VALUES ('cccccccc-1111-4111-8111-111111111111', ?, ?, 1, ?, 'human', 'pass', '[]', 0, '2026-12-11 13:00:00.123456')`,
		id, station, ada); err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	if schemaCount(ctx, t, db, `SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = 'board_inspections' AND column_name IN ('agent_id','agent_name')`) != 2 {
		t.Fatal("agent columns missing")
	}
	var agentID, agentName sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT agent_id, agent_name FROM board_inspections WHERE id = 'cccccccc-1111-4111-8111-111111111111'`).Scan(&agentID, &agentName); err != nil || agentID.Valid || agentName.Valid {
		t.Fatalf("legacy %v %v %v", err, agentID, agentName)
	}

	line := namedStations{agents: []stations.Agent{
		{ID: sizeAgentID, Name: "Size checker"},
		{ID: factAgentID, Name: "Fact checker"},
	}}
	arts := artifacts.New(store.NewArtifacts(db), users)
	arts.SetDocs(&stubDocs{})
	arts.SetStations(line)
	listed, err := arts.Get(ctx, id, station, 1)
	if err != nil || len(listed.Inspections) != 1 || listed.Inspections[0].Agent != nil || listed.Inspections[0].By != "Ada" {
		t.Fatalf("legacy read %v %+v", err, listed)
	}

	size := "  size checker  "
	named, err := arts.Inspect(ctx, id, 1, artifacts.InspectionInput{UserID: ada, Kind: artifacts.KindAgent, Verdict: artifacts.VerdictPass, Agent: &size})
	if err != nil || len(named.Inspections) != 2 || named.Inspections[0].Agent != nil || named.Inspections[1].Agent == nil || named.Inspections[1].Agent.ID != sizeAgentID || named.Inspections[1].Agent.Name != "Size checker" {
		t.Fatalf("named %v %+v", err, named)
	}
	fact := "Fact checker"
	both, err := arts.Inspect(ctx, id, 1, artifacts.InspectionInput{UserID: ada, Kind: artifacts.KindAgent, Verdict: artifacts.VerdictPass, Agent: &fact})
	if err != nil || len(both.Inspections) != 3 || both.Inspections[1].Agent == nil || both.Inspections[1].Agent.ID != sizeAgentID || both.Inspections[2].Agent == nil || both.Inspections[2].Agent.ID != factAgentID {
		t.Fatalf("both %v %+v", err, both)
	}

	line.agents = []stations.Agent{{ID: sizeAgentID, Name: "Length checker"}, {ID: factAgentID, Name: "Fact checker"}}
	arts.SetStations(line)
	renamed := "Length checker"
	replaced, err := arts.Inspect(ctx, id, 1, artifacts.InspectionInput{UserID: ada, Kind: artifacts.KindAgent, Verdict: artifacts.VerdictFindings, Findings: []artifacts.Finding{{Text: "gap", Severity: artifacts.SeverityMajor}}, Agent: &renamed})
	if err != nil || len(replaced.Inspections) != 3 {
		t.Fatalf("rename %v %+v", err, replaced)
	}
	if replaced.Inspections[1].Agent == nil || replaced.Inspections[1].Agent.Name != "Fact checker" || replaced.Inspections[2].Agent == nil || replaced.Inspections[2].Agent.ID != sizeAgentID || replaced.Inspections[2].Agent.Name != "Length checker" || replaced.Inspections[2].Verdict != artifacts.VerdictFindings {
		t.Fatalf("rename rows %+v", replaced.Inspections)
	}
	if rows(ctx, t, db, `SELECT COUNT(*) FROM board_inspections WHERE item_id = ? AND superseded_at IS NULL`, id) != 3 {
		t.Fatal("active count")
	}

	ghost := "Ghost"
	if _, err := arts.Inspect(ctx, id, 1, artifacts.InspectionInput{UserID: ada, Kind: artifacts.KindHuman, Verdict: artifacts.VerdictPass, Agent: &size}); err == nil {
		t.Fatal("human agent stored")
	} else {
		var inv *item.Invalid
		if !errors.As(err, &inv) {
			t.Fatal(err)
		}
	}
	if _, err := arts.Inspect(ctx, id, 1, artifacts.InspectionInput{UserID: ada, Kind: artifacts.KindAgent, Verdict: artifacts.VerdictPass, Agent: &ghost}); err == nil || rows(ctx, t, db, `SELECT COUNT(*) FROM board_inspections WHERE item_id = ? AND superseded_at IS NULL`, id) != 3 {
		t.Fatal(err)
	}

	revs := review.New(store.NewReviews(db), users, staticLine{ids: []string{station, "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"}, insp: stations.Inspector{Enabled: true, BlocksApproval: true}})
	if _, err := revs.Decide(ctx, id, review.Input{UserID: ada, Decision: review.DecisionApprove}); !errors.Is(err, review.ErrInspectionBlocking) {
		t.Fatal(err)
	}
	cleared, err := arts.Inspect(ctx, id, 1, artifacts.InspectionInput{UserID: ada, Kind: artifacts.KindAgent, Verdict: artifacts.VerdictPass, Agent: &renamed})
	if err != nil || cleared.Inspections[2].Verdict != artifacts.VerdictPass {
		t.Fatalf("clear %v %+v", err, cleared)
	}
	if _, err := revs.Decide(ctx, id, review.Input{UserID: ada, Decision: review.DecisionApprove}); err != nil {
		t.Fatal(err)
	}

	if err := store.Steps(testDSN, -1); err != nil {
		t.Fatal(err)
	}
	if schemaCount(ctx, t, db, `SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = 'board_inspections' AND column_name = 'agent_id'`) != 0 {
		t.Fatal("down left agent_id")
	}
}

func TestMySQLInspectionAgentClaims(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	const ada, station = "user-ada", "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	users := &directory{names: map[string]string{ada: "Ada"}}
	line := namedStations{agents: []stations.Agent{
		{ID: sizeAgentID, Name: "Size checker"},
		{ID: factAgentID, Name: "Fact checker"},
	}}
	jobs := claims.New(store.NewClaims(db), users, line)
	arts := artifacts.New(store.NewArtifacts(db), users)
	arts.SetDocs(&stubDocs{})
	arts.SetStations(line)

	held := inspectingItem(ctx, t, db, users, arts, station)
	size, fact := "Size checker", "Fact checker"
	if _, err := jobs.Claim(ctx, held, claims.RoleInspector, ada, &size); err != nil {
		t.Fatal(err)
	}
	if _, err := arts.Inspect(ctx, held, 1, artifacts.InspectionInput{UserID: ada, Kind: artifacts.KindAgent, Verdict: artifacts.VerdictPass, Agent: &fact}); !errors.Is(err, artifacts.ErrAlreadyClaimed) || rows(ctx, t, db, `SELECT COUNT(*) FROM board_inspections WHERE item_id = ?`, held) != 0 {
		t.Fatal(err)
	}
	got, err := arts.Inspect(ctx, held, 1, artifacts.InspectionInput{UserID: ada, Kind: artifacts.KindHuman, Verdict: artifacts.VerdictPass})
	if err != nil || got.Inspections[0].Agent != nil || rows(ctx, t, db, `SELECT COUNT(*) FROM board_claims WHERE item_id = ?`, held) != 0 {
		t.Fatalf("agentless %v %+v", err, got)
	}

	open := inspectingItem(ctx, t, db, users, arts, station)
	if _, err := jobs.Claim(ctx, open, claims.RoleInspector, ada, nil); err != nil {
		t.Fatal(err)
	}
	named, err := arts.Inspect(ctx, open, 1, artifacts.InspectionInput{UserID: ada, Kind: artifacts.KindAgent, Verdict: artifacts.VerdictPass, Agent: &size})
	if err != nil || named.Inspections[0].Agent == nil || named.Inspections[0].Agent.Name != "Size checker" || named.Inspections[0].By != "Ada" || rows(ctx, t, db, `SELECT COUNT(*) FROM board_claims WHERE item_id = ?`, open) != 0 {
		t.Fatalf("agentless claim %v %+v", err, named)
	}
	var status string
	if err := db.QueryRowContext(ctx, `SELECT status FROM board_items WHERE id = ?`, open).Scan(&status); err != nil || status != "awaiting_review" {
		t.Fatalf("status %v %s", err, status)
	}

	same := inspectingItem(ctx, t, db, users, arts, station)
	if _, err := jobs.Claim(ctx, same, claims.RoleInspector, ada, &size); err != nil {
		t.Fatal(err)
	}
	kept, err := arts.Inspect(ctx, same, 1, artifacts.InspectionInput{UserID: ada, Kind: artifacts.KindAgent, Verdict: artifacts.VerdictPass, Agent: &size})
	if err != nil || kept.Inspections[0].Agent == nil || kept.Inspections[0].Agent.ID != sizeAgentID || rows(ctx, t, db, `SELECT COUNT(*) FROM board_claims WHERE item_id = ?`, same) != 0 {
		t.Fatalf("same agent %v %+v", err, kept)
	}
}

func inspectingItem(ctx context.Context, t *testing.T, db *sql.DB, users *directory, arts *artifacts.Service, station string) string {
	t.Helper()
	id := placeItem(ctx, t, db, users, station, "in_progress")
	if _, err := arts.Create(ctx, id, artifacts.Input{UserID: "user-ada", Content: "v1"}); err != nil {
		t.Fatal(err)
	}
	var status string
	if err := db.QueryRowContext(ctx, `SELECT status FROM board_items WHERE id = ?`, id).Scan(&status); err != nil || status != "inspecting" {
		t.Fatalf("status %v %s", err, status)
	}
	return id
}
