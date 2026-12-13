package mcp_test

import (
	"context"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/groundwork/app"         // pragma: allowlist secret
	"github.com/Izmno/groundwork/app/apptest" // pragma: allowlist secret

	"github.com/Izmno/assemble/pkg/runtime"                    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/mcp"                   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/mcp/internal/oidctest" // pragma: allowlist secret
)

func TestMountDisabledOpensNoListener(t *testing.T) {
	a := mount(t, "", nil)
	if len(services(t, a)) != 0 {
		t.Fatal("listener registered while MCP_PUBLIC_URL is unset")
	}
}

func TestMountDiscover(t *testing.T) {
	idp, err := oidctest.Start()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(idp.Close)
	const subject = "user-1"
	accounts := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/v1/users" || q.Get("issuer") != idp.URL || q.Get("subject") != subject {
			http.Error(w, "bad lookup", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"11111111-1111-4111-8111-111111111111","email":"ada@example.com","displayName":"Ada"}`)
	})
	t.Setenv("MCP_OIDC_ISSUER", idp.URL)
	t.Setenv("MCP_ACCOUNTS_BASE_URL", "http://127.0.0.1:1")
	a := mount(t, "https://assemble.example.com/mcp", accounts)
	stop := apptest.Start(t, a)
	defer stop()
	status, raw := postDiscover(t, listenerAddr(t, a), idp.Token(subject, "https://assemble.example.com/mcp"))
	if status != http.StatusOK || !strings.Contains(raw, `"name":"assemble"`) {
		t.Fatalf("status %d %s", status, raw)
	}
}

func TestMountAPIKey(t *testing.T) {
	idp, err := oidctest.Start()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(idp.Close)
	key := "asm_" + strings.Repeat("A", 43)
	accounts := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if r.Method != http.MethodPost || r.URL.Path != "/v1/api-keys/verify" || string(raw) != `{"key":"`+key+`"}` {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error":{"code":"unauthenticated","message":"authentication required"}}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"apiKey":{"id":"22222222-2222-4222-8222-222222222222"},"user":{"id":"11111111-1111-4111-8111-111111111111","email":"ada@example.com","displayName":"Ada","avatarUrl":null,"createdAt":"2026-01-01T00:00:00Z"}}`)
	})
	t.Setenv("MCP_OIDC_ISSUER", idp.URL)
	t.Setenv("MCP_ACCOUNTS_BASE_URL", "http://127.0.0.1:1")
	a := mount(t, "https://assemble.example.com/mcp", accounts)
	stop := apptest.Start(t, a)
	defer stop()
	status, raw := postDiscover(t, listenerAddr(t, a), key)
	if status != http.StatusOK || !strings.Contains(raw, `"name":"assemble"`) || strings.Contains(raw, key) || idp.Discoveries() != 0 {
		t.Fatalf("status %d discoveries %d %s", status, idp.Discoveries(), raw)
	}
}

func postDiscover(t *testing.T, addr, token string) (int, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+addr+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":"1","method":"server/discover","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{},"io.modelcontextprotocol/clientInfo":{"name":"test","version":"v0"}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("MCP-Protocol-Version", "2026-07-28")
	req.Header.Set("Mcp-Method", "server/discover")
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(raw)
}

func TestMountRequiresAccountsURL(t *testing.T) {
	t.Setenv("MCP_PUBLIC_URL", "https://assemble.example.com/mcp")
	t.Setenv("MCP_ALLOWED_ORIGINS", "")
	t.Setenv("MCP_OIDC_ISSUER", "https://idp.example")
	t.Setenv("MCP_OIDC_AUDIENCES", "")
	t.Setenv("MCP_ACCOUNTS_BASE_URL", "")
	t.Setenv("MCP_HTTP_ADDR", "127.0.0.1:0")
	t.Setenv("MCP_DB_DSN", "")
	a := app.New(app.WithoutSignals(), app.WithStopTimeout(2*time.Second))
	if _, err := mcp.Mount(context.Background(), a, runtime.Deps{}); err == nil || err.Error() != "missing MCP_ACCOUNTS_BASE_URL" {
		t.Fatal(err)
	}
}

