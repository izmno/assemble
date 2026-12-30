package board_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Izmno/groundwork/app" // pragma: allowlist secret

	"github.com/Izmno/assemble/pkg/runtime"                   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board"                // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/store" // pragma: allowlist secret
)

const (
	legacyStation = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	legacyItem    = "11111111-1111-4111-8111-111111111111"
)

func TestUpgradeFrom015MovesInlineTexts(t *testing.T) {
	dsn := freshBoardDB(t)
	seed015Texts(t, dsn, 5)
	arts := newMemArtifacts(0)
	srv := httptest.NewServer(arts)
	t.Cleanup(srv.Close)
	accounts := httptest.NewServer(fakeAccounts())
	t.Cleanup(accounts.Close)

	_, stopLogs := captureStdout(t)
	h := mountStandalone(t, dsn, accounts.URL, srv.URL)
	gotLogs := stopLogs()
	if !strings.Contains(gotLogs, `"count":5`) && !strings.Contains(gotLogs, `"count": 5`) {
		t.Fatalf("log %s", gotLogs)
	}
	if arts.stores() != 5 {
		t.Fatalf("stores %d", arts.stores())
	}
	assertContentGone(t, dsn)
	status, raw := getJSON(t, h, "/v1/items/"+legacyItem+"/artifacts")
	if status != http.StatusOK || !strings.Contains(raw, `"mediaType":"text/markdown"`) || !strings.Contains(raw, `"artifactVersion":1`) || strings.Contains(raw, `"artifactId":null`) {
		t.Fatalf("list %d %s", status, raw)
	}
	status, raw = getJSON(t, h, "/v1/items/"+legacyItem+"/artifacts/1?stationId="+legacyStation)
	if status != http.StatusOK || !strings.Contains(raw, `"content":"text-1"`) || strings.Contains(raw, "artifactId") {
		t.Fatalf("get %d %s", status, raw)
	}
	for v := 2; v <= 5; v++ {
		status, raw = getJSON(t, h, fmt.Sprintf("/v1/items/%s/artifacts/%d?stationId=%s", legacyItem, v, legacyStation))
		want := fmt.Sprintf(`"content":"text-%d"`, v)
		if status != http.StatusOK || !strings.Contains(raw, want) {
			t.Fatalf("get v%d %d %s", v, status, raw)
		}
	}
}

func TestUpgradePartialFailureKeepsInlineTexts(t *testing.T) {
	dsn := freshBoardDB(t)
	seed015Texts(t, dsn, 5)
	arts := newMemArtifacts(2)
	srv := httptest.NewServer(arts)
	t.Cleanup(srv.Close)
	accounts := httptest.NewServer(fakeAccounts())
	t.Cleanup(accounts.Close)

	t.Setenv("BOARD_DB_DSN", dsn)
	t.Setenv("BOARD_ACCOUNTS_BASE_URL", accounts.URL)
	t.Setenv("BOARD_ARTIFACTS_BASE_URL", srv.URL)
	t.Setenv("BOARD_STATIONS_BASE_URL", "")
	t.Setenv("BOARD_LOG_LEVEL", "error")
	a := app.New(app.WithoutSignals(), app.WithStopTimeout(2*time.Second))
	if _, err := board.Mount(context.Background(), a, runtime.Deps{}); err == nil {
		t.Fatal("expected startup to fail")
	}
	assertInlineKept(t, dsn, 5, 2)

	arts.failAfter = 0
	_, stopLogs := captureStdout(t)
	h := mountStandalone(t, dsn, accounts.URL, srv.URL)
	gotLogs := stopLogs()
	if arts.stores() != 5 {
		t.Fatalf("stores after resume %d", arts.stores())
	}
	if !strings.Contains(gotLogs, `"count":3`) && !strings.Contains(gotLogs, `"count": 3`) {
		t.Fatalf("resume log %s", gotLogs)
	}
	assertContentGone(t, dsn)
	status, raw := getJSON(t, h, "/v1/items/"+legacyItem+"/artifacts/5?stationId="+legacyStation)
	if status != http.StatusOK || !strings.Contains(raw, `"content":"text-5"`) {
		t.Fatalf("get %d %s", status, raw)
	}
}

