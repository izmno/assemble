package store_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/board/internal/httpapi"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items"    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/projects" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/store"    // pragma: allowlist secret
)

func TestBD_RUL_MySQLMigrationCreatesHistoryTable(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	if version, dirty := migrationVersion(ctx, t, db); version != 29 || dirty {
		t.Fatalf("version %d dirty %v", version, dirty)
	}
	if schemaCount(ctx, t, db, `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = DATABASE() AND table_name = 'board_project_rules_revisions'`) != 1 {
		t.Fatal("missing table")
	}
	if err := store.Steps(testDSN, -1); err != nil {
		t.Fatal(err)
	}
	if version, dirty := migrationVersion(ctx, t, db); version != 28 || dirty || schemaCount(ctx, t, db, `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = DATABASE() AND table_name = 'board_project_rules_revisions'`) != 0 {
		t.Fatalf("down %d dirty %v", version, dirty)
	}
}

func TestBD_RUL_04_MySQLKeepsEverySavedText(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	svc := projects.New(store.NewProjects(db))
	created, err := svc.Create(ctx, "KeepTexts", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	st := store.NewProjects(db)
	caller := "435e0000-0000-4000-8000-000000000001"
	for i := 1; i <= 105; i++ {
		got, err := st.PutRules(ctx, created.ID, fmt.Sprintf("rev-%d", i), i-1, &caller)
		if err != nil || got.Revision != i {
			t.Fatalf("save %d %v %+v", i, err, got)
		}
	}
	if n := schemaCount(ctx, t, db, `SELECT COUNT(*) FROM board_project_rules_revisions WHERE project_id = '`+created.ID+`'`); n != 105 {
		t.Fatalf("stored %d", n)
	}
	var text string
	if err := db.QueryRowContext(ctx, `SELECT rules FROM board_project_rules_revisions WHERE project_id = ? AND revision = 1`, created.ID).Scan(&text); err != nil || text != "rev-1" {
		t.Fatalf("oldest %v %q", err, text)
	}
	if err := db.QueryRowContext(ctx, `SELECT rules FROM board_project_rules_revisions WHERE project_id = ? AND revision = 5`, created.ID).Scan(&text); err != nil || text != "rev-5" {
		t.Fatalf("fifth %v %q", err, text)
	}
	hist, err := st.ListRulesHistory(ctx, created.ID)
	if err != nil || len(hist) != 100 || hist[0].Revision != 105 || hist[99].Revision != 6 {
		t.Fatalf("list %v %+v", err, hist)
	}
	for _, entry := range hist {
		if entry.Rules != "" {
			t.Fatalf("list loaded text %+v", entry)
		}
	}
}

func TestBD_RUL_05_MySQLUpgradeSeedsCurrentRules(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	if err := store.Steps(testDSN, -1); err != nil {
		t.Fatal(err)
	}
	if version, dirty := migrationVersion(ctx, t, db); version != 28 || dirty {
		t.Fatalf("before %d dirty %v", version, dirty)
	}
	const kept = "11111111-1111-4111-8111-111111111111"
	const empty = "22222222-2222-4222-8222-222222222222"
	savedAt := time.Date(2026, 12, 20, 10, 0, 0, 123456000, time.UTC)
	if _, err := db.ExecContext(ctx, `
		INSERT INTO board_projects (id, name, description, line_id, created_at)
		VALUES (?, 'Kept', NULL, NULL, '2026-12-11 12:00:00.000000'),
		       (?, 'Empty', NULL, NULL, '2026-12-11 12:00:00.000000')`, kept, empty); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO board_project_rules (project_id, rules, revision, updated_at)
		VALUES (?, 'kept rules', 3, ?)`, kept, savedAt); err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	if version, dirty := migrationVersion(ctx, t, db); version != 29 || dirty {
		t.Fatalf("up %d dirty %v", version, dirty)
	}

	st := store.NewProjects(db)
	hist, err := st.ListRulesHistory(ctx, kept)
	if err != nil || len(hist) != 1 || hist[0].Revision != 3 || hist[0].SavedBy != nil || !hist[0].SavedAt.Equal(savedAt) {
		t.Fatalf("seeded %v %+v", err, hist)
	}
	var text string
	var savedBy sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT rules, saved_by FROM board_project_rules_revisions WHERE project_id = ? AND revision = 3`, kept).Scan(&text, &savedBy); err != nil || text != "kept rules" || savedBy.Valid {
		t.Fatalf("stored %v %q %v", err, text, savedBy)
	}
	emptyHist, err := st.ListRulesHistory(ctx, empty)
	if err != nil || len(emptyHist) != 0 {
		t.Fatalf("empty %v %+v", err, emptyHist)
	}

	users := &directory{names: map[string]string{}}
	srv := httptest.NewServer(httpapi.Router(httpapi.New(items.New(store.NewMySQL(db), users), nil, nil, nil, nil, nil, nil).WithProjects(projects.New(st))))
	t.Cleanup(srv.Close)
	status, raw := callBoard(t, srv, http.MethodGet, "/v1/projects/"+kept+"/rules/history")
	var body struct {
		Revisions []struct {
			Revision int     `json:"revision"`
			SavedBy  *string `json:"savedBy"`
			SavedAt  string  `json:"savedAt"`
		} `json:"revisions"`
	}
	if status != http.StatusOK || json.Unmarshal([]byte(raw), &body) != nil || len(body.Revisions) != 1 || body.Revisions[0].Revision != 3 || body.Revisions[0].SavedBy != nil {
		t.Fatalf("http %d %s", status, raw)
	}
	gotAt, err := time.Parse(time.RFC3339Nano, body.Revisions[0].SavedAt)
	if err != nil || !gotAt.Equal(savedAt) {
		t.Fatalf("savedAt %s %v", body.Revisions[0].SavedAt, err)
	}
	status, raw = callBoard(t, srv, http.MethodGet, "/v1/projects/"+empty+"/rules/history")
	if status != http.StatusOK || strings.TrimSpace(raw) != `{"revisions":[]}` {
		t.Fatalf("empty http %d %s", status, raw)
	}
}

