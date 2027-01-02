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
	if cfg.HTTP.Addr != ":8084" || cfg.Log.Level.String() != "INFO" || cfg.PublicURL != "" || len(cfg.AllowedOrigins) != 0 || cfg.DB.DSN != "" || cfg.Board.BaseURL != "" || cfg.Stations.BaseURL != "" {
		t.Fatalf("%+v", cfg)
	}
	if cfg.OIDC.Issuer != "" || cfg.Accounts.BaseURL != "" || len(cfg.OIDC.Audiences) != 0 {
		t.Fatalf("auth %+v %+v", cfg.OIDC, cfg.Accounts)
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

func TestResourceURL(t *testing.T) {
	c := config.Config{PublicURL: "https://assemble.example.com/mcp/"}
	if c.ResourceURL() != "https://assemble.example.com/mcp" || c.MetadataPath() != "/.well-known/oauth-protected-resource/mcp" {
		t.Fatalf("%s %s", c.ResourceURL(), c.MetadataPath())
	}
	if c.MetadataURL() != "https://assemble.example.com/.well-known/oauth-protected-resource/mcp" {
		t.Fatal(c.MetadataURL())
	}
	c.PublicURL = "https://assemble.example.com"
	if c.ResourceURL() != "https://assemble.example.com/mcp" || len(c.AcceptedAudiences()) != 1 || c.AcceptedAudiences()[0] != c.ResourceURL() {
		t.Fatalf("%s %v", c.ResourceURL(), c.AcceptedAudiences())
	}
	c.PublicURL = "https://assemble.example.com/edge/mcp"
	if c.ResourceURL() != "https://assemble.example.com/edge/mcp" || c.MetadataPath() != "/.well-known/oauth-protected-resource/edge/mcp" {
		t.Fatalf("%s %s", c.ResourceURL(), c.MetadataPath())
	}
	if c.MetadataURL() != "https://assemble.example.com/.well-known/oauth-protected-resource/edge/mcp" {
		t.Fatal(c.MetadataURL())
	}
	c.OIDC.Audiences = []string{"https://a.example", "https://b.example"}
	if got := c.AcceptedAudiences(); len(got) != 2 || got[0] != "https://a.example" || got[1] != "https://b.example" {
		t.Fatal(got)
	}
}

func TestLoadOIDCAndAccounts(t *testing.T) {
	cfg, err := conf.Load[config.Config](conf.Prefix("MCP"), conf.Strict(), conf.FromMap(map[string]string{
		"MCP_PUBLIC_URL":        "https://assemble.example.com/mcp",
		"MCP_OIDC_ISSUER":       "https://idp.example/realms/assemble",
		"MCP_OIDC_AUDIENCES":    "https://a.example, https://b.example",
		"MCP_ACCOUNTS_BASE_URL": "http://accounts.example",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.OIDC.Issuer != "https://idp.example/realms/assemble" || cfg.Accounts.BaseURL != "http://accounts.example" || len(cfg.OIDC.Audiences) != 2 {
		t.Fatalf("%+v %+v", cfg.OIDC, cfg.Accounts)
	}
}

func TestLoadDSN(t *testing.T) {
	if _, err := conf.Load[config.Config](conf.Prefix("MCP"), conf.Strict(), conf.FromMap(map[string]string{
		"MCP_DB_DSN": "assemble:assemble@tcp(127.0.0.1:3306)/assemble",
	})); err != nil {
		t.Fatal(err)
	}
	_, err := conf.Load[config.Config](conf.Prefix("MCP"), conf.Strict(), conf.FromMap(map[string]string{
		"MCP_DB_DSN": "not a dsn",
	}))
	if err == nil || strings.Contains(err.Error(), "not a dsn") || !strings.Contains(err.Error(), "MCP_DB_DSN") {
		t.Fatal(err)
	}
}

func TestLoadRejectsOIDCAndAccounts(t *testing.T) {
	cases := []struct {
		key, val string
	}{
		{key: "MCP_OIDC_ISSUER", val: "idp.example"},
		{key: "MCP_OIDC_ISSUER", val: "ftp://idp.example"},
		{key: "MCP_OIDC_AUDIENCES", val: ",https://a.example"},
		{key: "MCP_ACCOUNTS_BASE_URL", val: "/accounts"},
		{key: "MCP_ACCOUNTS_BASE_URL", val: "accounts.example"},
	}
	for _, tc := range cases {
		_, err := conf.Load[config.Config](conf.Prefix("MCP"), conf.Strict(), conf.FromMap(map[string]string{
			"MCP_PUBLIC_URL": "https://assemble.example.com/mcp",
			tc.key:           tc.val,
		}))
		if err == nil || !strings.Contains(err.Error(), tc.key) {
			t.Fatalf("%s=%q: %v", tc.key, tc.val, err)
		}
	}
}

func TestLoadBoardURL(t *testing.T) {
	cfg, err := conf.Load[config.Config](conf.Prefix("MCP"), conf.Strict(), conf.FromMap(map[string]string{
		"MCP_PUBLIC_URL":     "https://assemble.example.com/mcp",
		"MCP_OIDC_ISSUER":    "https://idp.example",
		"MCP_BOARD_BASE_URL": "https://board.example/board",
	}))
	if err != nil || cfg.Board.BaseURL != "https://board.example/board" {
		t.Fatalf("%v %+v", err, cfg.Board)
	}
	cfg, err = conf.Load[config.Config](conf.Prefix("MCP"), conf.Strict(), conf.FromMap(map[string]string{
		"MCP_PUBLIC_URL":  "https://assemble.example.com/mcp",
		"MCP_OIDC_ISSUER": "https://idp.example",
	}))
	if err != nil || cfg.Board.BaseURL != "" {
		t.Fatalf("empty url %v %+v", err, cfg.Board)
	}
	for _, raw := range []string{"board.example", "ftp://board.example", "/v1"} {
		_, err = conf.Load[config.Config](conf.Prefix("MCP"), conf.Strict(), conf.FromMap(map[string]string{
			"MCP_BOARD_BASE_URL": raw,
		}))
		if err == nil || !strings.Contains(err.Error(), "MCP_BOARD_BASE_URL") {
			t.Fatalf("%q: %v", raw, err)
		}
	}
}

// TestMCP_LINES_08 covers the optional stations URL and a value that is not an absolute http or https URL.
func TestMCP_LINES_08(t *testing.T) {
	cfg, err := conf.Load[config.Config](conf.Prefix("MCP"), conf.Strict(), conf.FromMap(map[string]string{
		"MCP_STATIONS_BASE_URL": "https://stations.example/stations",
	}))
	if err != nil || cfg.Stations.BaseURL != "https://stations.example/stations" {
		t.Fatalf("%v %+v", err, cfg.Stations)
	}
	cfg, err = conf.Load[config.Config](conf.Prefix("MCP"), conf.Strict(), conf.FromMap(map[string]string{}))
	if err != nil || cfg.Stations.BaseURL != "" {
		t.Fatalf("empty url %v %+v", err, cfg.Stations)
	}
	for _, raw := range []string{"stations:8080", "ftp://stations.example", "/v1"} {
		_, err = conf.Load[config.Config](conf.Prefix("MCP"), conf.Strict(), conf.FromMap(map[string]string{
			"MCP_STATIONS_BASE_URL": raw,
		}))
		if err == nil || !strings.Contains(err.Error(), "MCP_STATIONS_BASE_URL") {
			t.Fatalf("%q: %v", raw, err)
		}
	}
}