func TestUpgradePreservesVersionMetadataAndDecisions(t *testing.T) {
	dsn := freshBoardDB(t)
	db := openBoard(t, dsn)
	if err := store.MigrateTo(dsn, 18); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`
		INSERT INTO board_items (id, title, created_by, created_at, station_id, status, status_changed_at)
		VALUES (?, 'Kept', 'user-ada', '2026-12-20 10:00:00.000000', ?, 'awaiting_review', '2026-12-20 11:00:00.000000')`,
		legacyItem, legacyStation); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`
		INSERT INTO board_artifacts (id, item_id, station_id, version, type, status, content, created_by, created_at)
		VALUES
			('aaaaaaaa-1111-4111-8111-111111111111', ?, ?, 1, 'text', 'superseded', 'first text', 'u-1', '2026-12-20 10:00:00.000000'),
			('bbbbbbbb-1111-4111-8111-111111111111', ?, ?, 2, 'text', 'current', 'second text', 'u-2', '2026-12-20 11:00:00.000000')`,
		legacyItem, legacyStation, legacyItem, legacyStation); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`
		INSERT INTO board_decisions (id, item_id, station_id, artifact_version, decision, comment, decided_by, created_at)
		VALUES ('cccccccc-1111-4111-8111-111111111111', ?, ?, 1, 'approve', 'ship it', 'user-ada', '2026-12-20 12:00:00.000000')`,
		legacyItem, legacyStation); err != nil {
		t.Fatal(err)
	}

	arts := newMemArtifacts(0)
	srv := httptest.NewServer(arts)
	t.Cleanup(srv.Close)
	accounts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"users":[{"id":"u-1","displayName":"One","email":"one@example.com","createdAt":"2026-12-12T08:00:00Z"},{"id":"u-2","displayName":"Two","email":"two@example.com","createdAt":"2026-12-12T08:00:00Z"},{"id":"user-ada","displayName":"Ada","email":"ada@example.com","createdAt":"2026-12-12T08:00:00Z"}]}`)
	}))
	t.Cleanup(accounts.Close)
	h := mountStandalone(t, dsn, accounts.URL, srv.URL)

	assertVersionRow(t, db, "aaaaaaaa-1111-4111-8111-111111111111", 1, "superseded", "u-1", "2026-12-20 10:00:00")
	assertVersionRow(t, db, "bbbbbbbb-1111-4111-8111-111111111111", 2, "current", "u-2", "2026-12-20 11:00:00")
	var decision, comment, decidedBy string
	var version int
	if err := db.QueryRow(`SELECT artifact_version, decision, comment, decided_by FROM board_decisions WHERE id = 'cccccccc-1111-4111-8111-111111111111'`).Scan(&version, &decision, &comment, &decidedBy); err != nil {
		t.Fatal(err)
	}
	if version != 1 || decision != "approve" || comment != "ship it" || decidedBy != "user-ada" {
		t.Fatalf("decision %d %s %s %s", version, decision, comment, decidedBy)
	}
	status, raw := getJSON(t, h, "/v1/items/"+legacyItem+"/artifacts/1?stationId="+legacyStation)
	if status != http.StatusOK || !strings.Contains(raw, `"content":"first text"`) || !strings.Contains(raw, `"status":"superseded"`) || !strings.Contains(raw, `"createdBy":"One"`) {
		t.Fatalf("v1 %d %s", status, raw)
	}
	status, raw = getJSON(t, h, "/v1/items/"+legacyItem+"/artifacts/2?stationId="+legacyStation)
	if status != http.StatusOK || !strings.Contains(raw, `"content":"second text"`) || !strings.Contains(raw, `"status":"current"`) || !strings.Contains(raw, `"createdBy":"Two"`) {
		t.Fatalf("v2 %d %s", status, raw)
	}
	status, raw = getJSON(t, h, "/v1/decisions?itemId="+legacyItem)
	if status != http.StatusOK || !strings.Contains(raw, `"decision":"approve"`) || !strings.Contains(raw, `"comment":"ship it"`) {
		t.Fatalf("decisions %d %s", status, raw)
	}
}

func TestUpgradeNoopOnCurrentSchema(t *testing.T) {
	dsn := freshBoardDB(t)
	db := openBoard(t, dsn)
	if err := store.Migrate(dsn); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`
		INSERT INTO board_items (id, title, created_by, created_at, station_id, status, status_changed_at)
		VALUES (?, 'Kept', 'user-ada', '2026-12-20 10:00:00.000000', ?, 'awaiting_review', '2026-12-20 11:00:00.000000')`,
		legacyItem, legacyStation); err != nil {
		t.Fatal(err)
	}
	arts := newMemArtifacts(0)
	arts.put("11111111-aaaa-4aaa-8aaa-aaaaaaaaaaa1", "kept-1")
	arts.put("11111111-aaaa-4aaa-8aaa-aaaaaaaaaaa2", "kept-2")
	arts.put("11111111-aaaa-4aaa-8aaa-aaaaaaaaaaa3", "kept-3")
	if _, err := db.Exec(`
		INSERT INTO board_artifacts (id, item_id, station_id, version, type, status, created_by, created_at, artifact_id, artifact_version)
		VALUES
			('aaaaaaaa-1111-4111-8111-111111111111', ?, ?, 1, 'text', 'superseded', 'user-ada', '2026-12-20 10:00:00.000000', '11111111-aaaa-4aaa-8aaa-aaaaaaaaaaa1', 1),
			('bbbbbbbb-1111-4111-8111-111111111111', ?, ?, 2, 'text', 'superseded', 'user-ada', '2026-12-20 10:30:00.000000', '11111111-aaaa-4aaa-8aaa-aaaaaaaaaaa2', 1),
			('cccccccc-1111-4111-8111-111111111111', ?, ?, 3, 'text', 'current', 'user-ada', '2026-12-20 11:00:00.000000', '11111111-aaaa-4aaa-8aaa-aaaaaaaaaaa3', 1),
			('dddddddd-1111-4111-8111-111111111111', ?, ?, 4, 'text', 'superseded', 'user-ada', '2026-12-20 11:30:00.000000', NULL, NULL),
			('eeeeeeee-1111-4111-8111-111111111111', ?, ?, 5, 'text', 'outdated', 'user-ada', '2026-12-20 12:00:00.000000', NULL, NULL)`,
		legacyItem, legacyStation, legacyItem, legacyStation, legacyItem, legacyStation, legacyItem, legacyStation, legacyItem, legacyStation); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(arts)
	t.Cleanup(srv.Close)
	accounts := httptest.NewServer(fakeAccounts())
	t.Cleanup(accounts.Close)
	_, stopLogs := captureStdout(t)
	h := mountStandalone(t, dsn, accounts.URL, srv.URL)
	gotLogs := stopLogs()
	if arts.stores() != 0 {
		t.Fatalf("stores %d", arts.stores())
	}
	if !strings.Contains(gotLogs, `"count":0`) && !strings.Contains(gotLogs, `"count": 0`) {
		t.Fatalf("log %s", gotLogs)
	}
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM board_artifacts WHERE item_id = ?`, legacyItem).Scan(&n); err != nil || n != 5 {
		t.Fatalf("rows %d %v", n, err)
	}
	var lost int
	if err := db.QueryRow(`SELECT COUNT(*) FROM board_artifacts WHERE item_id = ? AND artifact_id IS NULL`, legacyItem).Scan(&lost); err != nil || lost != 2 {
		t.Fatalf("lost %d %v", lost, err)
	}
	status, raw := getJSON(t, h, "/v1/items/"+legacyItem+"/artifacts/3?stationId="+legacyStation)
	if status != http.StatusOK || !strings.Contains(raw, `"content":"kept-3"`) {
		t.Fatalf("kept %d %s", status, raw)
	}
	status, raw = getJSON(t, h, "/v1/items/"+legacyItem+"/artifacts/4?stationId="+legacyStation)
	if status != http.StatusNotFound {
		t.Fatalf("lost %d %s", status, raw)
	}
}

