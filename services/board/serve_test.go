package board_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/google/uuid"
	tcmysql "github.com/testcontainers/testcontainers-go/modules/mysql"

	"github.com/Izmno/groundwork/app" // pragma: allowlist secret

	"github.com/Izmno/assemble/pkg/runtime"                   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board"                // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/store" // pragma: allowlist secret
)

var boardDSN string

func TestMain(m *testing.M) {
	boardDSN = os.Getenv("BOARD_TEST_DSN")
	if boardDSN != "" {
		_ = os.Unsetenv("BOARD_TEST_DSN")
		if err := ensureServeDB(boardDSN); err != nil {
			fmt.Fprintf(os.Stderr, "serve db: %v\n", err)
			os.Exit(1)
		}
		os.Exit(m.Run())
	}
	if _, err := exec.LookPath("docker"); err != nil {
		os.Exit(m.Run())
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	mysqlC, err := tcmysql.Run(ctx, "mysql:8.4",
		tcmysql.WithDatabase("assemble"),
		tcmysql.WithUsername("assemble"),
		tcmysql.WithPassword("assemble"),
	)
	if err != nil {
		fmt.Fprintf(os.Stderr, "mysql: %v\n", err)
		os.Exit(1)
	}
	boardDSN, err = mysqlC.ConnectionString(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "dsn: %v\n", err)
		_ = mysqlC.Terminate(context.Background())
		os.Exit(1)
	}
	_ = os.Unsetenv("BOARD_TEST_DSN")
	if err := ensureServeDB(boardDSN); err != nil {
		fmt.Fprintf(os.Stderr, "serve db: %v\n", err)
		_ = mysqlC.Terminate(context.Background())
		os.Exit(1)
	}
	code := m.Run()
	_ = mysqlC.Terminate(context.Background())
	os.Exit(code)
}

func TestStandaloneRequiresArtifactsURL(t *testing.T) {
	t.Setenv("BOARD_DB_DSN", "assemble:assemble@tcp(127.0.0.1:3306)/assemble?parseTime=true")
	t.Setenv("BOARD_ACCOUNTS_BASE_URL", "http://accounts.example.com")
	t.Setenv("BOARD_STATIONS_BASE_URL", "")
	t.Setenv("BOARD_LOG_LEVEL", "error")
	t.Setenv("BOARD_ARTIFACTS_BASE_URL", "")
	a := app.New(app.WithoutSignals(), app.WithStopTimeout(2*time.Second))
	_, err := board.Mount(context.Background(), a, runtime.Deps{})
	if err == nil || !strings.Contains(err.Error(), "BOARD_ARTIFACTS_BASE_URL") {
		t.Fatalf("%v", err)
	}
	for _, raw := range []string{"artifacts:8080", "ftp://artifacts", "/artifacts"} {
		t.Setenv("BOARD_ARTIFACTS_BASE_URL", raw)
		a = app.New(app.WithoutSignals(), app.WithStopTimeout(2*time.Second))
		_, err = board.Mount(context.Background(), a, runtime.Deps{})
		if err == nil || !strings.Contains(err.Error(), "BOARD_ARTIFACTS_BASE_URL") {
			t.Fatalf("%s: %v", raw, err)
		}
	}
}

func TestStandaloneAcceptsArtifactsURL(t *testing.T) {
	requireBoardDB(t)
	setBoardEnv(t, "http://artifacts.example.com")
	a := app.New(app.WithoutSignals(), app.WithStopTimeout(2*time.Second))
	h, err := board.Mount(context.Background(), a, runtime.Deps{})
	if err != nil || h == nil {
		t.Fatal(err)
	}
}

