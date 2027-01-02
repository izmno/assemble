package httpapi_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Izmno/assemble/services/mcp/internal/config"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/mcp/internal/httpapi"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/mcp/internal/stations" // pragma: allowlist secret
)

func TestMCP_LINES_04_http(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/lines" {
			http.Error(w, "bad lines request", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"lines":[{"id":"1b7eaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","name":"Main line","createdAt":"2026-12-13T12:00:00Z"}]}`)
	}))
	defer srv.Close()

	rg := newRig(t, nil)
	cfg := config.Config{PublicURL: "https://assemble.example.com/mcp"}
	cfg.OIDC.Issuer = rg.idp.URL
	h, err := httpapi.New(cfg, rg.users, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), httpapi.WithStations(stations.New(srv.URL)))
	if err != nil {
		t.Fatal(err)
	}
	body := rpcBody("tools/call", 1, map[string]any{
		"name":      "list_lines",
		"arguments": map[string]any{},
		"_meta":     protocolMeta("", ""),
	})
	unsigned := call(h, http.MethodPost, "/mcp", map[string]string{
		"Content-Type":         "application/json",
		"Accept":               "application/json, text/event-stream",
		"MCP-Protocol-Version": "2026-07-28",
		"Mcp-Method":           "tools/call",
		"Mcp-Name":             "list_lines",
	}, body)
	if unsigned.Code != http.StatusUnauthorized {
		t.Fatalf("unsigned %d %s", unsigned.Code, unsigned.Body.String())
	}

	tokenHdr := authHdr(rg.token(t))
	tokenHdr["Mcp-Method"] = "tools/call"
	tokenHdr["Mcp-Name"] = "list_lines"
	keyHdr := authHdr(fakeAPIKey)
	keyHdr["Mcp-Method"] = "tools/call"
	keyHdr["Mcp-Name"] = "list_lines"
	token := call(h, http.MethodPost, "/mcp", tokenHdr, body)
	key := call(h, http.MethodPost, "/mcp", keyHdr, body)
	if token.Code != http.StatusOK || key.Code != http.StatusOK || token.Body.String() != key.Body.String() {
		t.Fatalf("token %d %s\nkey %d %s", token.Code, token.Body.String(), key.Code, key.Body.String())
	}
	if strings.Contains(token.Body.String(), `"isError":true`) || !strings.Contains(token.Body.String(), `"name":"Main line"`) || !strings.Contains(token.Body.String(), `"isFirst":true`) {
		t.Fatal(token.Body.String())
	}
}

func TestMCP_LINES_06_http(t *testing.T) {
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "down", http.StatusInternalServerError)
	}))
	defer down.Close()

	rg := newRig(t, nil)
	cfg := config.Config{PublicURL: "https://assemble.example.com/mcp"}
	cfg.OIDC.Issuer = rg.idp.URL
	h, err := httpapi.New(cfg, rg.users, nil, slog.New(slog.NewTextHandler(io.Discard, nil)), httpapi.WithStations(stations.New(down.URL)))
	if err != nil {
		t.Fatal(err)
	}
	body := rpcBody("tools/call", 1, map[string]any{
		"name":      "list_lines",
		"arguments": map[string]any{},
		"_meta":     protocolMeta("", ""),
	})
	hdr := authHdr(rg.token(t))
	hdr["Mcp-Method"] = "tools/call"
	hdr["Mcp-Name"] = "list_lines"
	rec := call(h, http.MethodPost, "/mcp", hdr, body)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"isError":true`) || !strings.Contains(rec.Body.String(), "unavailable") {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
}
