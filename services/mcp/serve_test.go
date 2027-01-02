package mcp_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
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

// TestMountReportsServerVersion covers MCP-VER-05 and the assemble all
// half of MCP-VER-07: Mount is the listener assemble all starts.
func TestMountReportsServerVersion(t *testing.T) {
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
	t.Setenv("ASSEMBLE_VERSION", "v0.1.5")
	t.Setenv("MCP_OIDC_ISSUER", idp.URL)
	t.Setenv("MCP_ACCOUNTS_BASE_URL", "http://127.0.0.1:1")
	a := mount(t, "https://assemble.example.com/mcp", accounts)
	stop := apptest.Start(t, a)
	defer stop()
	status, raw := postDiscover(t, listenerAddr(t, a), idp.Token(subject, "https://assemble.example.com/mcp"))
	if status != http.StatusOK || !strings.Contains(raw, `"name":"assemble"`) || !strings.Contains(raw, `"version":"v0.1.5"`) {
		t.Fatalf("status %d %s", status, raw)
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

func TestRunRequiresBoardURL(t *testing.T) {
	setMCPEnv(t, "https://idp.example", "")
	if err := mcp.Run(); err == nil || err.Error() != "missing MCP_BOARD_BASE_URL" {
		t.Fatal(err)
	}
}

func TestMountRequiresBoardURL(t *testing.T) {
	setMCPEnv(t, "https://idp.example", "")
	a := app.New(app.WithoutSignals(), app.WithStopTimeout(2*time.Second))
	if _, err := mcp.Mount(context.Background(), a, runtime.Deps{}); err == nil || err.Error() != "missing MCP_BOARD_BASE_URL" {
		t.Fatal(err)
	}
}

func TestMountStartsWithoutBoardWhenSignInIsOff(t *testing.T) {
	setMCPEnv(t, "", "")
	a := app.New(app.WithoutSignals(), app.WithStopTimeout(2*time.Second))
	h, err := mcp.Mount(context.Background(), a, runtime.Deps{})
	if err != nil || h != nil || len(services(t, a)) == 0 {
		t.Fatalf("handler %v err %v services %d", h, err, len(services(t, a)))
	}
}

func TestMountBoardSource(t *testing.T) {
	idp, err := oidctest.Start()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(idp.Close)
	const userID = "11111111-1111-4111-8111-111111111111"
	accounts := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/users" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"`+userID+`","email":"ada@example.com","displayName":"Ada"}`)
	})
	var got string
	boardHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.URL.EscapedPath() + "?" + r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"work":[]}`)
	})
	remote := httptest.NewServer(boardHandler)
	t.Cleanup(remote.Close)

	start := func(t *testing.T, boardURL string, handlers map[string]http.Handler) string {
		t.Helper()
		got = ""
		setMCPEnv(t, idp.URL, boardURL)
		a := app.New(app.WithoutSignals(), app.WithStopTimeout(2*time.Second))
		if _, err := mcp.Mount(context.Background(), a, runtime.Deps{Handlers: handlers}); err != nil {
			t.Fatal(err)
		}
		stop := apptest.Start(t, a)
		t.Cleanup(stop)
		status, raw := postTool(t, listenerAddr(t, a), idp.Token("user-1", "https://assemble.example.com/mcp"))
		if status != http.StatusOK || strings.Contains(raw, `"isError":true`) || !strings.Contains(raw, `"work":[]`) {
			t.Fatalf("%d %s", status, raw)
		}
		if !strings.Contains(got, "/v1/work?") || !strings.Contains(got, "role=inspector") || !strings.Contains(got, "userId="+userID) {
			t.Fatalf("board request %s", got)
		}
		return got
	}
	t.Run("in-process", func(t *testing.T) {
		start(t, "http://127.0.0.1:1", map[string]http.Handler{
			runtime.Accounts: accounts,
			runtime.Board:    boardHandler,
		})
	})
	t.Run("url", func(t *testing.T) {
		start(t, remote.URL, map[string]http.Handler{runtime.Accounts: accounts})
	})
}

func setMCPEnv(t *testing.T, issuer, boardURL string) {
	t.Helper()
	t.Setenv("MCP_PUBLIC_URL", "https://assemble.example.com/mcp")
	t.Setenv("MCP_ALLOWED_ORIGINS", "")
	t.Setenv("MCP_OIDC_ISSUER", issuer)
	t.Setenv("MCP_OIDC_AUDIENCES", "")
	t.Setenv("MCP_ACCOUNTS_BASE_URL", "http://accounts.example")
	t.Setenv("MCP_BOARD_BASE_URL", boardURL)
	t.Setenv("MCP_STATIONS_BASE_URL", "")
	t.Setenv("MCP_HTTP_ADDR", "127.0.0.1:0")
	t.Setenv("MCP_DB_DSN", "")
}

func TestMCP_LINES_05(t *testing.T) {
	idp, err := oidctest.Start()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(idp.Close)
	accounts := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/users" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"11111111-1111-4111-8111-111111111111","email":"ada@example.com","displayName":"Ada"}`)
	})
	var got string
	stationsHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Method + " " + r.URL.EscapedPath()
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"lines":[{"id":"1b7eaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","name":"Main line","createdAt":"2026-12-13T12:00:00Z"},{"id":"90aaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","name":"Research","createdAt":"2026-12-14T12:00:00Z"}]}`)
	})
	remote := httptest.NewServer(stationsHandler)
	t.Cleanup(remote.Close)

	start := func(t *testing.T, stationsURL string, handlers map[string]http.Handler) {
		t.Helper()
		got = ""
		setMCPEnv(t, idp.URL, "http://board.example")
		t.Setenv("MCP_STATIONS_BASE_URL", stationsURL)
		a := app.New(app.WithoutSignals(), app.WithStopTimeout(2*time.Second))
		if _, err := mcp.Mount(context.Background(), a, runtime.Deps{Handlers: handlers}); err != nil {
			t.Fatal(err)
		}
		stop := apptest.Start(t, a)
		t.Cleanup(stop)
		status, raw := postNamedTool(t, listenerAddr(t, a), idp.Token("user-1", "https://assemble.example.com/mcp"), "list_lines", `{}`)
		if status != http.StatusOK || strings.Contains(raw, `"isError":true`) || !strings.Contains(raw, `"name":"Main line"`) || !strings.Contains(raw, `"isFirst":true`) || !strings.Contains(raw, `"name":"Research"`) {
			t.Fatalf("%d %s", status, raw)
		}
		if got != "GET /v1/lines" {
			t.Fatalf("stations request %s", got)
		}
	}
	t.Run("in-process", func(t *testing.T) {
		start(t, "", map[string]http.Handler{
			runtime.Accounts: accounts,
			runtime.Stations: stationsHandler,
		})
	})
	t.Run("url", func(t *testing.T) {
		start(t, remote.URL, map[string]http.Handler{runtime.Accounts: accounts})
	})
}

func TestMCP_LINES_07_start(t *testing.T) {
	idp, err := oidctest.Start()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(idp.Close)
	accounts := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/users" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"11111111-1111-4111-8111-111111111111","email":"ada@example.com","displayName":"Ada"}`)
	})
	boardHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/projects" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"projects":[]}`)
	})
	setMCPEnv(t, idp.URL, "http://127.0.0.1:1")
	a := app.New(app.WithoutSignals(), app.WithStopTimeout(2*time.Second))
	if _, err := mcp.Mount(context.Background(), a, runtime.Deps{Handlers: map[string]http.Handler{
		runtime.Accounts: accounts,
		runtime.Board:    boardHandler,
	}}); err != nil {
		t.Fatal(err)
	}
	stop := apptest.Start(t, a)
	t.Cleanup(stop)
	addr := listenerAddr(t, a)
	token := idp.Token("user-1", "https://assemble.example.com/mcp")
	status, raw := postNamedTool(t, addr, token, "list_lines", `{}`)
	if status != http.StatusOK || !strings.Contains(raw, `"isError":true`) || !strings.Contains(raw, "unavailable") {
		t.Fatalf("list_lines %d %s", status, raw)
	}
	status, raw = postNamedTool(t, addr, token, "list_projects", `{}`)
	if status != http.StatusOK || strings.Contains(raw, `"isError":true`) || !strings.Contains(raw, `"projects":[]`) {
		t.Fatalf("list_projects %d %s", status, raw)
	}
}

