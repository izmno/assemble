package gateway_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	_ "github.com/go-sql-driver/mysql"
	"github.com/testcontainers/testcontainers-go"
	tcmysql "github.com/testcontainers/testcontainers-go/modules/mysql"
)

const sessionSecret = "local-dev-session-secret-32chars!"

func TestGWSET01_GatewayStartsWithValidArtifactsSettings(t *testing.T) {
	bin := assembleBin(t)
	stack := startSplitFakes(t)
	addr := freeAddr(t)
	env := gatewayEnv(addr, stack)
	env = append(env,
		"GATEWAY_ARTIFACTS_BASE_URL=http://artifacts:8080",
		"GATEWAY_ARTIFACTS_MAX_ARTIFACT_BYTES=10485760",
	)
	startAssemble(t, bin, []string{"gateway"}, env)
	waitStatus(t, "http://"+addr+"/healthz", http.StatusOK)
}

func TestGWSET01_AllStartsWithValidArtifactsSettings(t *testing.T) {
	bin := assembleBin(t)
	dsn := mysqlDSN(t)
	issuer := startOIDC(t)
	addr := freeAddr(t)
	env := allEnv(t, addr, issuer, dsn)
	env = append(env,
		"GATEWAY_ARTIFACTS_BASE_URL=http://artifacts:8080",
		"GATEWAY_ARTIFACTS_MAX_ARTIFACT_BYTES=10485760",
	)
	startAssemble(t, bin, []string{"all"}, env)
	waitStatus(t, "http://"+addr+"/healthz", http.StatusOK)
}

func TestGWSET02_GatewayStartsWithoutArtifactsAddress(t *testing.T) {
	bin := assembleBin(t)
	stack := startSplitFakes(t)
	for _, addrValue := range []string{"", "absent"} {
		addr := freeAddr(t)
		var env []string
		for _, kv := range gatewayEnv(addr, stack) {
			if strings.HasPrefix(kv, "GATEWAY_ARTIFACTS_BASE_URL=") {
				continue
			}
			env = append(env, kv)
		}
		if addrValue != "absent" {
			env = append(env, "GATEWAY_ARTIFACTS_BASE_URL="+addrValue)
		}
		out, code := runAssemble(t, bin, []string{"gateway"}, env)
		if code == 0 {
			t.Fatalf("exit %d output %s", code, out)
		}
		if !strings.Contains(out, "GATEWAY_ARTIFACTS_BASE_URL") {
			t.Fatalf("output %s", out)
		}
		assertClosed(t, addr)
	}
}

func TestGWSET04_GatewayRefusesInvalidArtifactsAddress(t *testing.T) {
	bin := assembleBin(t)
	addr := freeAddr(t)
	out, code := runAssemble(t, bin, []string{"gateway"}, []string{
		"GATEWAY_HTTP_ADDR=" + addr,
		"GATEWAY_OIDC_ISSUER=https://auth.example.com",
		"GATEWAY_OIDC_CLIENT_ID=assemble",
		"GATEWAY_OIDC_CLIENT_SECRET=assemble-dev-secret",
		"GATEWAY_OIDC_REDIRECT_URL=https://assemble.example.com/auth/callback",
		"GATEWAY_SESSION_SECRET=" + sessionSecret,
		"GATEWAY_ACCOUNTS_BASE_URL=http://accounts:8080",
		"GATEWAY_STATIONS_BASE_URL=http://stations:8080",
		"GATEWAY_BOARD_BASE_URL=http://board:8080",
		"GATEWAY_ARTIFACTS_BASE_URL=artifacts:8080",
	})
	if code == 0 {
		t.Fatalf("exit %d output %s", code, out)
	}
	if !strings.Contains(out, "GATEWAY_ARTIFACTS_BASE_URL") {
		t.Fatalf("output %s", out)
	}
	if strings.Contains(out, "artifacts:8080") {
		t.Fatalf("printed address: %s", out)
	}
	assertClosed(t, addr)
}