func TestAllInOneUpgradeMovesInlineTexts(t *testing.T) {
	dsn := freshBoardDB(t)
	seed015Texts(t, dsn, 5)
	arts := newMemArtifacts(0)
	handlers := map[string]http.Handler{
		runtime.Accounts: fakeAccounts(),
	}
	t.Setenv("BOARD_DB_DSN", dsn)
	t.Setenv("BOARD_ACCOUNTS_BASE_URL", "")
	t.Setenv("BOARD_ARTIFACTS_BASE_URL", "ftp://ignored")
	t.Setenv("BOARD_STATIONS_BASE_URL", "")
	t.Setenv("BOARD_LOG_LEVEL", "info")
	a := app.New(app.WithoutSignals(), app.WithStopTimeout(2*time.Second))
	h, err := board.Mount(context.Background(), a, runtime.Deps{Handlers: handlers})
	if err != nil {
		t.Fatal(err)
	}
	handlers["artifacts"] = arts
	status, raw := getJSON(t, h, "/v1/items/"+legacyItem+"/artifacts/1?stationId="+legacyStation)
	if status != http.StatusOK || !strings.Contains(raw, `"content":"text-1"`) {
		t.Fatalf("get %d %s", status, raw)
	}
	if arts.stores() != 5 {
		t.Fatalf("stores %d", arts.stores())
	}
	assertContentGone(t, dsn)
}