func TestBD_RUL_MySQLSaveAndHistoryAreAtomic(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	svc := projects.New(store.NewProjects(db))
	created, err := svc.Create(ctx, "RaceHistory", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	st := store.NewProjects(db)
	start := make(chan struct{})
	var wg sync.WaitGroup
	errs := make([]error, 2)
	texts := []string{"one", "two"}
	callers := []string{"435e0000-0000-4000-8000-000000000001", "435e0000-0000-4000-8000-000000000002"}
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			_, errs[i] = st.PutRules(ctx, created.ID, texts[i], 0, &callers[i])
		}(i)
	}
	close(start)
	wg.Wait()
	var ok, stale int
	for _, err := range errs {
		switch {
		case err == nil:
			ok++
		case errors.Is(err, projects.ErrStaleRevision):
			stale++
		default:
			t.Fatalf("err %v", err)
		}
	}
	if ok != 1 || stale != 1 {
		t.Fatalf("ok %d stale %d errs %v", ok, stale, errs)
	}
	if n := schemaCount(ctx, t, db, `SELECT COUNT(*) FROM board_project_rules_revisions WHERE project_id = '`+created.ID+`'`); n != 1 {
		t.Fatalf("history rows %d", n)
	}
	hist, err := st.ListRulesHistory(ctx, created.ID)
	got, getErr := st.GetRules(ctx, created.ID)
	if err != nil || getErr != nil || got.Revision != 1 || len(hist) != 1 || hist[0].Revision != 1 || hist[0].SavedBy == nil {
		t.Fatalf("winner %v %v %+v %+v", err, getErr, got, hist)
	}
}

