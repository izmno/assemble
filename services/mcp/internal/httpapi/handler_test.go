package httpapi_test

import (
	"bytes"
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
	body := `{"jsonrpc":"2.0","method":"tools/list","id":1}`
	for _, version := range []string{"", "2025-03-26"} {
		hdr := map[string]string{"Authorization": "Bearer " + tok}
		if version != "" {
			hdr["MCP-Protocol-Version"] = version
		}
		rec := call(rg.h, http.MethodPost, "/mcp", hdr, body)
		assertCode(t, rec, "unsupported_protocol_version")
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "supported protocol version: 2026-07-28") {
			t.Fatalf("%q %d %s", version, rec.Code, rec.Body.String())
		}
	}
}

func TestInvalidBody(t *testing.T) {
	rg := newRig(t, nil)
	hdr := map[string]string{"MCP-Protocol-Version": "2026-07-28", "Authorization": "Bearer " + rg.token(t)}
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
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s -> %d %s", body, rec.Code, rec.Body.String())
		}
		assertCode(t, rec, "invalid_request")
	}
	exact := sizedBody(1 << 20)
	if rec := call(rg.h, http.MethodPost, "/mcp", hdr, string(exact)); rec.Code != http.StatusOK {
		t.Fatalf("exact %d %s", rec.Code, rec.Body.String())
	}
	over := append(append([]byte{}, exact...), 'x')
	rec := call(rg.h, http.MethodPost, "/mcp", hdr, string(over))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("over %d", rec.Code)
	}
	assertCode(t, rec, "invalid_request")
}

func TestDispatch(t *testing.T) {
	rg := newRig(t, nil)
	hdr := map[string]string{"MCP-Protocol-Version": "2026-07-28", "Authorization": "Bearer " + rg.token(t)}
	for _, id := range []string{`"call-1"`, `42`} {
		rec := call(rg.h, http.MethodPost, "/mcp", hdr, `{"jsonrpc":"2.0","method":"server/discover","id":`+id+`}`)
		body := rec.Body.String()
		for _, want := range []string{`"jsonrpc":"2.0"`, `"id":` + id, `"name":"assemble"`, `"version":"0.2.0"`, `"protocolVersion":"2026-07-28"`, `"tools":{}`} {
			if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/json" || !strings.Contains(body, want) {
				t.Fatalf("discover %s missing %s in %d %s", id, want, rec.Code, body)
			}
		}
	}
	rec := call(rg.h, http.MethodPost, "/mcp", hdr, `{"jsonrpc":"2.0","method":"tools/nope","id":7}`)
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, `"id":7`) || !strings.Contains(body, `"code":-32601`) || !strings.Contains(body, `"message":"method not found"`) {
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
	return httpapi.New(cfg, nil, ready, slog.New(slog.NewTextHandler(io.Discard, nil)))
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

func sizedBody(n int) []byte {
	prefix := `{"jsonrpc":"2.0","method":"tools/list","id":"`
	suffix := `"}`
	pad := n - len(prefix) - len(suffix)
	b := append([]byte{}, prefix...)
	b = append(b, bytes.Repeat([]byte("a"), pad)...)
	return append(b, suffix...)
}