func TestAllInOneSubmitWithoutArtifactsURL(t *testing.T) {
	requireBoardDB(t)
	t.Setenv("BOARD_DB_DSN", boardDSN)
	t.Setenv("BOARD_ACCOUNTS_BASE_URL", "")
	t.Setenv("BOARD_ARTIFACTS_BASE_URL", "ftp://ignored")
	t.Setenv("BOARD_STATIONS_BASE_URL", "")
	t.Setenv("BOARD_LOG_LEVEL", "error")

	handlers := map[string]http.Handler{
		runtime.Accounts: fakeAccounts(),
	}
	deps := runtime.Deps{Handlers: handlers}
	a := app.New(app.WithoutSignals(), app.WithStopTimeout(2*time.Second))
	h, err := board.Mount(context.Background(), a, deps)
	if err != nil {
		t.Fatal(err)
	}

	itemID := createItem(t, h)
	placeItem(t, itemID)

	var stored string
	var user string
	artifactID := uuid.NewString()
	handlers["artifacts"] = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/v1/artifacts/"+artifactID+"/versions/1/raw" {
			w.Header().Set("Content-Type", "text/markdown")
			_, _ = io.WriteString(w, stored)
			return
		}
		if r.Method != http.MethodPost || r.URL.Path != "/v1/artifacts" {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		user = r.Header.Get("X-User-Id")
		var body struct {
			Content string `json:"content"`
			TypeID  string `json:"typeId"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		stored = body.Content
		if body.TypeID != "" {
			t.Errorf("typeId %q", body.TypeID)
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"id":"`+artifactID+`","version":1}`)
	})

	status, raw := postJSON(t, h, "/v1/items/"+itemID+"/artifacts", `{"userId":"user-ada","content":"  all-in-one  "}`)
	if status != http.StatusCreated || stored != "  all-in-one  " || user != "user-ada" || !strings.Contains(raw, `"artifactId"`) {
		t.Fatalf("%d stored %q user %q %s", status, stored, user, raw)
	}

	status, raw = getJSON(t, h, "/v1/items/"+itemID+"/artifacts")
	if status != http.StatusOK || strings.Contains(raw, "all-in-one") {
		t.Fatalf("list %d %s", status, raw)
	}
	status, raw = getJSON(t, h, "/v1/items/"+itemID+"/artifacts/1?stationId="+stationID)
	if status != http.StatusOK || !strings.Contains(raw, `"content":"  all-in-one  "`) {
		t.Fatalf("get %d %s", status, raw)
	}
	delete(handlers, "artifacts")
	status, raw = getJSON(t, h, "/v1/items/"+itemID+"/artifacts/1?stationId="+stationID)
	if status != http.StatusServiceUnavailable || !strings.Contains(raw, `"storage_unavailable"`) {
		t.Fatalf("missing artifacts %d %s", status, raw)
	}
}

func TestStandaloneSubmitUnavailable(t *testing.T) {
	requireBoardDB(t)
	accounts := httptest.NewServer(fakeAccounts())
	t.Cleanup(accounts.Close)
	t.Setenv("BOARD_DB_DSN", boardDSN)
	t.Setenv("BOARD_ACCOUNTS_BASE_URL", accounts.URL)
	t.Setenv("BOARD_ARTIFACTS_BASE_URL", "http://127.0.0.1:1")
	t.Setenv("BOARD_STATIONS_BASE_URL", "")
	t.Setenv("BOARD_LOG_LEVEL", "error")
	a := app.New(app.WithoutSignals(), app.WithStopTimeout(2*time.Second))
	h, err := board.Mount(context.Background(), a, runtime.Deps{})
	if err != nil {
		t.Fatal(err)
	}
	itemID := createItem(t, h)
	placeItem(t, itemID)
	status, raw := postJSON(t, h, "/v1/items/"+itemID+"/artifacts", `{"userId":"user-ada","content":"secret-body"}`)
	if status != http.StatusServiceUnavailable || !strings.Contains(raw, `"storage_unavailable"`) || strings.Contains(raw, "secret-body") {
		t.Fatalf("%d %s", status, raw)
	}
}

const stationID = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"

func setBoardEnv(t *testing.T, artifactsURL string) {
	t.Helper()
	requireBoardDB(t)
	t.Setenv("BOARD_DB_DSN", boardDSN)
	t.Setenv("BOARD_ACCOUNTS_BASE_URL", "http://accounts.example.com")
	t.Setenv("BOARD_ARTIFACTS_BASE_URL", artifactsURL)
	t.Setenv("BOARD_STATIONS_BASE_URL", "")
	t.Setenv("BOARD_LOG_LEVEL", "error")
}

func ensureServeDB(dsn string) error {
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil {
		return err
	}
	admin := *cfg
	admin.DBName = ""
	db, err := sql.Open("mysql", admin.FormatDSN())
	if err != nil {
		return err
	}
	defer db.Close()
	if _, err := db.Exec("CREATE DATABASE IF NOT EXISTS assemble_board"); err != nil {
		return nil
	}
	cfg.DBName = "assemble_board"
	boardDSN = cfg.FormatDSN()
	return nil
}

func requireBoardDB(t *testing.T) {
	t.Helper()
	if boardDSN == "" {
		t.Skip("docker or BOARD_TEST_DSN is required")
	}
}

func fakeAccounts() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"users":[{"id":"user-ada","displayName":"Ada","email":"ada@example.com","createdAt":"2026-12-12T08:00:00Z"}]}`)
	})
}

func createItem(t *testing.T, h http.Handler) string {
	t.Helper()
	status, raw := postJSON(t, h, "/v1/items", `{"userId":"user-ada","title":"Refs"}`)
	if status != http.StatusCreated {
		t.Fatalf("create %d %s", status, raw)
	}
	var item struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(raw), &item); err != nil || item.ID == "" {
		t.Fatalf("%v %s", err, raw)
	}
	return item.ID
}

func placeItem(t *testing.T, itemID string) {
	t.Helper()
	db, err := store.Open(boardDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`UPDATE board_items SET station_id = ?, status = 'in_progress' WHERE id = ?`, stationID, itemID); err != nil {
		t.Fatal(err)
	}
}

func postJSON(t *testing.T, h http.Handler, path, body string) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

func getJSON(t *testing.T, h http.Handler, path string) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec.Code, rec.Body.String()
}
