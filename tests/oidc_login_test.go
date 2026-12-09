package tests

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/mysql"
	"github.com/testcontainers/testcontainers-go/wait"
)

const mockImage = "ghcr.io/navikt/mock-oauth2-server:8.0.1"

func TestOIDCLogin(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()

	mysqlC, err := mysql.Run(ctx, "mysql:8.4",
		mysql.WithDatabase("assemble"),
		mysql.WithUsername("assemble"),
		mysql.WithPassword("assemble"),
	)
	if err != nil {
		t.Fatalf("mysql: %v", err)
	}
	t.Cleanup(func() { _ = mysqlC.Terminate(context.Background()) })

	dsn, err := mysqlC.ConnectionString(ctx)
	if err != nil {
		t.Fatal(err)
	}

	mockJSON := `{
	  "interactiveLogin": false,
	  "tokenCallbacks": [{
	    "issuerId": "assemble",
	    "tokenExpiry": 3600,
	    "requestMappings": [{
	      "requestParam": "client_id",
	      "match": "assemble",
	      "claims": {
	        "sub": "ada",
	        "aud": "assemble",
	        "email": "ada@example.com",
	        "name": "Ada Lovelace",
	        "picture": "https://example.com/ada.png"
	      }
	    }]
	  }]
	}`
	oidcC, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image:        mockImage,
			ExposedPorts: []string{"8080/tcp"},
			Env:          map[string]string{"JSON_CONFIG": mockJSON},
			WaitingFor:   wait.ForHTTP("/isalive").WithPort("8080/tcp").WithStartupTimeout(2 * time.Minute),
		},
		Started: true,
	})
	if err != nil {
		t.Fatalf("oidc: %v", err)
	}
	t.Cleanup(func() { _ = oidcC.Terminate(context.Background()) })

	host, err := oidcC.Host(ctx)
	if err != nil {
		t.Fatal(err)
	}
	port, err := oidcC.MappedPort(ctx, "8080/tcp")
	if err != nil {
		t.Fatal(err)
	}
	issuer := fmt.Sprintf("http://%s:%s/assemble", host, port.Port())

	root := moduleRoot(t)
	accountsBin := build(t, root, "./services/accounts/cmd/accounts")
	gatewayBin := build(t, root, "./services/gateway/cmd/gateway")

	accountsAddr := freeAddr(t)
	gatewayAddr := freeAddr(t)
	secret := "local-dev-session-secret-32chars!"

	start(t, accountsBin, []string{
		"ACCOUNTS_HTTP_ADDR=" + accountsAddr,
		"ACCOUNTS_DB_DSN=" + dsn,
		"ACCOUNTS_LOG_LEVEL=info",
	})
	waitReady(t, "http://"+accountsAddr+"/readyz")

	start(t, gatewayBin, []string{
		"GATEWAY_HTTP_ADDR=" + gatewayAddr,
		"GATEWAY_LOG_LEVEL=info",
		"GATEWAY_ACCOUNTS_BASE_URL=http://" + accountsAddr,
		"GATEWAY_OIDC_ISSUER=" + issuer,
		"GATEWAY_OIDC_CLIENT_ID=assemble",
		"GATEWAY_OIDC_CLIENT_SECRET=assemble-dev-secret",
		"GATEWAY_OIDC_REDIRECT_URL=http://" + gatewayAddr + "/auth/callback",
		"GATEWAY_SESSION_SECRET=" + secret,
		"GATEWAY_SESSION_SECURE=false",
	})
	waitReady(t, "http://"+gatewayAddr+"/readyz")

	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Jar: jar, Timeout: 20 * time.Second}
	login, err := client.Get("http://" + gatewayAddr + "/auth/login?redirect=/")
	if err != nil {
		t.Fatal(err)
	}
	login.Body.Close()

	me := getJSON(t, client, "http://"+gatewayAddr+"/api/me")
	if me["email"] != "ada@example.com" || me["displayName"] != "Ada Lovelace" || me["id"] == "" {
		t.Fatalf("me %#v", me)
	}
	if me["avatarUrl"] != "https://example.com/ada.png" {
		t.Fatalf("avatar %#v", me["avatarUrl"])
	}
	if _, ok := me["createdAt"].(string); !ok || me["createdAt"] == "" {
		t.Fatalf("createdAt %#v", me["createdAt"])
	}

	patch(t, client, "http://"+gatewayAddr+"/api/me", `{"displayName":"Ada King"}`)
	login, err = client.Get("http://" + gatewayAddr + "/auth/login?redirect=/")
	if err != nil {
		t.Fatal(err)
	}
	login.Body.Close()

	again := getJSON(t, client, "http://"+gatewayAddr+"/api/me")
	if again["id"] != me["id"] || again["displayName"] != "Ada King" || again["email"] != "ada@example.com" {
		t.Fatalf("after second login %#v", again)
	}
}

func getJSON(t *testing.T, client *http.Client, url string) map[string]any {
	t.Helper()
	resp, err := client.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s: %d %s", url, resp.StatusCode, body)
	}
	var out map[string]any
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func patch(t *testing.T, client *http.Client, url, payload string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPatch, url, strings.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Requested-With", "assemble")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PATCH %s: %d %s", url, resp.StatusCode, body)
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

func build(t *testing.T, root, pkg string) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), "bin")
	cmd := exec.Command("go", "build", "-o", out, pkg)
	cmd.Dir = root
	b, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("build %s: %v\n%s", pkg, err, b)
	}
	return out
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

func start(t *testing.T, bin string, env []string) {
	t.Helper()
	cmd := exec.Command(bin)
	cmd.Env = append([]string{"PATH=" + os.Getenv("PATH")}, env...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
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
		}
	})
}

func waitReady(t *testing.T, url string) {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	var last error
	for time.Now().Before(deadline) {
		resp, err := http.Get(url)
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return
			}
			last = fmt.Errorf("status %d", resp.StatusCode)
		} else {
			last = err
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatalf("ready %s: %v", url, last)
}