func TestUpgradeThenSubmitStoresNewText(t *testing.T) {
	dsn := freshBoardDB(t)
	seed015Texts(t, dsn, 1)
	arts := newMemArtifacts(0)
	srv := httptest.NewServer(arts)
	t.Cleanup(srv.Close)
	accounts := httptest.NewServer(fakeAccounts())
	t.Cleanup(accounts.Close)
	h := mountStandalone(t, dsn, accounts.URL, srv.URL)
	db := openBoard(t, dsn)
	if _, err := db.Exec(`UPDATE board_items SET status = 'in_progress' WHERE id = ?`, legacyItem); err != nil {
		t.Fatal(err)
	}
	status, raw := postJSON(t, h, "/v1/items/"+legacyItem+"/artifacts", `{"userId":"user-ada","content":"  after upgrade  "}`)
	if status != http.StatusCreated || !strings.Contains(raw, `"artifactId"`) {
		t.Fatalf("submit %d %s", status, raw)
	}
	status, raw = getJSON(t, h, "/v1/items/"+legacyItem+"/artifacts/2?stationId="+legacyStation)
	if status != http.StatusOK || !strings.Contains(raw, `"content":"  after upgrade  "`) {
		t.Fatalf("get %d %s", status, raw)
	}
}

func mountStandalone(t *testing.T, dsn, accountsURL, artifactsURL string) http.Handler {
	t.Helper()
	t.Setenv("BOARD_DB_DSN", dsn)
	t.Setenv("BOARD_ACCOUNTS_BASE_URL", accountsURL)
	t.Setenv("BOARD_ARTIFACTS_BASE_URL", artifactsURL)
	t.Setenv("BOARD_STATIONS_BASE_URL", "")
	t.Setenv("BOARD_LOG_LEVEL", "info")
	a := app.New(app.WithoutSignals(), app.WithStopTimeout(2*time.Second))
	h, err := board.Mount(context.Background(), a, runtime.Deps{})
	if err != nil || h == nil {
		t.Fatal(err)
	}
	return h
}

func seed015Texts(t *testing.T, dsn string, n int) {
	t.Helper()
	db := openBoard(t, dsn)
	if err := store.MigrateTo(dsn, 18); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`
		INSERT INTO board_items (id, title, created_by, created_at, station_id, status, status_changed_at)
		VALUES (?, 'Legacy', 'user-ada', '2026-12-20 10:00:00.000000', ?, 'awaiting_review', '2026-12-20 10:00:00.000000')`,
		legacyItem, legacyStation); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= n; i++ {
		status := "superseded"
		if i == n {
			status = "current"
		}
		id := fmt.Sprintf("aaaaaaaa-1111-4111-8111-%012d", i)
		if _, err := db.Exec(`
			INSERT INTO board_artifacts (id, item_id, station_id, version, type, status, content, created_by, created_at)
			VALUES (?, ?, ?, ?, 'text', ?, ?, 'user-ada', '2026-12-20 10:00:00.000000')`,
			id, legacyItem, legacyStation, i, status, fmt.Sprintf("text-%d", i)); err != nil {
			t.Fatal(err)
		}
	}
}

func freshBoardDB(t *testing.T) string {
	t.Helper()
	requireBoardDB(t)
	db := openBoard(t, boardDSN)
	if _, err := db.Exec(`DROP TABLE IF EXISTS board_project_rules_revisions, board_project_rules, board_project_lock, board_projects, board_item_flags, board_item_links, board_item_properties, board_item_revisions, board_changes, board_change_log, board_claims, board_inspections, board_decisions, board_artifacts, board_messages, board_items, items, board_schema_migrations, users`); err != nil {
		t.Fatal(err)
	}
	return boardDSN
}