func TestGWSET05_GatewayRefusesInvalidArtifactsLimit(t *testing.T) {
	bin := assembleBin(t)
	addr := freeAddr(t)
	out, code := runAssemble(t, bin, []string{"gateway"}, []string{
		"GATEWAY_HTTP_ADDR=" + addr,
		"GATEWAY_OIDC_ISSUER=https://auth.example.com",
		"GATEWAY_OIDC_CLIENT_ID=assemble",
		"GATEWAY_OIDC_CLIENT_SECRET=assemble-dev-secret",
		"GATEWAY_OIDC_REDIRECT_URL=https://assemble.example.com/auth/callback",
		"GATEWAY_SESSION_SECRET=" + sessionSecret,
		"GATEWAY_ACCOUNTS_BASE_URL=http://accounts:8080",
		"GATEWAY_STATIONS_BASE_URL=http://stations:8080",
		"GATEWAY_BOARD_BASE_URL=http://board:8080",
		"GATEWAY_ARTIFACTS_MAX_ARTIFACT_BYTES=0",
	})
	if code == 0 {
		t.Fatalf("exit %d output %s", code, out)
	}
	if !strings.Contains(out, "GATEWAY_ARTIFACTS_MAX_ARTIFACT_BYTES") {
		t.Fatalf("output %s", out)
	}
	assertClosed(t, addr)
}

func TestGWSET04And05_GatewayRefusesBothInvalidArtifactsSettings(t *testing.T) {
	bin := assembleBin(t)
	addr := freeAddr(t)
	out, code := runAssemble(t, bin, []string{"gateway"}, []string{
		"GATEWAY_HTTP_ADDR=" + addr,
		"GATEWAY_OIDC_ISSUER=https://auth.example.com",
		"GATEWAY_OIDC_CLIENT_ID=assemble",
		"GATEWAY_OIDC_CLIENT_SECRET=assemble-dev-secret",
		"GATEWAY_OIDC_REDIRECT_URL=https://assemble.example.com/auth/callback",
		"GATEWAY_SESSION_SECRET=" + sessionSecret,
		"GATEWAY_ACCOUNTS_BASE_URL=http://accounts:8080",
		"GATEWAY_STATIONS_BASE_URL=http://stations:8080",
		"GATEWAY_BOARD_BASE_URL=http://board:8080",
		"GATEWAY_ARTIFACTS_BASE_URL=artifacts:8080",
		"GATEWAY_ARTIFACTS_MAX_ARTIFACT_BYTES=0",
	})
	if code == 0 {
		t.Fatalf("exit %d output %s", code, out)
	}
	if !strings.Contains(out, "GATEWAY_ARTIFACTS_BASE_URL") || !strings.Contains(out, "GATEWAY_ARTIFACTS_MAX_ARTIFACT_BYTES") {
		t.Fatalf("output %s", out)
	}
	assertClosed(t, addr)
}

func TestGWSET04_AllRefusesInvalidArtifactsAddress(t *testing.T) {
	bin := assembleBin(t)
	dsn := mysqlDSN(t)
	addr := freeAddr(t)
	env := allEnv(t, addr, "https://auth.example.com", dsn)
	env = append(env, "GATEWAY_ARTIFACTS_BASE_URL=artifacts:8080")
	out, code := runAssemble(t, bin, []string{"all"}, env)
	if code == 0 {
		t.Fatalf("exit %d output %s", code, out)
	}
	if !strings.Contains(out, "GATEWAY_ARTIFACTS_BASE_URL") {
		t.Fatalf("output %s", out)
	}
	assertClosed(t, addr)
}

func TestGWSET06_ArtifactsSettingsDoNotChangeRequests(t *testing.T) {
	bin := assembleBin(t)
	stack := startSplitFakes(t)
	var hits atomic.Int64
	artifacts := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		hits.Add(1)
	}))
	t.Cleanup(artifacts.Close)

	addr := freeAddr(t)
	env := gatewayEnv(addr, stack)
	env = append(env,
		"GATEWAY_ARTIFACTS_BASE_URL="+artifacts.URL,
		"GATEWAY_ARTIFACTS_MAX_ARTIFACT_BYTES=1",
	)
	startAssemble(t, bin, []string{"gateway"}, env)
	waitStatus(t, "http://"+addr+"/healthz", http.StatusOK)

	body := `{"title":"12345678901234567890"}`
	req, err := http.NewRequest(http.MethodPost, "http://"+addr+"/api/items", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Requested-With", "assemble")
	req.AddCookie(&http.Cookie{Name: "assemble_session", Value: "sess"})
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create %d %s", resp.StatusCode, raw)
	}
	waitStatus(t, "http://"+addr+"/readyz", http.StatusOK)
	if hits.Load() != 0 {
		t.Fatalf("artifacts server hits %d", hits.Load())
	}
}

func TestGWSET06_DownArtifactsAddressStillStarts(t *testing.T) {
	bin := assembleBin(t)
	stack := startSplitFakes(t)
	addr := freeAddr(t)
	env := gatewayEnv(addr, stack)
	env = append(env, "GATEWAY_ARTIFACTS_BASE_URL=http://127.0.0.1:1")
	startAssemble(t, bin, []string{"gateway"}, env)
	waitStatus(t, "http://"+addr+"/readyz", http.StatusOK)
}

