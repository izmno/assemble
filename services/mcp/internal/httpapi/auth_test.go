package httpapi_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Izmno/assemble/services/mcp/internal/config"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/mcp/internal/oidctest" // pragma: allowlist secret
)

func TestMetadata(t *testing.T) {
	plain := handler("https://assemble.example.com/mcp", nil, nil)
	rec := call(plain, http.MethodGet, "/.well-known/oauth-protected-resource", nil, "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unconfigured %d %s", rec.Code, rec.Body.String())
	}
	assertCode(t, rec, "not_found")
	if rec := call(plain, http.MethodPost, "/.well-known/oauth-protected-resource/mcp", nil, ""); rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != http.MethodGet {
		t.Fatalf("unconfigured method %d Allow %q", rec.Code, rec.Header().Get("Allow"))
	}
	rg := newRig(t, nil)
	cfg := config.Config{PublicURL: "https://assemble.example.com/mcp"}
	cfg.OIDC.Issuer = rg.idp.URL
	for _, path := range []string{cfg.MetadataPath(), "/.well-known/oauth-protected-resource"} {
		rec := call(rg.h, http.MethodGet, path, map[string]string{"Origin": "https://evil.example"}, "")
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"resource":"`+cfg.ResourceURL()+`"`) || !strings.Contains(rec.Body.String(), rg.idp.URL) {
			t.Fatalf("%s %d %s", path, rec.Code, rec.Body.String())
		}
	}
	if rec := call(rg.h, http.MethodDelete, cfg.MetadataPath(), nil, ""); rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != http.MethodGet {
		t.Fatalf("method %d Allow %q", rec.Code, rec.Header().Get("Allow"))
	}
}

func TestAuthOrder(t *testing.T) {
	rg := newRig(t, nil)
	tok := rg.token(t)
	body := `{"jsonrpc":"2.0","method":"tools/list","id":1}`
	rec := call(rg.h, http.MethodPost, "/mcp", map[string]string{"Origin": "https://evil.example", "Authorization": "Bearer " + tok}, body)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("origin %d %s", rec.Code, rec.Body.String())
	}
	assertCode(t, rec, "forbidden")
	rec = call(rg.h, http.MethodGet, "/mcp", map[string]string{"Authorization": "Bearer " + tok}, "")
	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != http.MethodPost {
		t.Fatalf("method %d Allow %q", rec.Code, rec.Header().Get("Allow"))
	}
	off := handler("https://assemble.example.com/mcp", nil, func() bool { return true })
	rec = call(off, http.MethodPost, "/mcp", authHdr(tok), body)
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "MCP sign-in is not configured") {
		t.Fatalf("unconfigured %d %s", rec.Code, rec.Body.String())
	}
	assertCode(t, rec, "auth_not_configured")
	if ready := call(off, http.MethodGet, "/readyz", nil, ""); ready.Code != http.StatusOK || ready.Body.String() != "ok\n" {
		t.Fatalf("readyz %d %q", ready.Code, ready.Body.String())
	}
}

func TestBearerHeader(t *testing.T) {
	rg := newRig(t, nil)
	tok := rg.token(t)
	missing := `Bearer resource_metadata="` + config.Config{PublicURL: "https://assemble.example.com/mcp"}.MetadataURL() + `"`
	body := `{"jsonrpc":"2.0","method":"tools/list","id":1}`
	ver := map[string]string{"MCP-Protocol-Version": "2026-07-28"}
	for _, tc := range []struct{ name, auth, target string }{
		{name: "missing"},
		{name: "blank", auth: "Bearer "},
		{name: "basic", auth: "Basic " + tok},
		{name: "no-token", auth: "Bearer"},
		{name: "two-parts", auth: "Bearer " + tok + " extra"},
		{name: "query", target: "/mcp?access_token=" + tok},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hdr := map[string]string{"MCP-Protocol-Version": ver["MCP-Protocol-Version"]}
			if tc.auth != "" {
				hdr["Authorization"] = tc.auth
			}
			target := tc.target
			if target == "" {
				target = "/mcp"
			}
			rec := call(rg.h, http.MethodPost, target, hdr, body)
			if rec.Code != http.StatusUnauthorized || rec.Header().Get("WWW-Authenticate") != missing {
				t.Fatalf("%d %q %s", rec.Code, rec.Header().Get("WWW-Authenticate"), rec.Body.String())
			}
		})
	}
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
	req.Header.Add("Authorization", "Bearer "+tok)
	req.Header.Add("Authorization", "Bearer "+tok)
	req.Header.Set("MCP-Protocol-Version", "2026-07-28")
	rec := httptest.NewRecorder()
	rg.h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized || rec.Header().Get("WWW-Authenticate") != missing {
		t.Fatalf("multi %d %q", rec.Code, rec.Header().Get("WWW-Authenticate"))
	}
	hdr := authHdr(tok)
	hdr["Authorization"] = "bearer " + tok
	if lower := call(rg.h, http.MethodPost, "/mcp", hdr, toolsList()); lower.Code != http.StatusOK {
		t.Fatalf("lowercase %d %s", lower.Code, lower.Body.String())
	}
}