func openBoard(t *testing.T, dsn string) *sql.DB {
	t.Helper()
	db, err := store.Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func assertContentGone(t *testing.T, dsn string) {
	t.Helper()
	db := openBoard(t, dsn)
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = 'board_artifacts' AND column_name = 'content'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatal("content column still present")
	}
	var missing int
	if err := db.QueryRow(`SELECT COUNT(*) FROM board_artifacts WHERE artifact_id IS NULL OR artifact_version IS NULL`).Scan(&missing); err != nil {
		t.Fatal(err)
	}
	if missing != 0 {
		t.Fatalf("unlinked %d", missing)
	}
}

func assertInlineKept(t *testing.T, dsn string, total, linked int) {
	t.Helper()
	db := openBoard(t, dsn)
	var contentCol int
	if err := db.QueryRow(`SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = 'board_artifacts' AND column_name = 'content'`).Scan(&contentCol); err != nil {
		t.Fatal(err)
	}
	if contentCol != 1 {
		t.Fatal("content column dropped")
	}
	var rows, withRef int
	if err := db.QueryRow(`SELECT COUNT(*), SUM(artifact_id IS NOT NULL) FROM board_artifacts`).Scan(&rows, &withRef); err != nil {
		t.Fatal(err)
	}
	if rows != total || withRef != linked {
		t.Fatalf("rows %d linked %d", rows, withRef)
	}
	var texts int
	if err := db.QueryRow(`SELECT COUNT(*) FROM board_artifacts WHERE content IS NOT NULL AND content <> ''`).Scan(&texts); err != nil || texts != total {
		t.Fatalf("inline texts %d %v", texts, err)
	}
}

func assertVersionRow(t *testing.T, db *sql.DB, id string, version int, status, createdBy, createdAt string) {
	t.Helper()
	var gotVersion int
	var gotStatus, gotBy string
	var gotAt time.Time
	if err := db.QueryRow(`SELECT version, status, created_by, created_at FROM board_artifacts WHERE id = ?`, id).Scan(&gotVersion, &gotStatus, &gotBy, &gotAt); err != nil {
		t.Fatal(err)
	}
	if gotVersion != version || gotStatus != status || gotBy != createdBy || gotAt.UTC().Format("2006-01-02 15:04:05") != createdAt {
		t.Fatalf("%s %d %s %s %s", id, gotVersion, gotStatus, gotBy, gotAt.UTC())
	}
}

func captureStdout(t *testing.T) (*bytes.Buffer, func() string) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	buf := &bytes.Buffer{}
	done := make(chan struct{})
	go func() {
		_, _ = io.Copy(buf, r)
		close(done)
	}()
	var once sync.Once
	stop := func() string {
		once.Do(func() {
			_ = w.Close()
			<-done
			os.Stdout = old
			_ = r.Close()
		})
		return buf.String()
	}
	t.Cleanup(func() { _ = stop() })
	return buf, stop
}

type memArtifacts struct {
	mu        sync.Mutex
	failAfter int
	n         int
	bodies    map[string]string
}

func newMemArtifacts(failAfter int) *memArtifacts {
	return &memArtifacts{failAfter: failAfter, bodies: map[string]string{}}
}

func (m *memArtifacts) put(id, content string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.bodies[id] = content
}

func (m *memArtifacts) stores() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.n
}

func (m *memArtifacts) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost && r.URL.Path == "/v1/artifacts" {
		var body struct {
			Content string `json:"content"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.failAfter > 0 && m.n >= m.failAfter {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		m.n++
		id := uuid.NewString()
		m.bodies[id] = body.Content
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"id":"`+id+`","version":1}`)
		return
	}
	if r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/artifacts/") && strings.HasSuffix(r.URL.Path, "/raw") {
		parts := strings.Split(r.URL.Path, "/")
		if len(parts) < 4 {
			http.NotFound(w, r)
			return
		}
		id := parts[3]
		m.mu.Lock()
		content, ok := m.bodies[id]
		m.mu.Unlock()
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/markdown")
		_, _ = io.WriteString(w, content)
		return
	}
	http.NotFound(w, r)
}