func TestGWSET06_AllArtifactsSettingsDoNotChangeRequests(t *testing.T) {
	bin := assembleBin(t)
	dsn := mysqlDSN(t)
	issuer := startOIDC(t)
	var hits atomic.Int64
	artifacts := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		hits.Add(1)
	}))
	t.Cleanup(artifacts.Close)

	addr := freeAddr(t)
	env := allEnv(t, addr, issuer, dsn)
	env = append(env,
		"GATEWAY_ARTIFACTS_BASE_URL="+artifacts.URL,
		"GATEWAY_ARTIFACTS_MAX_ARTIFACT_BYTES=1",
	)
	startAssemble(t, bin, []string{"all"}, env)
	waitStatus(t, "http://"+addr+"/readyz", http.StatusOK)
	insertSession(t, dsn, "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb")

	body := `{"title":"12345678901234567890"}`
	req, err := http.NewRequest(http.MethodPost, "http://"+addr+"/api/items", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Requested-With", "assemble")
	req.AddCookie(&http.Cookie{Name: "assemble_session", Value: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"})
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create %d %s", resp.StatusCode, raw)
	}
	waitStatus(t, "http://"+addr+"/readyz", http.StatusOK)
	if hits.Load() != 0 {
		t.Fatalf("artifacts server hits %d", hits.Load())
	}
}

func TestGWSET07_READMEListsArtifactsSettings(t *testing.T) {
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("caller")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", ".."))
	raw, err := os.ReadFile(filepath.Join(root, "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	base := readmeConfigRow(t, text, "GATEWAY_ARTIFACTS_BASE_URL")
	limit := readmeConfigRow(t, text, "GATEWAY_ARTIFACTS_MAX_ARTIFACT_BYTES")
	if !strings.Contains(base, "gateway only") || !strings.Contains(base, "ignored by `assemble all`") {
		t.Fatalf("base row %q", base)
	}
	if !strings.Contains(limit, "not used yet") || !strings.Contains(limit, "10485760") {
		t.Fatalf("limit row %q", limit)
	}
}

func TestGWSET08_GatewayRefusesUnknownArtifactsName(t *testing.T) {
	bin := assembleBin(t)
	addr := freeAddr(t)
	out, code := runAssemble(t, bin, []string{"gateway"}, []string{
		"GATEWAY_HTTP_ADDR=" + addr,
		"GATEWAY_OIDC_ISSUER=https://auth.example.com",
		"GATEWAY_OIDC_CLIENT_ID=assemble",
		"GATEWAY_OIDC_CLIENT_SECRET=assemble-dev-secret",
		"GATEWAY_OIDC_REDIRECT_URL=https://assemble.example.com/auth/callback",
		"GATEWAY_SESSION_SECRET=" + sessionSecret,
		"GATEWAY_ACCOUNTS_BASE_URL=http://accounts:8080",
		"GATEWAY_STATIONS_BASE_URL=http://stations:8080",
		"GATEWAY_BOARD_BASE_URL=http://board:8080",
		"GATEWAY_ARTIFACTS_BASE_URI=http://artifacts:8080",
	})
	if code == 0 {
		t.Fatalf("exit %d output %s", code, out)
	}
	if !strings.Contains(out, "GATEWAY_ARTIFACTS_BASE_URI") {
		t.Fatalf("output %s", out)
	}
	assertClosed(t, addr)
}

func TestGWSET09_GatewayStillRequiresStationsURL(t *testing.T) {
	bin := assembleBin(t)
	addr := freeAddr(t)
	out, code := runAssemble(t, bin, []string{"gateway"}, []string{
		"GATEWAY_HTTP_ADDR=" + addr,
		"GATEWAY_OIDC_ISSUER=https://auth.example.com",
		"GATEWAY_OIDC_CLIENT_ID=assemble",
		"GATEWAY_OIDC_CLIENT_SECRET=assemble-dev-secret",
		"GATEWAY_OIDC_REDIRECT_URL=https://assemble.example.com/auth/callback",
		"GATEWAY_SESSION_SECRET=" + sessionSecret,
		"GATEWAY_ACCOUNTS_BASE_URL=http://accounts:8080",
		"GATEWAY_BOARD_BASE_URL=http://board:8080",
	})
	if code == 0 {
		t.Fatalf("exit %d output %s", code, out)
	}
	if !strings.Contains(out, "GATEWAY_STATIONS_BASE_URL") {
		t.Fatalf("output %s", out)
	}
	assertClosed(t, addr)
}

type splitStack struct {
	issuer    string
	accounts  string
	stations  string
	board     string
	artifacts string
}

func startSplitFakes(t *testing.T) splitStack {
	t.Helper()
	issuer := startOIDC(t)
	accounts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/readyz", "/healthz":
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, "ok\n")
		case "/v1/sessions/sess":
			writeJSON(w, http.StatusOK, map[string]any{
				"user": map[string]any{
					"id":          "user-ada",
					"email":       "ada@example.com",
					"displayName": "Ada Lovelace",
					"avatarUrl":   nil,
					"createdAt":   "2026-12-08T12:00:00Z",
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(accounts.Close)
	stations := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/readyz" || r.URL.Path == "/healthz" {
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, "ok\n")
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == "/v1/stations" {
			writeJSON(w, http.StatusOK, map[string]any{"stations": []any{}})
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(stations.Close)
	board := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/readyz" || r.URL.Path == "/healthz":
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, "ok\n")
		case r.Method == http.MethodPost && r.URL.Path == "/v1/items":
			writeJSON(w, http.StatusCreated, map[string]any{
				"id":              "cccccccc-cccc-4ccc-8ccc-cccccccccccc",
				"number":          1,
				"title":           "12345678901234567890",
				"description":     nil,
				"source":          nil,
				"createdBy":       "user-ada",
				"createdAt":       "2026-12-08T12:00:00Z",
				"stationId":       nil,
				"status":          "in_progress",
				"statusChangedAt": "2026-12-08T12:00:00Z",
				"rejectedAt":      nil,
				"claim":           nil,
				"revision":        1,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(board.Close)
	artifacts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/readyz" || r.URL.Path == "/healthz" {
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, "ok\n")
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(artifacts.Close)
	return splitStack{
		issuer:    issuer,
		accounts:  accounts.URL,
		stations:  stations.URL,
		board:     board.URL,
		artifacts: artifacts.URL,
	}
}

func startOIDC(t *testing.T) string {
	t.Helper()
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	issuer := srv.URL
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"issuer":                 issuer,
			"authorization_endpoint": issuer + "/auth",
			"token_endpoint":         issuer + "/token",
			"jwks_uri":               issuer + "/jwks",
		})
	})
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"keys": []any{}})
	})
	return issuer
}

