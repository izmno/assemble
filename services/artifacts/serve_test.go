package artifacts_test

import (
	"bytes"
	"context"
	"database/sql"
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
	"sync"
	"syscall"
	"testing"
	"time"

	_ "github.com/go-sql-driver/mysql"
	gomysql "github.com/go-sql-driver/mysql"
	"github.com/testcontainers/testcontainers-go"
	tcmysql "github.com/testcontainers/testcontainers-go/modules/mysql"
)

func TestARTRUN01_HealthzAfterStart(t *testing.T) {
	bin := assembleBin(t)
	s3 := startS3(t, "assemble-artifacts")
	addr := freeAddr(t)
	startAssemble(t, bin, []string{"artifacts"}, artifactsEnv(addr, mysqlDSN(t), s3.URL, "assemble-artifacts"))
	waitBody(t, "http://"+addr+"/healthz", http.StatusOK, "ok\n")
}

func TestARTRUN02_AllStartsArtifactsBeforeGatewayWithoutPort(t *testing.T) {
	bin := assembleBin(t)
	s3 := startS3(t, "assemble-artifacts")
	issuer := startOIDC(t)
	gw := freeAddr(t)
	art := freeAddr(t)
	env := allEnv(gw, issuer, mysqlDSN(t), s3.URL)
	env = append(env, "ARTIFACTS_HTTP_ADDR="+art)
	startAssemble(t, bin, []string{"all"}, env)
	waitStatus(t, "http://"+gw+"/healthz", http.StatusOK)
	assertClosed(t, art)
}

func TestARTRUN03_MissingBucketStopsStart(t *testing.T) {
	bin := assembleBin(t)
	addr := freeAddr(t)
	env := artifactsEnv(addr, "assemble:assemble@tcp(127.0.0.1:3306)/assemble?parseTime=true", "http://s3.example.com", "")
	out, code := runAssemble(t, bin, []string{"artifacts"}, env, 15*time.Second)
	if code == 0 {
		t.Fatalf("exit %d output %s", code, out)
	}
	if !strings.Contains(out, "ARTIFACTS_S3_BUCKET") {
		t.Fatalf("output %s", out)
	}
	assertClosed(t, addr)
}

func TestARTRUN03_InvalidSettingsNameVariable(t *testing.T) {
	bin := assembleBin(t)
	baseDSN := "assemble:assemble@tcp(127.0.0.1:3306)/assemble?parseTime=true"
	cases := []struct {
		name string
		mut  func([]string) []string
		want string
	}{
		{"empty dsn", func(e []string) []string { return setEnv(e, "ARTIFACTS_DB_DSN", "") }, "ARTIFACTS_DB_DSN"},
		{"bad dsn", func(e []string) []string { return setEnv(e, "ARTIFACTS_DB_DSN", "not-a-dsn") }, "ARTIFACTS_DB_DSN"},
		{"endpoint", func(e []string) []string { return setEnv(e, "ARTIFACTS_S3_ENDPOINT", "s3.example.com") }, "ARTIFACTS_S3_ENDPOINT"},
		{"path style", func(e []string) []string { return setEnv(e, "ARTIFACTS_S3_PATH_STYLE", "yes") }, "ARTIFACTS_S3_PATH_STYLE"},
		{"region", func(e []string) []string { return setEnv(e, "ARTIFACTS_S3_REGION", "") }, "ARTIFACTS_S3_REGION"},
		{"unknown", func(e []string) []string { return append(e, "ARTIFACTS_UNKNOWN=1") }, "ARTIFACTS_UNKNOWN"},
		{"cache negative", func(e []string) []string { return setEnv(e, "ARTIFACTS_RENDER_CACHE_BYTES", "-1") }, "ARTIFACTS_RENDER_CACHE_BYTES"},
		{"cache text", func(e []string) []string { return setEnv(e, "ARTIFACTS_RENDER_CACHE_BYTES", "ten") }, "ARTIFACTS_RENDER_CACHE_BYTES"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			addr := freeAddr(t)
			env := tc.mut(artifactsEnv(addr, baseDSN, "http://s3.example.com", "assemble-artifacts"))
			out, code := runAssemble(t, bin, []string{"artifacts"}, env, 15*time.Second)
			if code == 0 {
				t.Fatalf("exit %d output %s", code, out)
			}
			if !strings.Contains(out, tc.want) {
				t.Fatalf("output %s", out)
			}
		})
	}
}

