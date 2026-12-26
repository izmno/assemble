package store_test

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Izmno/assemble/pkg/item"                          // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/artifacts" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items"     // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/review"    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/stations"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/store"     // pragma: allowlist secret
)

func TestMySQLInspections(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	const ada, grace = "user-ada", "user-grace"
	const station, next = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	users := &directory{names: map[string]string{ada: "Ada", grace: "Grace"}}
	created, err := items.New(store.NewMySQL(db), users).Create(ctx, grace, item.Input{Title: "Dark mode"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, `UPDATE board_items SET station_id = ?, status = 'in_progress' WHERE id = ?`, station, created.ID); err != nil {
		t.Fatal(err)
	}
	arts := artifacts.New(store.NewArtifacts(db), users)
	arts.SetDocs(&stubDocs{})
	pass := artifacts.InspectionInput{UserID: ada, Kind: artifacts.KindHuman, Verdict: artifacts.VerdictPass}
	if _, err = arts.Inspect(ctx, created.ID, 1, pass); !errors.Is(err, artifacts.ErrNotInspectable) || qInt(ctx, t, db, `SELECT COUNT(*) FROM board_inspections WHERE item_id = ?`, created.ID) != 0 || qInt(ctx, t, db, `SELECT COUNT(*) FROM board_messages WHERE item_id = ?`, created.ID) != 0 {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"sendBack":"none","inspector":{"enabled":true,"blocksApproval":true,"instructions":""}}`)
	}))
	t.Cleanup(srv.Close)
	arts.SetStations(stations.New(srv.URL))
	start := time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC)
	var n int
	arts.SetClock(func() time.Time {
		n++
		return start.Add(time.Duration(n) * time.Millisecond)
	})
	submitted, err := arts.Create(ctx, created.ID, artifacts.Input{UserID: ada, Content: "v1"})
	status, changed := itemTimes(ctx, t, db, created.ID)
	if err != nil || len(submitted.Inspections) != 0 || status != artifacts.StatusInspecting || !changed.Equal(submitted.CreatedAt) {
		t.Fatalf("%v %s %s", err, status, changed)
	}
	if _, err = arts.Inspect(ctx, created.ID, 9, pass); !errors.Is(err, artifacts.ErrNotFound) || qInt(ctx, t, db, `SELECT COUNT(*) FROM board_inspections WHERE item_id = ?`, created.ID) != 0 {
		t.Fatal(err)
	}
	summary := "  ship it  "
	got, err := arts.Inspect(ctx, created.ID, 1, artifacts.InspectionInput{
		UserID: ada, Kind: artifacts.KindHuman, Verdict: artifacts.VerdictFindings, Summary: &summary,
		Findings: []artifacts.Finding{{Text: " leak ", Severity: artifacts.SeverityMajor}, {Text: " nit ", Severity: artifacts.SeverityMinor}},
	})
	status, changed = itemTimes(ctx, t, db, created.ID)
	var body, raw string
	var major int
	_ = db.QueryRowContext(ctx, `SELECT body FROM board_messages WHERE item_id = ?`, created.ID).Scan(&body)
	_ = db.QueryRowContext(ctx, `SELECT findings, major_findings FROM board_inspections WHERE item_id = ?`, created.ID).Scan(&raw, &major)
	if err != nil || status != "awaiting_review" || !changed.Equal(got.Inspections[0].At) || body != "Inspection of v1 (human): findings.\n\nship it\n\n- major: leak\n- minor: nit" || major != 1 || strings.Index(raw, "leak") > strings.Index(raw, "nit") {
		t.Fatalf("%v %s %s", err, status, body)
	}
	revs := review.New(store.NewReviews(db), users, staticLine{ids: []string{station, next}, insp: stations.Inspector{Enabled: true, BlocksApproval: true}})
	if _, err = revs.Decide(ctx, created.ID, review.Input{UserID: ada, Decision: review.DecisionApprove}); !errors.Is(err, review.ErrInspectionBlocking) || decisionCount(ctx, t, db) != 0 {
		t.Fatal(err)
	}
	second, err := arts.Inspect(ctx, created.ID, 1, artifacts.InspectionInput{UserID: grace, Kind: artifacts.KindAgent, Verdict: artifacts.VerdictFindings, Findings: []artifacts.Finding{{Text: "gap", Severity: artifacts.SeverityMajor}}})
	_, later := itemTimes(ctx, t, db, created.ID)
	if err != nil || len(second.Inspections) != 2 || second.Inspections[0].UserID != ada || second.Inspections[1].UserID != grace || !later.Equal(changed) || qInt(ctx, t, db, `SELECT COUNT(*) FROM board_inspections WHERE item_id = ? AND superseded_at IS NULL AND major_findings > 0`, created.ID) != 2 {
		t.Fatal(err)
	}
	kept := qInt(ctx, t, db, `SELECT COUNT(*) FROM board_inspections WHERE item_id = ?`, created.ID)
	if _, err = db.ExecContext(ctx, `UPDATE board_artifacts SET status = 'superseded' WHERE item_id = ?`, created.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = arts.Inspect(ctx, created.ID, 1, pass); !errors.Is(err, artifacts.ErrNotInspectable) || qInt(ctx, t, db, `SELECT COUNT(*) FROM board_inspections WHERE item_id = ?`, created.ID) != kept {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, `UPDATE board_artifacts SET status = 'current' WHERE item_id = ?`, created.ID); err != nil {
		t.Fatal(err)
	}
	again, err := arts.Inspect(ctx, created.ID, 1, pass)
	if err != nil || again.Inspections[0].UserID != grace || qInt(ctx, t, db, `SELECT COUNT(*) FROM board_inspections WHERE item_id = ?`, created.ID) != kept+1 || qInt(ctx, t, db, `SELECT COUNT(*) FROM board_inspections WHERE item_id = ? AND superseded_at IS NULL AND major_findings > 0`, created.ID) != 1 {
		t.Fatal(err)
	}
	raceInspections(ctx, t, db, seedAwaiting(ctx, t, db, revA))
}

func raceInspections(ctx context.Context, t *testing.T, db *sql.DB, id string) {
	t.Helper()
	svc := artifacts.New(store.NewArtifacts(db), &directory{names: map[string]string{revAda: "Ada"}})
	svc.SetDocs(&stubDocs{})
	var wg sync.WaitGroup
	start := make(chan struct{})
	var mu sync.Mutex
	okN, other := 0, error(nil)
	in := artifacts.InspectionInput{UserID: revAda, Kind: artifacts.KindHuman, Verdict: artifacts.VerdictPass}
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := svc.Inspect(ctx, id, 1, in)
			mu.Lock()
			okN++
			if err != nil {
				other, okN = err, okN-1
			}
			mu.Unlock()
		}()
	}
	close(start)
	wg.Wait()
	active := qInt(ctx, t, db, `SELECT COUNT(*) FROM board_inspections WHERE item_id = ? AND superseded_at IS NULL`, id)
	if okN != 8 || other != nil || active != 1 || qInt(ctx, t, db, `SELECT COUNT(*) FROM board_inspections WHERE item_id = ?`, id) != 8 || qInt(ctx, t, db, `SELECT COUNT(*) FROM board_messages WHERE item_id = ?`, id) != 8 {
		t.Fatalf("ok %d err %v active %d", okN, other, active)
	}
}

func itemTimes(ctx context.Context, t *testing.T, db *sql.DB, id string) (string, time.Time) {
	t.Helper()
	var status string
	var changed time.Time
	if err := db.QueryRowContext(ctx, `SELECT status, status_changed_at FROM board_items WHERE id = ?`, id).Scan(&status, &changed); err != nil {
		t.Fatal(err)
	}
	return status, changed.UTC()
}

func qInt(ctx context.Context, t *testing.T, db *sql.DB, query string, arg string) int {
	t.Helper()
	var n int
	if err := db.QueryRowContext(ctx, query, arg).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
