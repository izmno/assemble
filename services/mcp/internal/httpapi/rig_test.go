package httpapi_test

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Izmno/assemble/services/mcp/internal/accounts" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/mcp/internal/config"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/mcp/internal/httpapi"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/mcp/internal/oidctest" // pragma: allowlist secret
)

const userJSON = `{"id":"11111111-1111-4111-8111-111111111111","email":"ada@example.com","displayName":"Ada"}`

type rig struct {
	h    http.Handler
	idp  *oidctest.Issuer
	aud  string
	hits int
	logs bytes.Buffer
}

func newRig(t *testing.T, accountsHandler http.Handler) *rig {
	t.Helper()
	idp, err := oidctest.Start()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(idp.Close)
	rg := &rig{idp: idp}
	if accountsHandler == nil {
		accountsHandler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
	rg.h = httpapi.New(cfg, accounts.New(srv.URL, nil), nil, slog.New(slog.NewTextHandler(&rg.logs, nil)))
	return rg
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
	return map[string]string{"Authorization": "Bearer " + tok, "MCP-Protocol-Version": "2026-07-28"}
}
