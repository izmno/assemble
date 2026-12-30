package store_test

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/Izmno/assemble/pkg/item"                          // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/artifacts" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/claims"    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items"     // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/stations"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/store"     // pragma: allowlist secret
)

func TestMySQLClaims(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	if err := store.Steps(testDSN, -18); err != nil {
		t.Fatal(err)
	}
	if schemaCount(ctx, t, db, `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = DATABASE() AND table_name = 'board_claims'`) != 0 {
		t.Fatal("down")
	}
	if err := store.Migrate(testDSN); err != nil || schemaCount(ctx, t, db, `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = DATABASE() AND table_name = 'board_claims'`) != 1 {
		t.Fatal(err)
	}
	const ada, grace, station = "user-ada", "user-grace", "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	users := &directory{names: map[string]string{ada: "Ada", grace: "Grace"}}
	now := time.Now().UTC().Truncate(time.Microsecond).Add(time.Hour)
	svc := claims.New(store.NewClaims(db), users, onStations{})
	svc.SetClock(func() time.Time { return now })
	arts := artifacts.New(store.NewArtifacts(db), users)
	arts.SetDocs(&stubDocs{})
	id := placeItem(ctx, t, db, users, station, "in_progress")
	if _, err := svc.Claim(ctx, id, claims.RoleBuilder, ada, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Claim(ctx, id, claims.RoleBuilder, grace, nil); !errors.Is(err, claims.ErrAlreadyClaimed) {
		t.Fatal(err)
	}
	if _, err := arts.Create(ctx, id, artifacts.Input{UserID: grace, Content: "no"}); !errors.Is(err, artifacts.ErrAlreadyClaimed) || rows(ctx, t, db, `SELECT COUNT(*) FROM board_artifacts WHERE item_id = ?`, id) != 0 {
		t.Fatal(err)
	}
	blocked := placeItem(ctx, t, db, users, station, "done")
	putClaim(ctx, t, db, blocked, station, ada, now.Add(time.Hour))
	if _, err := arts.Create(ctx, blocked, artifacts.Input{UserID: grace, Content: "no"}); !errors.Is(err, artifacts.ErrNotAccepting) || rows(ctx, t, db, `SELECT COUNT(*) FROM board_claims WHERE item_id = ?`, blocked) != 1 {
		t.Fatal(err)
	}
	if _, err := arts.Create(ctx, id, artifacts.Input{UserID: ada, Content: "yes"}); err != nil || rows(ctx, t, db, `SELECT COUNT(*) FROM board_claims WHERE item_id = ?`, id) != 0 {
		t.Fatal(err)
	}
	if _, err := svc.Claim(ctx, id, claims.RoleInspector, ada, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := arts.Inspect(ctx, id, 2, artifacts.InspectionInput{UserID: grace, Kind: "human", Verdict: "pass"}); !errors.Is(err, artifacts.ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := arts.Inspect(ctx, id, 1, artifacts.InspectionInput{UserID: grace, Kind: "human", Verdict: "pass"}); !errors.Is(err, artifacts.ErrAlreadyClaimed) || rows(ctx, t, db, `SELECT COUNT(*) FROM board_inspections WHERE item_id = ?`, id) != 0 {
		t.Fatal(err)
	}
	if _, err := arts.Inspect(ctx, id, 1, artifacts.InspectionInput{UserID: ada, Kind: "human", Verdict: "pass"}); err != nil || rows(ctx, t, db, `SELECT COUNT(*) FROM board_claims WHERE item_id = ?`, id) != 0 {
		t.Fatal(err)
	}
	open := placeItem(ctx, t, db, users, station, "in_progress")
	putClaim(ctx, t, db, open, station, ada, now.Add(time.Hour))
	if _, err := arts.Inspect(ctx, open, 1, artifacts.InspectionInput{UserID: grace, Kind: "human", Verdict: "pass"}); !errors.Is(err, artifacts.ErrNotInspectable) {
		t.Fatal(err)
	}
	race := placeItem(ctx, t, db, users, station, "in_progress")
	var wg sync.WaitGroup
	start := make(chan struct{})
	var mu sync.Mutex
	okN, deny := 0, 0
	var other error
	for _, user := range []string{ada, grace} {
		wg.Add(1)
		go func(user string) {
			defer wg.Done()
			<-start
			_, err := svc.Claim(ctx, race, claims.RoleBuilder, user, nil)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				okN++
			case errors.Is(err, claims.ErrAlreadyClaimed):
				deny++
			case other == nil:
				other = err
			}
		}(user)
	}
	close(start)
	wg.Wait()
	if okN != 1 || deny != 1 || other != nil {
		t.Fatalf("ok %d deny %d err %v", okN, deny, other)
	}
}

func TestMySQLClaimAgent(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	if err := store.Steps(testDSN, -4); err != nil {
		t.Fatal(err)
	}
	if schemaCount(ctx, t, db, `SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = 'board_claims' AND column_name = 'agent_id'`) != 0 {
		t.Fatal("agent_id present before upgrade")
	}
	const ada, station = "user-ada", "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	users := &directory{names: map[string]string{ada: "Ada"}}
	id := placeItem(ctx, t, db, users, station, "in_progress")
	exp := time.Now().UTC().Truncate(time.Microsecond).Add(time.Hour)
	putClaim(ctx, t, db, id, station, ada, exp)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	if schemaCount(ctx, t, db, `SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = 'board_claims' AND column_name IN ('agent_id','agent_name')`) != 2 {
		t.Fatal("agent columns missing")
	}
	svc := claims.New(store.NewClaims(db), users, namedStations{agents: []stations.Agent{
		{ID: "7a10aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", Name: "Proposal writer"},
		{ID: "7a10bbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb", Name: "Spec writer"},
	}})
	got, err := svc.Active(ctx, []claims.State{{ID: id, Status: "in_progress", StationID: claimStrPtr(station)}})
	if err != nil || got[id].Agent != nil || got[id].By != "Ada" {
		t.Fatalf("legacy %v %+v", err, got)
	}

	named := placeItem(ctx, t, db, users, station, "in_progress")
	agent := "  proposal WRITER "
	claimed, err := svc.Claim(ctx, named, claims.RoleBuilder, ada, &agent)
	if err != nil || claimed.Agent == nil || claimed.Agent.Name != "Proposal writer" {
		t.Fatalf("%v %+v", err, claimed)
	}
	var storedID, storedName sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT agent_id, agent_name FROM board_claims WHERE item_id = ?`, named).Scan(&storedID, &storedName); err != nil || storedID.String != "7a10aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa" || storedName.String != "Proposal writer" {
		t.Fatalf("stored %v %v %v", err, storedID, storedName)
	}
	svc = claims.New(store.NewClaims(db), users, namedStations{agents: []stations.Agent{
		{ID: "7a10aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", Name: "CP author"},
	}})
	got, err = svc.Active(ctx, []claims.State{{ID: named, Status: "in_progress", StationID: claimStrPtr(station)}})
	if err != nil || got[named].Agent == nil || got[named].Agent.Name != "Proposal writer" {
		t.Fatalf("snapshot %v %+v", err, got)
	}
	if err := svc.Release(ctx, named, ada); err != nil {
		t.Fatal(err)
	}
	if rows(ctx, t, db, `SELECT COUNT(*) FROM board_claims WHERE item_id = ?`, named) != 0 {
		t.Fatal("release")
	}

	race := placeItem(ctx, t, db, users, station, "in_progress")
	svc = claims.New(store.NewClaims(db), users, namedStations{agents: []stations.Agent{
		{ID: "7a10aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", Name: "Proposal writer"},
		{ID: "7a10bbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb", Name: "Spec writer"},
	}})
	var wg sync.WaitGroup
	start := make(chan struct{})
	var mu sync.Mutex
	okN, deny := 0, 0
	var other error
	for _, name := range []string{"Proposal writer", "Spec writer"} {
		wg.Add(1)
		go func(name string) {
			defer wg.Done()
			<-start
			_, err := svc.Claim(ctx, race, claims.RoleBuilder, ada, &name)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				okN++
			case errors.Is(err, claims.ErrAlreadyClaimed):
				deny++
			case other == nil:
				other = err
			}
		}(name)
	}
	close(start)
	wg.Wait()
	if okN != 1 || deny != 1 || other != nil {
		t.Fatalf("agents ok %d deny %d err %v", okN, deny, other)
	}

	if err := store.Steps(testDSN, -4); err != nil {
		t.Fatal(err)
	}
	if schemaCount(ctx, t, db, `SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = 'board_claims' AND column_name = 'agent_id'`) != 0 {
		t.Fatal("down left agent_id")
	}
}

func placeItem(ctx context.Context, t *testing.T, db *sql.DB, users *directory, station, status string) string {
	t.Helper()
	created, err := items.New(store.NewMySQL(db), users).Create(ctx, "user-ada", item.Input{Title: "Claim"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE board_items SET station_id = ?, status = ? WHERE id = ?`, station, status, created.ID); err != nil {
		t.Fatal(err)
	}
	return created.ID
}

func putClaim(ctx context.Context, t *testing.T, db *sql.DB, id, station, user string, exp time.Time) {
	t.Helper()
	if _, err := db.ExecContext(ctx, `INSERT INTO board_claims (item_id, station_id, role, claimed_by, claimed_at, expires_at) VALUES (?, ?, 'builder', ?, ?, ?)`, id, station, user, exp, exp); err != nil {
		t.Fatal(err)
	}
}

func rows(ctx context.Context, t *testing.T, db *sql.DB, query, id string) int {
	t.Helper()
	var n int
	if err := db.QueryRowContext(ctx, query, id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

type onStations struct{}

func (onStations) Line(context.Context) ([]string, error) {
	return []string{"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"}, nil
}

func (onStations) Stations(context.Context) ([]stations.Station, error) {
	return []stations.Station{{ID: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", Position: 1}}, nil
}

func (onStations) Inspector(context.Context, string) (stations.Inspector, error) {
	return stations.Inspector{Enabled: true}, nil
}

func (onStations) Agents(context.Context) ([]stations.Agent, error) {
	return nil, nil
}

type namedStations struct {
	agents []stations.Agent
}

func (n namedStations) Line(context.Context) ([]string, error) {
	return []string{"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"}, nil
}

func (n namedStations) Stations(context.Context) ([]stations.Station, error) {
	return []stations.Station{{ID: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", Position: 1}}, nil
}

func (n namedStations) Inspector(context.Context, string) (stations.Inspector, error) {
	return stations.Inspector{Enabled: true}, nil
}

func (n namedStations) Agents(context.Context) ([]stations.Agent, error) {
	return append([]stations.Agent(nil), n.agents...), nil
}

func claimStrPtr(s string) *string { return &s }
