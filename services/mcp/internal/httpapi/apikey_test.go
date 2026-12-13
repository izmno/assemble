package httpapi_test

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/mcp/internal/accounts" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/mcp/internal/config"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/mcp/internal/httpapi"  // pragma: allowlist secret
)

func toolsList() string { return toolsListBody(1, "", "") }

func TestAPIKeyWhoami(t *testing.T) {
	rg := newRig(t, nil)
	hdr := authHdr(fakeAPIKey)
	list := call(rg.h, http.MethodPost, "/mcp", hdr, toolsListBody("t", "", ""))
	if list.Code != http.StatusOK || !strings.Contains(list.Body.String(), `"name":"whoami"`) || !strings.Contains(list.Body.String(), `"required":["id","email","displayName"]`) {
		t.Fatalf("list %d %s", list.Code, list.Body.String())
	}
	hdr["Mcp-Method"] = "tools/call"
	hdr["Mcp-Name"] = "whoami"
	got := call(rg.h, http.MethodPost, "/mcp", hdr, whoamiCall(1, false, nil))
	if got.Code != http.StatusOK {
		t.Fatalf("whoami %d %s", got.Code, got.Body.String())
	}
	for _, want := range []string{`"id":"11111111-1111-4111-8111-111111111111"`, `"email":"ada@example.com"`, `"displayName":"Ada"`} {
		if !strings.Contains(got.Body.String(), want) {
			t.Fatalf("missing %s in %s", want, got.Body.String())
		}
	}
	if rg.idp.Discoveries() != 0 || rg.verifyHits != 2 || string(rg.lastVerify) != `{"key":"`+fakeAPIKey+`"}` {
		t.Fatalf("discoveries %d hits %d", rg.idp.Discoveries(), rg.verifyHits)
	}
	if strings.Contains(list.Body.String()+got.Body.String()+rg.logs.String(), fakeAPIKey) {
		t.Fatal("key leaked")
	}
}

func TestAPIKeyRejectedMatchesJWT(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		status     int
	}{
		{name: "401", status: http.StatusUnauthorized, body: `{"error":{"code":"unauthenticated","message":"authentication required"}}`},
		{name: "400", status: http.StatusBadRequest, body: `{"error":{"code":"invalid_request","message":"invalid request"}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rg := newRig(t, fixedStatus(tc.status, tc.body))
			garbage := call(rg.h, http.MethodPost, "/mcp", authHdr("not-a-jwt"), toolsList())
			rec := call(rg.h, http.MethodPost, "/mcp", authHdr(fakeAPIKey), toolsList())
			if garbage.Code != http.StatusUnauthorized || rec.Code != garbage.Code || rec.Header().Get("WWW-Authenticate") != garbage.Header().Get("WWW-Authenticate") || rec.Body.String() != garbage.Body.String() || rec.Header().Get("WWW-Authenticate") != wwwAuth(true) {
				t.Fatalf("key %d %q %s jwt %d %q %s", rec.Code, rec.Header().Get("WWW-Authenticate"), rec.Body.String(), garbage.Code, garbage.Header().Get("WWW-Authenticate"), garbage.Body.String())
			}
			assertNoSecret(t, rg, rec, fakeAPIKey)
		})
	}
}

func TestAPIKeyUnavailable(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		status     int
	}{
		{name: "500", status: http.StatusInternalServerError},
		{name: "404", status: http.StatusNotFound},
		{name: "empty", status: http.StatusOK, body: `{}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rg := newRig(t, fixedStatus(tc.status, tc.body))
			assertUnavailable(t, rg, call(rg.h, http.MethodPost, "/mcp", authHdr(fakeAPIKey), toolsList()))
		})
	}
	t.Run("unreachable", func(t *testing.T) {
		rg := newRig(t, nil)
		rg.replaceUsers(accounts.New("http://127.0.0.1:1", &http.Client{Timeout: time.Second}))
		assertUnavailable(t, rg, call(rg.h, http.MethodPost, "/mcp", authHdr(fakeAPIKey), toolsList()))
	})
	t.Run("nil-client", func(t *testing.T) {
		rg := newRig(t, nil)
		rg.replaceUsers(nil)
		assertUnavailable(t, rg, call(rg.h, http.MethodPost, "/mcp", authHdr(fakeAPIKey), toolsList()))
	})
}