func TestRejectedTokens(t *testing.T) {
	rg := newRig(t, nil)
	invalid := `Bearer error="invalid_token", resource_metadata="` + config.Config{PublicURL: "https://assemble.example.com/mcp"}.MetadataURL() + `"`
	base := map[string]any{"iss": rg.idp.URL, "sub": "user-1", "aud": rg.aud, "exp": int64(4_102_444_800)}
	body := toolsList()
	cases := []struct {
		name  string
		token string
		ok    bool
	}{
		{name: "ok", token: rg.token(t), ok: true},
		{name: "aud-array", token: rg.claims(t, map[string]any{"aud": []string{"https://other.example", rg.aud}}), ok: true},
		{name: "wrong-key", token: rg.idp.SignOther(base)},
		{name: "expired", token: rg.claims(t, map[string]any{"exp": int64(1)})},
		{name: "no-exp", token: rg.claims(t, map[string]any{"exp": nil})},
		{name: "wrong-iss", token: rg.claims(t, map[string]any{"iss": "https://other.example"})},
		{name: "wrong-aud", token: rg.claims(t, map[string]any{"aud": "https://other.example"})},
		{name: "empty-sub", token: rg.claims(t, map[string]any{"sub": ""})},
		{name: "alg-none", token: oidctest.Unsigned("none", base)},
		{name: "garbage", token: "not-a-jwt"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			before := rg.hits
			rec := call(rg.h, http.MethodPost, "/mcp", authHdr(tc.token), body)
			if tc.ok {
				if rec.Code != http.StatusOK {
					t.Fatalf("%d %s", rec.Code, rec.Body.String())
				}
				return
			}
			if rec.Code != http.StatusUnauthorized || rec.Header().Get("WWW-Authenticate") != invalid || rg.hits != before {
				t.Fatalf("%d %q hits %d %s", rec.Code, rec.Header().Get("WWW-Authenticate"), rg.hits, rec.Body.String())
			}
			if strings.Contains(rg.logs.String(), tc.token) || strings.Contains(rg.logs.String(), "user-1") {
				t.Fatalf("log leaked token or subject: %s", rg.logs.String())
			}
		})
	}
}

func TestAccountsMapping(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusBadRequest, http.StatusInternalServerError} {
		rg := newRig(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
		}))
		rec := call(rg.h, http.MethodPost, "/mcp", authHdr(rg.token(t)), `{"jsonrpc":"2.0","method":"tools/list","id":1}`)
		if status == http.StatusInternalServerError {
			if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("WWW-Authenticate") != "" {
				t.Fatalf("500 -> %d %q %s", rec.Code, rec.Header().Get("WWW-Authenticate"), rec.Body.String())
			}
			assertCode(t, rec, "unavailable")
			continue
		}
		if rec.Code != http.StatusForbidden || rec.Header().Get("WWW-Authenticate") != "" || !strings.Contains(rec.Body.String(), "sign in to the dashboard first") {
			t.Fatalf("%d -> %d %q %s", status, rec.Code, rec.Header().Get("WWW-Authenticate"), rec.Body.String())
		}
		assertCode(t, rec, "account_required")
	}
}