func TestARTRUN04_LimitZeroRejectedAndOneStarts(t *testing.T) {
	bin := assembleBin(t)
	s3 := startS3(t, "assemble-artifacts")
	addr := freeAddr(t)
	env := artifactsEnv(addr, mysqlDSN(t), s3.URL, "assemble-artifacts")
	env = setEnv(env, "ARTIFACTS_MAX_ARTIFACT_BYTES", "0")
	out, code := runAssemble(t, bin, []string{"artifacts"}, env, 15*time.Second)
	if code == 0 || !strings.Contains(out, "ARTIFACTS_MAX_ARTIFACT_BYTES") {
		t.Fatalf("exit %d output %s", code, out)
	}
	addr = freeAddr(t)
	env = artifactsEnv(addr, mysqlDSN(t), s3.URL, "assemble-artifacts")
	env = setEnv(env, "ARTIFACTS_MAX_ARTIFACT_BYTES", "1")
	startAssemble(t, bin, []string{"artifacts"}, env)
	waitStatus(t, "http://"+addr+"/healthz", http.StatusOK)
}

func TestARTRUN05_SecretDSNNotPrinted(t *testing.T) {
	bin := assembleBin(t)
	addr := freeAddr(t)
	env := artifactsEnv(addr, "not-a-dsn-s3cret", "http://s3.example.com", "assemble-artifacts")
	out, code := runAssemble(t, bin, []string{"artifacts"}, env, 15*time.Second)
	if code == 0 {
		t.Fatalf("exit %d output %s", code, out)
	}
	if !strings.Contains(out, "ARTIFACTS_DB_DSN") {
		t.Fatalf("output %s", out)
	}
	if strings.Contains(out, "s3cret") {
		t.Fatalf("secret leaked: %s", out)
	}
}

func TestARTRUN06_MissingBucketNamed(t *testing.T) {
	bin := assembleBin(t)
	s3 := startS3(t, "")
	addr := freeAddr(t)
	dsn := mysqlDSN(t)
	start := time.Now()
	out, code := runAssemble(t, bin, []string{"artifacts"}, artifactsEnv(addr, dsn, s3.URL, "missing-bucket"), 70*time.Second)
	if code == 0 {
		t.Fatalf("exit %d output %s", code, out)
	}
	if time.Since(start) > 65*time.Second {
		t.Fatalf("took %s", time.Since(start))
	}
	if !strings.Contains(out, "missing-bucket") && !strings.Contains(out, "bucket") {
		t.Fatalf("output %s", out)
	}
}

func TestARTRUN06_DatabaseDownNamed(t *testing.T) {
	bin := assembleBin(t)
	s3 := startS3(t, "assemble-artifacts")
	addr := freeAddr(t)
	dsn := "assemble:assemble@tcp(127.0.0.1:1)/assemble?parseTime=true"
	out, code := runAssemble(t, bin, []string{"artifacts"}, artifactsEnv(addr, dsn, s3.URL, "assemble-artifacts"), 70*time.Second)
	if code == 0 {
		t.Fatalf("exit %d output %s", code, out)
	}
	if !strings.Contains(strings.ToLower(out), "database") && !strings.Contains(strings.ToLower(out), "mysql") {
		t.Fatalf("output %s", out)
	}
}