func TestAPIKeySkipsProvider(t *testing.T) {
	rg := newRig(t, nil)
	rg.idp.FailDiscovery(true)
	rec := call(rg.h, http.MethodPost, "/mcp", authHdr(fakeAPIKey), toolsList())
	if rec.Code != http.StatusOK || rg.idp.Discoveries() != 0 || rg.verifyHits != 1 {
		t.Fatalf("key %d discoveries %d hits %d %s", rec.Code, rg.idp.Discoveries(), rg.verifyHits, rec.Body.String())
	}
	rec = call(rg.h, http.MethodPost, "/mcp", authHdr(rg.token(t)), toolsList())
	if rec.Code != http.StatusServiceUnavailable || rg.idp.Discoveries() != 1 || rg.verifyHits != 1 {
		t.Fatalf("jwt %d discoveries %d hits %d %s", rec.Code, rg.idp.Discoveries(), rg.verifyHits, rec.Body.String())
	}
	assertCode(t, rec, "unavailable")
	rec = call(rg.h, http.MethodPost, "/mcp", authHdr(fakeAPIKey), toolsList())
	if rec.Code != http.StatusOK || rg.idp.Discoveries() != 1 || rg.verifyHits != 2 {
		t.Fatalf("retry key %d discoveries %d hits %d", rec.Code, rg.idp.Discoveries(), rg.verifyHits)
	}
	rg.idp.FailDiscovery(false)
	before := rg.verifyHits
	for _, tok := range []string{"ASM_" + strings.Repeat("A", 43), "asmx" + strings.Repeat("B", 43)} {
		rec = call(rg.h, http.MethodPost, "/mcp", authHdr(tok), toolsList())
		if rec.Code != http.StatusUnauthorized || rec.Header().Get("WWW-Authenticate") != wwwAuth(true) || rg.verifyHits != before {
			t.Fatalf("%s %d %q hits %d %s", tok[:4], rec.Code, rec.Header().Get("WWW-Authenticate"), rg.verifyHits, rec.Body.String())
		}
	}
	rec = call(rg.h, http.MethodPost, "/mcp", authHdr(rg.token(t)), toolsList())
	if rec.Code != http.StatusOK || rg.verifyHits != before {
		t.Fatalf("valid jwt %d hits %d %s", rec.Code, rg.verifyHits, rec.Body.String())
	}
}

func TestAPIKeyNotCached(t *testing.T) {
	rg := newRig(t, nil)
	hdr := authHdr(fakeAPIKey)
	for i := 0; i < 2; i++ {
		if rec := call(rg.h, http.MethodPost, "/mcp", hdr, toolsList()); rec.Code != http.StatusOK {
			t.Fatalf("%d %s", rec.Code, rec.Body.String())
		}
	}
	if rg.verifyHits != 2 {
		t.Fatalf("hits %d", rg.verifyHits)
	}
	rg.validKey = "asm_" + strings.Repeat("B", 43)
	rec := call(rg.h, http.MethodPost, "/mcp", hdr, toolsList())
	if rec.Code != http.StatusUnauthorized || rec.Header().Get("WWW-Authenticate") != wwwAuth(true) || rg.verifyHits != 3 {
		t.Fatalf("%d %q hits %d %s", rec.Code, rec.Header().Get("WWW-Authenticate"), rg.verifyHits, rec.Body.String())
	}
	assertNoSecret(t, rg, rec, fakeAPIKey)
}

func TestAPIKeyRequiresSignIn(t *testing.T) {
	var logs bytes.Buffer
	h, err := httpapi.New(config.Config{PublicURL: "https://assemble.example.com/mcp"}, nil, nil, slog.New(slog.NewTextHandler(&logs, nil)))
	if err != nil {
		t.Fatal(err)
	}
	rec := call(h, http.MethodPost, "/mcp", authHdr(fakeAPIKey), toolsList())
	if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("WWW-Authenticate") != "" {
		t.Fatalf("%d %q %s", rec.Code, rec.Header().Get("WWW-Authenticate"), rec.Body.String())
	}
	assertCode(t, rec, "auth_not_configured")
	if strings.Contains(rec.Body.String(), fakeAPIKey) || strings.Contains(logs.String(), fakeAPIKey) {
		t.Fatal("key leaked")
	}
}

