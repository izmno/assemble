package config_test

import (
	"strings"
	"testing"

	"github.com/Izmno/groundwork/conf" // pragma: allowlist secret

	"github.com/Izmno/assemble/services/mcp/internal/config" // pragma: allowlist secret
)

func TestLoadDefaults(t *testing.T) {
	cfg, err := conf.Load[config.Config](conf.Prefix("MCP"), conf.Strict(), conf.FromMap(map[string]string{}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTP.Addr != ":8084" || cfg.Log.Level.String() != "INFO" || cfg.PublicURL != "" || len(cfg.AllowedOrigins) != 0 {
		t.Fatalf("%+v", cfg)
	}
}

func TestLoadAcceptsPublicURLAndOrigins(t *testing.T) {
	cfg, err := conf.Load[config.Config](conf.Prefix("MCP"), conf.Strict(), conf.FromMap(map[string]string{
		"MCP_PUBLIC_URL":      "https://assemble.example.com/mcp",
		"MCP_ALLOWED_ORIGINS": "https://app.example.com,http://localhost:3000",
	}))
	if err != nil || cfg.PublicURL != "https://assemble.example.com/mcp" || len(cfg.AllowedOrigins) != 2 {
		t.Fatalf("%v %+v", err, cfg)
	}
}

func TestLoadRejectsPublicURL(t *testing.T) {
	for _, raw := range []string{"example.com", "ftp://example.com", "/mcp"} {
		_, err := conf.Load[config.Config](conf.Prefix("MCP"), conf.Strict(), conf.FromMap(map[string]string{
			"MCP_PUBLIC_URL": raw,
		}))
		if err == nil || !strings.Contains(err.Error(), "MCP_PUBLIC_URL") {
			t.Fatalf("%q: %v", raw, err)
		}
	}
}

func TestLoadRejectsAllowedOrigins(t *testing.T) {
	for _, raw := range []string{"https://example.com/path", "https://example.com?x=1", "https://example.com#frag", "ftp://example.com", "https://user:pass@example.com"} {
		_, err := conf.Load[config.Config](conf.Prefix("MCP"), conf.Strict(), conf.FromMap(map[string]string{
			"MCP_ALLOWED_ORIGINS": raw,
		}))
		if err == nil || !strings.Contains(err.Error(), "MCP_ALLOWED_ORIGINS") {
			t.Fatalf("%q: %v", raw, err)
		}
	}
}
