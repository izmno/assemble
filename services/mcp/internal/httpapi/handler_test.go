package httpapi_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Izmno/assemble/services/mcp/internal/config"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/mcp/internal/httpapi" // pragma: allowlist secret
)

func TestProbes(t *testing.T) {
	up := handler("", nil, func() bool { return true })
	if rec := call(up, http.MethodGet, "/healthz", nil, ""); rec.Code != http.StatusOK || rec.Body.String() != "ok\n" {
		t.Fatalf("healthz %d %q", rec.Code, rec.Body.String())
	}
	if rec := call(up, http.MethodGet, "/readyz", nil, ""); rec.Code != http.StatusOK || rec.Body.String() != "ok\n" {
		t.Fatalf("readyz %d %q", rec.Code, rec.Body.String())
	}
	down := handler("", nil, func() bool { return false })
	if rec := call(down, http.MethodGet, "/readyz", nil, ""); rec.Code != http.StatusServiceUnavailable || rec.Body.String() != "not ready\n" {
		t.Fatalf("not ready %d %q", rec.Code, rec.Body.String())
	}
}

func TestMethodAndOrigin(t *testing.T) {
	h := handler("http://localhost:8084", []string{"https://Tools.Example.com"}, nil)
	for _, method := range []string{http.MethodGet, http.MethodDelete} {
		rec := call(h, method, "/mcp", nil, "")
		if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != http.MethodPost {
			t.Fatalf("%s %d Allow %q", method, rec.Code, rec.Header().Get("Allow"))
		}
		assertCode(t, rec, "method_not_allowed")
	}
	body := `{"jsonrpc":"2.0","method":"tools/list","id":"1"}`
	cases := []struct {
		name   string
		origin string
		want   int
		code   string
	}{
		{name: "foreign", origin: "https://evil.example", want: http.StatusForbidden, code: "forbidden"},
		{name: "null", origin: "null", want: http.StatusForbidden, code: "forbidden"},
		{name: "absent", want: http.StatusServiceUnavailable, code: "auth_not_configured"},
		{name: "public", origin: "HTTP://LocalHost:8084", want: http.StatusServiceUnavailable, code: "auth_not_configured"},
		{name: "allow-listed", origin: "https://tools.example.com", want: http.StatusServiceUnavailable, code: "auth_not_configured"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hdr := map[string]string{"MCP-Protocol-Version": "2026-07-28"}
			if tc.origin != "" {
				hdr["Origin"] = tc.origin
			}
			rec := call(h, http.MethodPost, "/mcp", hdr, body)
			if rec.Code != tc.want {
				t.Fatalf("%d %s", rec.Code, rec.Body.String())
			}
			assertCode(t, rec, tc.code)
		})
	}
}