func TestAPIKeyChecksInOrder(t *testing.T) {
	rg := newRig(t, nil)
	rec := call(rg.h, http.MethodPost, "/mcp", map[string]string{
		"Origin":               "https://evil.example",
		"Authorization":        "Bearer " + fakeAPIKey,
		"MCP-Protocol-Version": "2026-07-28",
	}, toolsList())
	if rec.Code != http.StatusForbidden || rg.verifyHits != 0 {
		t.Fatalf("origin %d hits %d %s", rec.Code, rg.verifyHits, rec.Body.String())
	}
	assertCode(t, rec, "forbidden")
	assertNoSecret(t, rg, rec, fakeAPIKey)
	rec = call(rg.h, http.MethodPost, "/mcp", map[string]string{
		"Authorization":        "Bearer " + fakeAPIKey,
		"Content-Type":         "application/json",
		"Accept":               "application/json, text/event-stream",
		"MCP-Protocol-Version": "2025-03-26",
	}, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	if rec.Code != http.StatusOK || rg.verifyHits != 1 || !strings.Contains(rec.Body.String(), `"name":"whoami"`) {
		t.Fatalf("version %d hits %d %s", rec.Code, rg.verifyHits, rec.Body.String())
	}
	assertNoSecret(t, rg, rec, fakeAPIKey)
}

func TestAPIKeyIgnoredOutsideBearer(t *testing.T) {
	rg := newRig(t, nil)
	plain := wwwAuth(false)
	for _, tc := range []struct{ name, auth, target string }{
		{name: "query", target: "/mcp?access_token=" + fakeAPIKey},
		{name: "basic", auth: "Basic " + fakeAPIKey},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hdr := map[string]string{"MCP-Protocol-Version": "2026-07-28"}
			if tc.auth != "" {
				hdr["Authorization"] = tc.auth
			}
			target := tc.target
			if target == "" {
				target = "/mcp"
			}
			rec := call(rg.h, http.MethodPost, target, hdr, toolsList())
			if rec.Code != http.StatusUnauthorized || rec.Header().Get("WWW-Authenticate") != plain || rg.verifyHits != 0 {
				t.Fatalf("%d %q hits %d %s", rec.Code, rec.Header().Get("WWW-Authenticate"), rg.verifyHits, rec.Body.String())
			}
			assertNoSecret(t, rg, rec, fakeAPIKey)
		})
	}
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(toolsList()))
	req.Header.Add("Authorization", "Bearer "+fakeAPIKey)
	req.Header.Add("Authorization", "Bearer "+fakeAPIKey)
	req.Header.Set("MCP-Protocol-Version", "2026-07-28")
	rec := httptest.NewRecorder()
	rg.h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized || rec.Header().Get("WWW-Authenticate") != plain || rg.verifyHits != 0 {
		t.Fatalf("two headers %d %q hits %d", rec.Code, rec.Header().Get("WWW-Authenticate"), rg.verifyHits)
	}
	assertNoSecret(t, rg, rec, fakeAPIKey)
}

func TestBareAPIKey(t *testing.T) {
	rg := newRig(t, nil)
	rec := call(rg.h, http.MethodPost, "/mcp", authHdr("asm_"), toolsList())
	if rec.Code != http.StatusUnauthorized || rec.Header().Get("WWW-Authenticate") != wwwAuth(true) || rg.verifyHits != 1 || string(rg.lastVerify) != `{"key":"asm_"}` {
		t.Fatalf("%d %q hits %d body %s resp %s", rec.Code, rec.Header().Get("WWW-Authenticate"), rg.verifyHits, rg.lastVerify, rec.Body.String())
	}
	assertNoSecret(t, rg, rec, "asm_")
}

func wwwAuth(invalid bool) string {
	meta := `resource_metadata="` + config.Config{PublicURL: "https://assemble.example.com/mcp"}.MetadataURL() + `"`
	if invalid {
		return `Bearer error="invalid_token", ` + meta
	}
	return "Bearer " + meta
}

func assertUnavailable(t *testing.T, rg *rig, rec *httptest.ResponseRecorder) {
	t.Helper()
	if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("WWW-Authenticate") != "" {
		t.Fatalf("%d %q %s", rec.Code, rec.Header().Get("WWW-Authenticate"), rec.Body.String())
	}
	assertCode(t, rec, "unavailable")
	if !strings.Contains(rec.Body.String(), `"message":"temporarily unavailable"`) {
		t.Fatal(rec.Body.String())
	}
	assertNoSecret(t, rg, rec, fakeAPIKey)
}

func assertNoSecret(t *testing.T, rg *rig, rec *httptest.ResponseRecorder, secret string) {
	t.Helper()
	if strings.Contains(rec.Body.String(), secret) || strings.Contains(rg.logs.String(), secret) {
		t.Fatalf("secret leaked status %d body %s log %s", rec.Code, rec.Body.String(), rg.logs.String())
	}
}

func fixedStatus(status int, body string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})
}
