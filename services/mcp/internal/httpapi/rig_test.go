package httpapi_test

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/mcp/internal/accounts"                    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/mcp/internal/config"                      // pragma: allowlist secret
	"github.com/Izmno/assemble/services/mcp/internal/connections"                 // pragma: allowlist secret
	"github.com/Izmno/assemble/services/mcp/internal/connections/connectionstest" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/mcp/internal/httpapi"                     // pragma: allowlist secret
	"github.com/Izmno/assemble/services/mcp/internal/oidctest"                    // pragma: allowlist secret
)

const userJSON = `{"id":"11111111-1111-4111-8111-111111111111","email":"ada@example.com","displayName":"Ada"}`

// verifyOK is a successful accounts verify body: the user, plus the key id and ignored fields.
const verifyOK = `{"apiKey":{"id":"22222222-2222-4222-8222-222222222222"},"user":{"id":"11111111-1111-4111-8111-111111111111","email":"ada@example.com","displayName":"Ada","avatarUrl":null,"createdAt":"2026-01-01T00:00:00Z"}}`

// fakeAPIKey is asm_ plus 43 filler characters.
var fakeAPIKey = "asm_" + strings.Repeat("A", 43)

type rig struct {
	h          http.Handler
	idp        *oidctest.Issuer
	aud        string
	hits       int
	verifyHits int
	lastVerify []byte
	validKey   string
	logs       bytes.Buffer
	users      *accounts.Client
	mem        *connectionstest.Memory
	conns      *connections.Service
	now        time.Time
}

func newRig(t *testing.T, accountsHandler http.Handler) *rig {
	t.Helper()
	idp, err := oidctest.Start()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(idp.Close)
	rg := &rig{idp: idp, validKey: fakeAPIKey}
	if accountsHandler == nil {
		accountsHandler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPost && r.URL.Path == "/v1/api-keys/verify" {
				rg.verifyHits++
				raw, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
				rg.lastVerify = raw
				w.Header().Set("Content-Type", "application/json")
				if string(raw) == `{"key":"`+rg.validKey+`"}` {
					_, _ = io.WriteString(w, verifyOK)
					return
				}
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = io.WriteString(w, `{"error":{"code":"unauthenticated","message":"authentication required"}}`)
				return
			}
			rg.hits++
			if r.URL.Path != "/v1/users" || r.URL.Query().Get("issuer") == "" || r.URL.Query().Get("subject") == "" {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, userJSON)
		})
	}
	srv := httptest.NewServer(accountsHandler)
	t.Cleanup(srv.Close)
	cfg := config.Config{PublicURL: "https://assemble.example.com/mcp"}
	cfg.OIDC.Issuer = idp.URL
	rg.aud = cfg.ResourceURL()
	rg.users = accounts.New(srv.URL, nil)
	rg.mem = connectionstest.New()
	rg.h = rg.handler()
	return rg
}

func (r *rig) handler() http.Handler {
	cfg := config.Config{PublicURL: "https://assemble.example.com/mcp"}
	cfg.OIDC.Issuer = r.idp.URL
	var opts []httpapi.Option
	if r.conns != nil {
		opts = append(opts, httpapi.WithConnections(r.conns))
	}
	h, err := httpapi.New(cfg, r.users, nil, slog.New(slog.NewTextHandler(&r.logs, nil)), opts...)
	if err != nil {
		panic(err)
	}
	return h
}

func (r *rig) useConnections(now time.Time) {
	r.now = now
	r.conns = connections.New(r.mem, func() time.Time { return r.now })
	r.h = r.handler()
}

func (r *rig) replaceUsers(c *accounts.Client) {
	r.users = c
	r.h = r.handler()
}

func (r *rig) token(t *testing.T) string {
	t.Helper()
	return r.idp.Token("user-1", r.aud)
}

func (r *rig) claims(t *testing.T, extra map[string]any) string {
	t.Helper()
	claims := map[string]any{"iss": r.idp.URL, "sub": "user-1", "aud": r.aud, "exp": int64(4_102_444_800)}
	for k, v := range extra {
		if v == nil {
			delete(claims, k)
			continue
		}
		claims[k] = v
	}
	return r.idp.Sign(claims)
}

func authHdr(tok string) map[string]string {
	return map[string]string{
		"Authorization":        "Bearer " + tok,
		"Content-Type":         "application/json",
		"Accept":               "application/json, text/event-stream",
		"MCP-Protocol-Version": "2026-07-28",
		"Mcp-Method":           "tools/list",
	}
}

func protocolMeta(name, version string) map[string]any {
	meta := map[string]any{
		"io.modelcontextprotocol/protocolVersion":    "2026-07-28",
		"io.modelcontextprotocol/clientCapabilities": map[string]any{},
	}
	if name != "" || version != "" {
		meta["io.modelcontextprotocol/clientInfo"] = map[string]any{"name": name, "version": version}
	}
	return meta
}

func toolsListBody(id any, name, version string) string {
	return rpcBody("tools/list", id, map[string]any{"_meta": protocolMeta(name, version)})
}

// whoamiCall is a tools/call for whoami. includeArgs false omits arguments.
// args is encoded when includeArgs is true, including a nil that becomes null.
func whoamiCall(id any, includeArgs bool, args any) string {
	params := map[string]any{
		"name":  "whoami",
		"_meta": protocolMeta("", ""),
	}
	if includeArgs {
		params["arguments"] = args
	}
	return rpcBody("tools/call", id, params)
}

func rpcBody(method string, id any, params map[string]any) string {
	raw, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"method":  method,
		"params":  params,
	})
	if err != nil {
		panic(err)
	}
	return string(raw)
}