func TestARTRUN07_DoesNotCreateBucket(t *testing.T) {
	bin := assembleBin(t)
	s3 := startS3(t, "")
	addr := freeAddr(t)
	_, code := runAssemble(t, bin, []string{"artifacts"}, artifactsEnv(addr, mysqlDSN(t), s3.URL, "never-created"), 70*time.Second)
	if code == 0 {
		t.Fatal("expected failure")
	}
	if s3.Created() {
		t.Fatal("bucket was created")
	}
	if s3.Exists("never-created") {
		t.Fatal("bucket exists")
	}
}

func TestARTRUN08_ReadyzOK(t *testing.T) {
	bin := assembleBin(t)
	s3 := startS3(t, "assemble-artifacts")
	addr := freeAddr(t)
	startAssemble(t, bin, []string{"artifacts"}, artifactsEnv(addr, mysqlDSN(t), s3.URL, "assemble-artifacts"))
	waitBody(t, "http://"+addr+"/readyz", http.StatusOK, "ok\n")
}

func TestARTRUN09_ReadyzFailsWhenBucketGone(t *testing.T) {
	bin := assembleBin(t)
	s3 := startS3(t, "assemble-artifacts")
	addr := freeAddr(t)
	startAssemble(t, bin, []string{"artifacts"}, artifactsEnv(addr, mysqlDSN(t), s3.URL, "assemble-artifacts"))
	waitStatus(t, "http://"+addr+"/readyz", http.StatusOK)
	s3.Remove("assemble-artifacts")
	waitStatus(t, "http://"+addr+"/readyz", http.StatusServiceUnavailable)
	waitBody(t, "http://"+addr+"/healthz", http.StatusOK, "ok\n")
}

func TestARTRUN10_HealthcheckCommand(t *testing.T) {
	bin := assembleBin(t)
	s3 := startS3(t, "assemble-artifacts")
	addr := freeAddr(t)
	env := artifactsEnv(addr, mysqlDSN(t), s3.URL, "assemble-artifacts")
	cmd := startAssemble(t, bin, []string{"artifacts"}, env)
	waitStatus(t, "http://"+addr+"/readyz", http.StatusOK)
	out, code := runAssemble(t, bin, []string{"artifacts", "healthcheck"}, env, 10*time.Second)
	if code != 0 {
		t.Fatalf("healthcheck %d %s", code, out)
	}
	_ = cmd.Process.Signal(syscall.SIGTERM)
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := http.Get("http://" + addr + "/healthz"); err != nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	out, code = runAssemble(t, bin, []string{"artifacts", "healthcheck"}, env, 10*time.Second)
	if code == 0 {
		t.Fatalf("healthcheck after stop %d %s", code, out)
	}
}

func TestARTRUN11_MigrateTwice(t *testing.T) {
	bin := assembleBin(t)
	dsn := emptyDatabase(t)
	env := artifactsEnv("127.0.0.1:0", dsn, "http://s3.example.com", "assemble-artifacts")
	for i := 0; i < 2; i++ {
		out, code := runAssemble(t, bin, []string{"artifacts", "migrate"}, env, 20*time.Second)
		if code != 0 {
			t.Fatalf("migrate %d: %d %s", i, code, out)
		}
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.Query(`SELECT table_name FROM information_schema.tables WHERE table_schema = DATABASE()`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		tables = append(tables, name)
	}
	want := map[string]bool{"artifacts_schema_migrations": true, "artifacts_types": true, "artifacts_versions": true}
	for _, name := range tables {
		if !want[name] {
			t.Fatalf("unexpected table %s in %v", name, tables)
		}
		delete(want, name)
	}
	if len(want) != 0 {
		t.Fatalf("missing tables %v in %v", want, tables)
	}
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM artifacts_types`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 3 {
		t.Fatalf("built-in types %d", n)
	}
	typeRows, err := db.Query(`SELECT id, name, kind, media_type, version, max_bytes FROM artifacts_types ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer typeRows.Close()
	type builtin struct {
		id, name, kind, media string
		version               int
		maxBytes              sql.NullInt64
	}
	var got []builtin
	for typeRows.Next() {
		var row builtin
		if err := typeRows.Scan(&row.id, &row.name, &row.kind, &row.media, &row.version, &row.maxBytes); err != nil {
			t.Fatal(err)
		}
		got = append(got, row)
	}
	if err := typeRows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("built-in rows %#v", got)
	}
	if got[0].id != "00000000-0000-4000-8000-000000000001" || got[0].name != "markdown" || got[0].kind != "markdown" || got[0].media != "text/markdown" || got[0].version != 1 || got[0].maxBytes.Valid {
		t.Fatalf("built-in markdown %#v", got[0])
	}
	if got[1].id != "00000000-0000-4000-8000-000000000002" || got[1].name != "html" || got[1].kind != "html" || got[1].media != "text/html" || got[1].version != 1 || got[1].maxBytes.Valid {
		t.Fatalf("built-in html %#v", got[1])
	}
	if got[2].id != "00000000-0000-4000-8000-000000000003" || got[2].name != "pdf" || got[2].kind != "pdf" || got[2].media != "application/pdf" || got[2].version != 1 || got[2].maxBytes.Valid {
		t.Fatalf("built-in pdf %#v", got[2])
	}
}

