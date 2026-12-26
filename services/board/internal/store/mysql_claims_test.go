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
	if err := store.Steps(testDSN, -13); err != nil {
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
	if _, err := svc.Claim(ctx, id, claims.RoleBuilder, ada); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Claim(ctx, id, claims.RoleBuilder, grace); !errors.Is(err, claims.ErrAlreadyClaimed) {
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
	if _, err := svc.Claim(ctx, id, claims.RoleInspector, ada); err != nil {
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
			_, err := svc.Claim(ctx, race, claims.RoleBuilder, user)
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

func (onStations) Inspector(context.Context, string) (stations.Inspector, error) {
	return stations.Inspector{Enabled: true}, nil
}