func TestBD_RUL_MySQLNoopStaleAndMissingDoNotWriteHistory(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	svc := projects.New(store.NewProjects(db))
	created, err := svc.Create(ctx, "NoopHistory", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	st := store.NewProjects(db)
	if _, err := st.PutRules(ctx, created.ID, "hello", 0, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := st.PutRules(ctx, created.ID, "hello", 1, nil); err != nil {
		t.Fatal(err)
	}
	if n := schemaCount(ctx, t, db, `SELECT COUNT(*) FROM board_project_rules_revisions WHERE project_id = '`+created.ID+`'`); n != 1 {
		t.Fatalf("noop wrote %d", n)
	}
	if _, err := st.PutRules(ctx, created.ID, "other", 0, nil); !errors.Is(err, projects.ErrStaleRevision) {
		t.Fatalf("stale %v", err)
	}
	if n := schemaCount(ctx, t, db, `SELECT COUNT(*) FROM board_project_rules_revisions WHERE project_id = '`+created.ID+`'`); n != 1 {
		t.Fatalf("stale wrote %d", n)
	}
	if _, err := st.ListRulesHistory(ctx, "00000000-0000-4000-8000-000000000099"); !errors.Is(err, projects.ErrNotFound) {
		t.Fatalf("missing %v", err)
	}
}

func TestBRD_RHIST_MySQLReadsKeptRulesText(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	svc := projects.New(store.NewProjects(db))
	created, err := svc.Create(ctx, "ReadKept", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	st := store.NewProjects(db)
	spaced := "  keep spaces\nand newlines  "
	if _, err := st.PutRules(ctx, created.ID, spaced, 0, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := st.PutRules(ctx, created.ID, "", 1, nil); err != nil {
		t.Fatal(err)
	}
	for i := 3; i <= 130; i++ {
		if _, err := st.PutRules(ctx, created.ID, fmt.Sprintf("rev-%d", i), i-1, nil); err != nil {
			t.Fatalf("save %d %v", i, err)
		}
	}
	got, err := st.GetRulesHistoryRevision(ctx, created.ID, 1)
	if err != nil || got.Rules != spaced || got.Revision != 1 {
		t.Fatalf("rev1 %v %+v", err, got)
	}
	got, err = st.GetRulesHistoryRevision(ctx, created.ID, 2)
	if err != nil || got.Rules != "" || got.Revision != 2 {
		t.Fatalf("empty %v %+v", err, got)
	}
	got, err = st.GetRulesHistoryRevision(ctx, created.ID, 130)
	if err != nil || got.Rules != "rev-130" || got.Revision != 130 {
		t.Fatalf("current %v %+v", err, got)
	}
	for _, revision := range []int{0, -1, 131} {
		if _, err := st.GetRulesHistoryRevision(ctx, created.ID, revision); !errors.Is(err, projects.ErrNotFound) {
			t.Fatalf("revision %d %v", revision, err)
		}
	}
	if _, err := st.GetRulesHistoryRevision(ctx, "00000000-0000-4000-8000-000000000099", 1); !errors.Is(err, projects.ErrNotFound) {
		t.Fatalf("missing project %v", err)
	}

	users := &directory{names: map[string]string{}}
	srv := httptest.NewServer(httpapi.Router(httpapi.New(items.New(store.NewMySQL(db), users), nil, nil, nil, nil, nil, nil).WithProjects(projects.New(st))))
	t.Cleanup(srv.Close)
	status, raw := callBoard(t, srv, http.MethodGet, "/v1/projects/"+created.ID+"/rules/history/1")
	var body struct {
		Rules    string `json:"rules"`
		Revision int    `json:"revision"`
	}
	if status != http.StatusOK || json.Unmarshal([]byte(raw), &body) != nil || body.Rules != spaced || body.Revision != 1 {
		t.Fatalf("http %d %s", status, raw)
	}
}

func callBoard(t *testing.T, srv *httptest.Server, method, path string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(method, srv.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, string(raw)
}