func TestRunRequiresAccountsURL(t *testing.T) {
	t.Setenv("MCP_PUBLIC_URL", "https://assemble.example.com/mcp")
	t.Setenv("MCP_ALLOWED_ORIGINS", "")
	t.Setenv("MCP_OIDC_ISSUER", "https://idp.example")
	t.Setenv("MCP_OIDC_AUDIENCES", "")
	t.Setenv("MCP_ACCOUNTS_BASE_URL", "")
	t.Setenv("MCP_HTTP_ADDR", "127.0.0.1:0")
	t.Setenv("MCP_DB_DSN", "")
	err := mcp.Run()
	if err == nil || err.Error() != "missing MCP_ACCOUNTS_BASE_URL" {
		t.Fatal(err)
	}
}

func TestRejectsBadDSN(t *testing.T) {
	set := func(t *testing.T) {
		t.Helper()
		t.Setenv("MCP_PUBLIC_URL", "https://assemble.example.com/mcp")
		t.Setenv("MCP_ALLOWED_ORIGINS", "")
		t.Setenv("MCP_OIDC_ISSUER", "")
		t.Setenv("MCP_OIDC_AUDIENCES", "")
		t.Setenv("MCP_ACCOUNTS_BASE_URL", "")
		t.Setenv("MCP_HTTP_ADDR", "127.0.0.1:0")
		t.Setenv("MCP_DB_DSN", "not a dsn")
	}
	t.Run("mount", func(t *testing.T) {
		set(t)
		a := app.New(app.WithoutSignals(), app.WithStopTimeout(2*time.Second))
		_, err := mcp.Mount(context.Background(), a, runtime.Deps{})
		if err == nil || strings.Contains(err.Error(), "not a dsn") {
			t.Fatal(err)
		}
	})
	t.Run("run", func(t *testing.T) {
		set(t)
		err := mcp.Run()
		if err == nil || strings.Contains(err.Error(), "not a dsn") {
			t.Fatal(err)
		}
	})
}

func mount(t *testing.T, publicURL string, accounts http.Handler) *app.App {
	t.Helper()
	t.Setenv("MCP_PUBLIC_URL", publicURL)
	t.Setenv("MCP_ALLOWED_ORIGINS", "")
	t.Setenv("MCP_HTTP_ADDR", "127.0.0.1:0")
	t.Setenv("MCP_OIDC_AUDIENCES", "")
	t.Setenv("MCP_DB_DSN", "")
	if publicURL == "" {
		t.Setenv("MCP_OIDC_ISSUER", "")
		t.Setenv("MCP_ACCOUNTS_BASE_URL", "")
	}
	a := app.New(app.WithoutSignals(), app.WithStopTimeout(2*time.Second))
	deps := runtime.Deps{}
	if accounts != nil {
		deps.Handlers = map[string]http.Handler{runtime.Accounts: accounts}
	}
	h, err := mcp.Mount(context.Background(), a, deps)
	if err != nil || h != nil {
		t.Fatalf("handler %v err %v", h, err)
	}
	return a
}

func listenerAddr(t *testing.T, a *app.App) string {
	t.Helper()
	for _, svc := range services(t, a) {
		if s, ok := svc.(interface{ Addr() string }); ok && s.Addr() != "" {
			return s.Addr()
		}
	}
	t.Fatal("listener did not bind")
	return ""
}

func services(t *testing.T, a *app.App) []app.Service {
	t.Helper()
	v := reflect.ValueOf(a).Elem().FieldByName("services")
	out := reflect.NewAt(v.Type(), v.Addr().UnsafePointer()).Elem().Interface()
	svcs, ok := out.([]app.Service)
	if !ok {
		t.Fatalf("services %T", out)
	}
	return svcs
}