func TestMCP_LINES_08_start(t *testing.T) {
	setMCPEnv(t, "https://idp.example", "http://board.example")
	t.Setenv("MCP_STATIONS_BASE_URL", "stations:8080")
	if err := mcp.Run(); err == nil || !strings.Contains(err.Error(), "MCP_STATIONS_BASE_URL") {
		t.Fatal(err)
	}
	a := app.New(app.WithoutSignals(), app.WithStopTimeout(2*time.Second))
	if _, err := mcp.Mount(context.Background(), a, runtime.Deps{}); err == nil || !strings.Contains(err.Error(), "MCP_STATIONS_BASE_URL") {
		t.Fatal(err)
	}
}

func postTool(t *testing.T, addr, token string) (int, string) {
	t.Helper()
	return postNamedTool(t, addr, token, "list_work", `{"role":"inspector"}`)
}

func postNamedTool(t *testing.T, addr, token, name, args string) (int, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	body := `{"jsonrpc":"2.0","id":"1","method":"tools/call","params":{"name":"` + name + `","arguments":` + args + `,"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}}}`
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+addr+"/mcp", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("MCP-Protocol-Version", "2026-07-28")
	req.Header.Set("Mcp-Method", "tools/call")
	req.Header.Set("Mcp-Name", name)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(raw)
}

func mount(t *testing.T, publicURL string, accounts http.Handler) *app.App {
	t.Helper()
	t.Setenv("MCP_PUBLIC_URL", publicURL)
	t.Setenv("MCP_ALLOWED_ORIGINS", "")
	t.Setenv("MCP_HTTP_ADDR", "127.0.0.1:0")
	t.Setenv("MCP_OIDC_AUDIENCES", "")
	t.Setenv("MCP_DB_DSN", "")
	t.Setenv("MCP_STATIONS_BASE_URL", "")
	if publicURL == "" {
		t.Setenv("MCP_OIDC_ISSUER", "")
		t.Setenv("MCP_ACCOUNTS_BASE_URL", "")
		t.Setenv("MCP_BOARD_BASE_URL", "")
	} else {
		t.Setenv("MCP_BOARD_BASE_URL", "http://board.example")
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