func TestARTRUN14_PublicRoutesUnchanged(t *testing.T) {
	bin := assembleBin(t)
	s3 := startS3(t, "assemble-artifacts")
	issuer := startOIDC(t)
	addr := freeAddr(t)
	startAssemble(t, bin, []string{"all"}, allEnv(addr, issuer, mysqlDSN(t), s3.URL))
	waitStatus(t, "http://"+addr+"/readyz", http.StatusOK)
	resp, err := http.Get("http://" + addr + "/api/version")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("version %d", resp.StatusCode)
	}
	waitStatus(t, "http://"+addr+"/readyz", http.StatusOK)
	resp, err = http.Get("http://" + addr + "/v1/types")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if strings.Contains(string(body), `"types"`) || strings.Contains(resp.Header.Get("Content-Type"), "application/json") {
		t.Fatalf("types reached a service: %d %s", resp.StatusCode, body)
	}
}

func TestComposeAndHelmDocsMentionUpgradeSettings(t *testing.T) {
	root := moduleRoot(t)
	for _, name := range []string{"README.md", "deploy/helm/assemble/README.md"} {
		raw, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		text := string(raw)
		for _, want := range []string{"ARTIFACTS_DB_DSN", "ARTIFACTS_S3_ACCESS_KEY", "ARTIFACTS_S3_SECRET_KEY", "secrets.existingSecret"} {
			if !strings.Contains(text, want) {
				t.Fatalf("%s missing %s", name, want)
			}
		}
	}
}

type fakeS3 struct {
	URL     string
	mu      sync.Mutex
	buckets map[string]bool
	created bool
	srv     *httptest.Server
}

func startS3(t *testing.T, bucket string) *fakeS3 {
	t.Helper()
	f := &fakeS3{buckets: map[string]bool{}}
	if bucket != "" {
		f.buckets[bucket] = true
	}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		name := strings.TrimPrefix(r.URL.Path, "/")
		name, _, _ = strings.Cut(name, "/")
		f.mu.Lock()
		defer f.mu.Unlock()
		switch r.Method {
		case http.MethodHead, http.MethodGet:
			if f.buckets[name] {
				w.WriteHeader(http.StatusOK)
				return
			}
			w.WriteHeader(http.StatusNotFound)
		case http.MethodPut:
			f.created = true
			f.buckets[name] = true
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	t.Cleanup(f.srv.Close)
	f.URL = f.srv.URL
	return f
}

func (f *fakeS3) Remove(bucket string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.buckets, bucket)
}

func (f *fakeS3) Exists(bucket string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.buckets[bucket]
}

func (f *fakeS3) Created() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.created
}