func TestDiscoveryRetry(t *testing.T) {
	rg := newRig(t, nil)
	rg.idp.FailDiscovery(true)
	hdr, body := authHdr(rg.token(t)), toolsList()
	rec := call(rg.h, http.MethodPost, "/mcp", hdr, body)
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "temporarily unavailable") || rg.idp.Discoveries() != 1 {
		t.Fatalf("fail %d discoveries %d %s", rec.Code, rg.idp.Discoveries(), rec.Body.String())
	}
	assertCode(t, rec, "unavailable")
	rg.idp.FailDiscovery(false)
	if rec = call(rg.h, http.MethodPost, "/mcp", hdr, body); rec.Code != http.StatusOK || rg.idp.Discoveries() != 2 {
		t.Fatalf("retry %d discoveries %d %s", rec.Code, rg.idp.Discoveries(), rec.Body.String())
	}
	if rec = call(rg.h, http.MethodPost, "/mcp", hdr, body); rec.Code != http.StatusOK || rg.idp.Discoveries() != 2 {
		t.Fatalf("cached %d discoveries %d", rec.Code, rg.idp.Discoveries())
	}
}

func TestWhoami(t *testing.T) {
	rg := newRig(t, nil)
	hdr := authHdr(rg.token(t))
	list := call(rg.h, http.MethodPost, "/mcp", hdr, toolsListBody("t", "", "")).Body.String()
	for _, want := range []string{`"name":"whoami"`, `"description":"Show the signed-in Assemble user."`, `"type":"object"`, `"properties":{}`, `"additionalProperties":false`, `"required":["id","email","displayName"]`} {
		if !strings.Contains(list, want) {
			t.Fatalf("list missing %s in %s", want, list)
		}
	}
	callHdr := authHdr(rg.token(t))
	callHdr["Mcp-Method"] = "tools/call"
	callHdr["Mcp-Name"] = "whoami"
	for _, body := range []string{
		whoamiCall(1, false, nil),
		whoamiCall(1, true, map[string]any{}),
	} {
		raw := call(rg.h, http.MethodPost, "/mcp", callHdr, body).Body.String()
		for _, want := range []string{`"type":"text"`, `"id":"11111111-1111-4111-8111-111111111111"`, `"email":"ada@example.com"`, `"displayName":"Ada"`, `"structuredContent"`} {
			if !strings.Contains(raw, want) {
				t.Fatalf("%s missing %s in %s", body, want, raw)
			}
		}
	}
	for _, tc := range []struct {
		name, tool string
		args       any
		include    bool
		raw        string
	}{
		{name: "no params", raw: `{"jsonrpc":"2.0","id":3,"method":"tools/call"}`},
		{name: "empty params", tool: "whoami", include: false, raw: rpcBody("tools/call", 3, map[string]any{"_meta": protocolMeta("", "")})},
		{name: "other", tool: "other"},
		{name: "array", tool: "whoami", include: true, args: []any{}},
		{name: "field", tool: "whoami", include: true, args: map[string]any{"x": 1}},
		{name: "null", tool: "whoami", include: true, args: nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hdr := authHdr(rg.token(t))
			hdr["Mcp-Method"] = "tools/call"
			body := tc.raw
			if body == "" {
				hdr["Mcp-Name"] = tc.tool
				params := map[string]any{"name": tc.tool, "_meta": protocolMeta("", "")}
				if tc.include {
					params["arguments"] = tc.args
				}
				body = rpcBody("tools/call", 3, params)
			}
			rec := call(rg.h, http.MethodPost, "/mcp", hdr, body)
			raw := rec.Body.String()
			if rec.Code < 400 && rec.Code != http.StatusOK {
				t.Fatalf("status %d %s", rec.Code, raw)
			}
			if strings.Contains(raw, `"email":"ada@example.com"`) || strings.Contains(raw, `"structuredContent"`) {
				t.Fatalf("returned the user: %s", raw)
			}
			if tc.name == "array" || tc.name == "field" || tc.name == "null" {
				if !strings.Contains(raw, `"code":-32602`) || !strings.Contains(raw, `"message":"invalid params"`) {
					t.Fatalf("%s", raw)
				}
			}
		})
	}
}