func gatewayEnv(addr string, stack splitStack) []string {
	return []string{
		"GATEWAY_HTTP_ADDR=" + addr,
		"GATEWAY_LOG_LEVEL=info",
		"GATEWAY_ACCOUNTS_BASE_URL=" + stack.accounts,
		"GATEWAY_STATIONS_BASE_URL=" + stack.stations,
		"GATEWAY_BOARD_BASE_URL=" + stack.board,
		"GATEWAY_ARTIFACTS_BASE_URL=" + stack.artifacts,
		"GATEWAY_OIDC_ISSUER=" + stack.issuer,
		"GATEWAY_OIDC_CLIENT_ID=assemble",
		"GATEWAY_OIDC_CLIENT_SECRET=assemble-dev-secret",
		"GATEWAY_OIDC_REDIRECT_URL=http://" + addr + "/auth/callback",
		"GATEWAY_SESSION_SECRET=" + sessionSecret,
		"GATEWAY_SESSION_SECURE=false",
	}
}

func allEnv(t *testing.T, addr, issuer, dsn string) []string {
	t.Helper()
	endpoint := startArtifactsBucket(t)
	return []string{
		"ACCOUNTS_DB_DSN=" + dsn,
		"ACCOUNTS_LOG_LEVEL=info",
		"STATIONS_DB_DSN=" + dsn,
		"STATIONS_LOG_LEVEL=info",
		"BOARD_DB_DSN=" + dsn,
		"BOARD_LOG_LEVEL=info",
		"ARTIFACTS_DB_DSN=" + dsn,
		"ARTIFACTS_LOG_LEVEL=info",
		"ARTIFACTS_S3_ENDPOINT=" + endpoint,
		"ARTIFACTS_S3_BUCKET=assemble-artifacts",
		"ARTIFACTS_S3_REGION=us-east-1",
		"ARTIFACTS_S3_ACCESS_KEY=assemble",
		"ARTIFACTS_S3_SECRET_KEY=assemble-dev-secret",
		"ARTIFACTS_S3_PATH_STYLE=true",
		"GATEWAY_HTTP_ADDR=" + addr,
		"GATEWAY_LOG_LEVEL=info",
		"GATEWAY_OIDC_ISSUER=" + issuer,
		"GATEWAY_OIDC_CLIENT_ID=assemble",
		"GATEWAY_OIDC_CLIENT_SECRET=assemble-dev-secret",
		"GATEWAY_OIDC_REDIRECT_URL=http://" + addr + "/auth/callback",
		"GATEWAY_SESSION_SECRET=" + sessionSecret,
		"GATEWAY_SESSION_SECURE=false",
	}
}