func artifactsEnv(addr, dsn, endpoint, bucket string) []string {
	env := []string{
		"ARTIFACTS_HTTP_ADDR=" + addr,
		"ARTIFACTS_LOG_LEVEL=info",
		"ARTIFACTS_DB_DSN=" + dsn,
		"ARTIFACTS_S3_ENDPOINT=" + endpoint,
		"ARTIFACTS_S3_BUCKET=" + bucket,
		"ARTIFACTS_S3_REGION=us-east-1",
		"ARTIFACTS_S3_ACCESS_KEY=assemble",
		"ARTIFACTS_S3_SECRET_KEY=assemble-dev-secret",
		"ARTIFACTS_S3_PATH_STYLE=true",
		"ARTIFACTS_MAX_ARTIFACT_BYTES=10485760",
		"ARTIFACTS_MAX_TYPE_BYTES=1048576",
	}
	return env
}

func allEnv(addr, issuer, dsn, endpoint string) []string {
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
		"GATEWAY_SESSION_SECRET=local-dev-session-secret-32chars!",
		"GATEWAY_SESSION_SECURE=false",
	}
}

func startOIDC(t *testing.T) string {
	t.Helper()
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	issuer := srv.URL
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"issuer":"`+issuer+`","authorization_endpoint":"`+issuer+`/auth","token_endpoint":"`+issuer+`/token","jwks_uri":"`+issuer+`/jwks"}`)
	})
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"keys":[]}`)
	})
	return issuer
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

func startAssemble(t *testing.T, bin string, args, env []string) *exec.Cmd {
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
	return cmd
}

func runAssemble(t *testing.T, bin string, args, env []string, timeout time.Duration) (string, int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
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
	waitBody(t, url, want, "")
}

func waitBody(t *testing.T, url string, want int, body string) {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	var last error
	for time.Now().Before(deadline) {
		resp, err := http.Get(url)
		if err == nil {
			got, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if resp.StatusCode == want && (body == "" || string(got) == body) {
				return
			}
			last = fmt.Errorf("status %d body %q", resp.StatusCode, got)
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

func emptyDatabase(t *testing.T) string {
	t.Helper()
	base := mysqlDSN(t)
	cfg, err := gomysql.ParseDSN(base)
	if err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("artifacts_%d", time.Now().UnixNano())
	adminCfg := *cfg
	adminCfg.DBName = ""
	admin, err := sql.Open("mysql", adminCfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec("CREATE DATABASE `" + name + "` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci"); err != nil {
		_ = admin.Close()
		// The assemble user on a testcontainer may not create databases.
		// That container is private to this test, so clearing its schema is safe.
		return clearSchema(t, base)
	}
	t.Cleanup(func() {
		_, _ = admin.Exec("DROP DATABASE IF EXISTS `" + name + "`")
		_ = admin.Close()
	})
	cfg.DBName = name
	return cfg.FormatDSN()
}

func clearSchema(t *testing.T, dsn string) string {
	t.Helper()
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.Query(`SELECT table_name FROM information_schema.tables WHERE table_schema = DATABASE()`)
	if err != nil {
		t.Fatal(err)
	}
	var tables []string
	for rows.Next() {
		var table string
		if err := rows.Scan(&table); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		tables = append(tables, table)
	}
	rows.Close()
	if _, err := db.Exec("SET FOREIGN_KEY_CHECKS=0"); err != nil {
		t.Fatal(err)
	}
	for _, table := range tables {
		if _, err := db.Exec("DROP TABLE IF EXISTS `" + table + "`"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec("SET FOREIGN_KEY_CHECKS=1"); err != nil {
		t.Fatal(err)
	}
	return dsn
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

func setEnv(env []string, key, value string) []string {
	out := make([]string, 0, len(env)+1)
	found := false
	for _, kv := range env {
		name, _, _ := strings.Cut(kv, "=")
		if name == key {
			out = append(out, key+"="+value)
			found = true
			continue
		}
		out = append(out, kv)
	}
	if !found {
		out = append(out, key+"="+value)
	}
	return out
}