func TestProtocolVersion(t *testing.T) {
	rg := newRig(t, nil)
	tok := rg.token(t)
	bad := authHdr(tok)
	bad["MCP-Protocol-Version"] = "1999-01-01"
	rec := call(rg.h, http.MethodPost, "/mcp", bad, toolsList())
	if rec.Code != http.StatusBadRequest || strings.Contains(rec.Body.String(), `"name":"whoami"`) {
		t.Fatalf("unsupported %d %s", rec.Code, rec.Body.String())
	}
	for _, version := range []string{"", "2025-03-26"} {
		hdr := map[string]string{
			"Authorization": "Bearer " + tok,
			"Content-Type":  "application/json",
			"Accept":        "application/json, text/event-stream",
		}
		if version != "" {
			hdr["MCP-Protocol-Version"] = version
		}
		rec := call(rg.h, http.MethodPost, "/mcp", hdr, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"name":"whoami"`) || rec.Header().Get("Mcp-Session-Id") != "" {
			t.Fatalf("%q %d %s", version, rec.Code, rec.Body.String())
		}
	}
}

func TestInvalidBody(t *testing.T) {
	rg := newRig(t, nil)
	hdr := authHdr(rg.token(t))
	for _, body := range []string{
		`[]`,
		`{"jsonrpc":"2.0","method":"tools/list"}`,
		`{"jsonrpc":"2.0","method":"tools/list","id":null}`,
		`{"jsonrpc":"2.0","method":"tools/list","id":true}`,
		`{`,
		`{"jsonrpc":"2.0","method":"tools/list","id":1}{}`,
		`{"jsonrpc":"1.0","method":"tools/list","id":1}`,
		`{"jsonrpc":"2.0","method":"","id":1}`,
	} {
		rec := call(rg.h, http.MethodPost, "/mcp", hdr, body)
		if rec.Code < 400 || rec.Code >= 500 {
			t.Fatalf("%s -> %d %s", body, rec.Code, rec.Body.String())
		}
	}
	over := strings.Repeat("x", 1<<20+1)
	rec := call(rg.h, http.MethodPost, "/mcp", hdr, over)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("over %d %s", rec.Code, rec.Body.String())
	}
}

// TestServerVersion covers MCP-VER-01, MCP-VER-05, and the assemble mcp
// half of MCP-VER-07: Run serves this same HTTP handler.
func TestServerVersion(t *testing.T) {
	t.Setenv("ASSEMBLE_VERSION", "v0.1.5")
	rg := newRig(t, nil)
	tok := rg.token(t)

	hdr := authHdr(tok)
	hdr["Mcp-Method"] = "server/discover"
	rec := call(rg.h, http.MethodPost, "/mcp", hdr, rpcBody("server/discover", 1, map[string]any{"_meta": protocolMeta("test", "v0")}))
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, `"name":"assemble"`) || !strings.Contains(body, `"version":"v0.1.5"`) {
		t.Fatalf("discover %d %s", rec.Code, body)
	}

	initHdr := map[string]string{
		"Authorization":        "Bearer " + tok,
		"Content-Type":         "application/json",
		"Accept":               "application/json, text/event-stream",
		"MCP-Protocol-Version": "2025-06-18",
	}
	rec = call(rg.h, http.MethodPost, "/mcp", initHdr, `{"jsonrpc":"2.0","id":2,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"Legacy","version":"1.2"}}}`)
	body = rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, `"serverInfo"`) || !strings.Contains(body, `"name":"assemble"`) || !strings.Contains(body, `"version":"v0.1.5"`) {
		t.Fatalf("initialize %d %s", rec.Code, body)
	}
}

func TestDispatch(t *testing.T) {
	rg := newRig(t, nil)
	for _, tc := range []struct {
		id   any
		want string
	}{
		{id: "call-1", want: `"id":"call-1"`},
		{id: 42, want: `"id":42`},
	} {
		hdr := authHdr(rg.token(t))
		hdr["Mcp-Method"] = "server/discover"
		rec := call(rg.h, http.MethodPost, "/mcp", hdr, rpcBody("server/discover", tc.id, map[string]any{"_meta": protocolMeta("", "")}))
		body := rec.Body.String()
		for _, want := range []string{`"jsonrpc":"2.0"`, tc.want, `"name":"assemble"`, `"supportedVersions"`, `"2026-07-28"`} {
			if rec.Code != http.StatusOK || rec.Header().Get("Mcp-Session-Id") != "" || !strings.Contains(body, want) {
				t.Fatalf("discover %v missing %s in %d %s", tc.id, want, rec.Code, body)
			}
		}
	}
	hdr := authHdr(rg.token(t))
	hdr["Mcp-Method"] = "tools/nope"
	rec := call(rg.h, http.MethodPost, "/mcp", hdr, rpcBody("tools/nope", 7, map[string]any{"_meta": protocolMeta("", "")}))
	body := rec.Body.String()
	if !strings.Contains(body, `"id":7`) || !strings.Contains(body, `"code":-32601`) {
		t.Fatalf("unknown %d %s", rec.Code, body)
	}
}

func TestUnknownPath(t *testing.T) {
	rec := call(handler("", nil, nil), http.MethodPost, "/nope", nil, "")
	if rec.Code != http.StatusNotFound || rec.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("%d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
	assertCode(t, rec, "not_found")
	if !strings.Contains(rec.Body.String(), `"message":"not found"`) {
		t.Fatalf("%s", rec.Body.String())
	}
}

func handler(public string, allowed []string, ready func() bool) http.Handler {
	cfg := config.Config{PublicURL: public, AllowedOrigins: allowed}
	h, err := httpapi.New(cfg, nil, ready, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		panic(err)
	}
	return h
}

func call(h http.Handler, method, target string, hdr map[string]string, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func assertCode(t *testing.T, rec *httptest.ResponseRecorder, code string) {
	t.Helper()
	if rec.Header().Get("Content-Type") != "application/json" || !strings.Contains(rec.Body.String(), `"code":"`+code+`"`) {
		t.Fatalf("content-type %q body %s", rec.Header().Get("Content-Type"), rec.Body.String())
	}
}