func startArtifactsBucket(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if r.Method == http.MethodHead || r.Method == http.MethodGet {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusMethodNotAllowed)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func assembleBin(t *testing.T) string {
	t.Helper()
	root := moduleRoot(t)
	out := filepath.Join(t.TempDir(), "assemble")
	cmd := exec.Command("go", "build", "-o", out, "./cmd/assemble")
	cmd.Dir = root
	b, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("build: %v\n%s", err, b)
	}
	return out
}

func startAssemble(t *testing.T, bin string, args, env []string) {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Env = append(cleanEnv(), env...)
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Signal(syscall.SIGTERM)
		done := make(chan struct{})
		go func() {
			_ = cmd.Wait()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(20 * time.Second):
			_ = cmd.Process.Kill()
			t.Logf("assemble output:\n%s", buf.String())
		}
	})
}

func runAssemble(t *testing.T, bin string, args, env []string) (string, int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = append(cleanEnv(), env...)
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("timed out: %s", out)
	}
	code := 0
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			code = ee.ExitCode()
		} else {
			t.Fatalf("run: %v\n%s", err, out)
		}
	}
	return string(out), code
}

func cleanEnv() []string {
	var out []string
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(name, "GATEWAY_") || strings.HasPrefix(name, "ACCOUNTS_") || strings.HasPrefix(name, "STATIONS_") || strings.HasPrefix(name, "BOARD_") || strings.HasPrefix(name, "MCP_") || strings.HasPrefix(name, "ARTIFACTS_") {
			continue
		}
		out = append(out, kv)
	}
	return out
}

func waitStatus(t *testing.T, url string, want int) {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	var last error
	for time.Now().Before(deadline) {
		resp, err := http.Get(url)
		if err == nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			if resp.StatusCode == want {
				return
			}
			last = fmt.Errorf("status %d", resp.StatusCode)
		} else {
			last = err
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatalf("%s: %v", url, last)
}

func assertClosed(t *testing.T, addr string) {
	t.Helper()
	conn, err := net.DialTimeout("tcp", addr, 300*time.Millisecond)
	if err == nil {
		_ = conn.Close()
		t.Fatalf("port %s is open", addr)
	}
}

func mysqlDSN(t *testing.T) string {
	t.Helper()
	local := "assemble:assemble@tcp(127.0.0.1:3306)/assemble?parseTime=true"
	if pingMySQL(local) {
		return local
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	t.Cleanup(cancel)
	c, err := tcmysql.Run(ctx, "mysql:8.4",
		tcmysql.WithDatabase("assemble"),
		tcmysql.WithUsername("assemble"),
		tcmysql.WithPassword("assemble"),
	)
	if err != nil {
		t.Fatalf("mysql: %v", err)
	}
	t.Cleanup(func() { _ = testcontainers.TerminateContainer(c) })
	dsn, err := c.ConnectionString(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(dsn, "parseTime=") {
		if strings.Contains(dsn, "?") {
			dsn += "&parseTime=true"
		} else {
			dsn += "?parseTime=true"
		}
	}
	return dsn
}

func pingMySQL(dsn string) bool {
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return false
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return db.PingContext(ctx) == nil
}

func insertSession(t *testing.T, dsn, sessionID, userID string) {
	t.Helper()
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Now().UTC()
	_, err = db.Exec(`INSERT INTO accounts_users (id, issuer, subject, email, display_name, avatar_url, created_at, updated_at, last_login_at)
		VALUES (?, ?, ?, ?, ?, NULL, ?, ?, ?)
		ON DUPLICATE KEY UPDATE display_name = VALUES(display_name)`,
		userID, "https://auth.example.com", "ada", "ada@example.com", "Ada Lovelace", now, now, now)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO accounts_sessions (id, user_id, expires_at, created_at)
		VALUES (?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE expires_at = VALUES(expires_at)`,
		sessionID, userID, now.Add(24*time.Hour), now)
	if err != nil {
		t.Fatal(err)
	}
}

func moduleRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("caller")
	}
	dir := filepath.Dir(file)
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found")
		}
		dir = parent
	}
}

func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return addr
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func readmeConfigRow(t *testing.T, text, name string) string {
	t.Helper()
	prefix := "| `" + name + "` |"
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), prefix) {
			return line
		}
	}
	t.Fatalf("README missing config row %s", name)
	return ""
}
