package config_test

import (
	"strings"
	"testing"

	"github.com/Izmno/groundwork/conf" // pragma: allowlist secret

	"github.com/Izmno/assemble/services/gateway/internal/config" // pragma: allowlist secret
)

func TestLoadDefaultsAndExplicitSecureFalse(t *testing.T) {
	secret := strings.Repeat("s", 32)
	cfg, err := conf.Load[config.Config](conf.Prefix("GATEWAY"), conf.Strict(), conf.FromMap(map[string]string{
		"GATEWAY_ACCOUNTS_BASE_URL":  "http://accounts:8080",
		"GATEWAY_OIDC_ISSUER":        "https://idp.example",
		"GATEWAY_OIDC_CLIENT_ID":     "assemble",
		"GATEWAY_OIDC_CLIENT_SECRET": secret,
		"GATEWAY_OIDC_REDIRECT_URL":  "https://app.example/auth/callback",
		"GATEWAY_SESSION_SECRET":     secret,
		"GATEWAY_SESSION_SECURE":     "false",
		"GATEWAY_LOG_LEVEL":          "debug",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTP.Addr != ":8080" {
		t.Fatalf("addr %q", cfg.HTTP.Addr)
	}
	if cfg.Session.CookieName != "assemble_session" || cfg.Session.OIDCCookie != "assemble_oidc" {
		t.Fatalf("cookies %+v", cfg.Session)
	}
	if cfg.Session.Secure {
		t.Fatal("secure should be false when the variable is set")
	}
	if cfg.Log.Level.String() != "DEBUG" {
		t.Fatalf("level %s", cfg.Log.Level)
	}
}

func TestLoadSecureDefaultsTrue(t *testing.T) {
	secret := strings.Repeat("s", 32)
	cfg, err := conf.Load[config.Config](conf.Prefix("GATEWAY"), conf.FromMap(map[string]string{
		"GATEWAY_ACCOUNTS_BASE_URL":  "http://accounts:8080",
		"GATEWAY_OIDC_ISSUER":        "http://oidc.localhost:8090/assemble",
		"GATEWAY_OIDC_CLIENT_ID":     "assemble",
		"GATEWAY_OIDC_CLIENT_SECRET": secret,
		"GATEWAY_OIDC_REDIRECT_URL":  "http://localhost:8080/auth/callback",
		"GATEWAY_SESSION_SECRET":     secret,
	}))
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Session.Secure {
		t.Fatal("secure should default to true")
	}
}

func TestLoadAllowsEmptyAccountsURL(t *testing.T) {
	secret := strings.Repeat("s", 32)
	cfg, err := conf.Load[config.Config](conf.Prefix("GATEWAY"), conf.Strict(), conf.FromMap(map[string]string{
		"GATEWAY_OIDC_ISSUER":        "https://auth.example.com",
		"GATEWAY_OIDC_CLIENT_ID":     "assemble",
		"GATEWAY_OIDC_CLIENT_SECRET": secret,
		"GATEWAY_OIDC_REDIRECT_URL":  "https://assemble.example.com/auth/callback",
		"GATEWAY_SESSION_SECRET":     secret,
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Accounts.BaseURL != "" {
		t.Fatalf("base url %q", cfg.Accounts.BaseURL)
	}
}

func TestLoadAllowsEmptyStationsURL(t *testing.T) {
	secret := strings.Repeat("s", 32)
	cfg, err := conf.Load[config.Config](conf.Prefix("GATEWAY"), conf.Strict(), conf.FromMap(map[string]string{
		"GATEWAY_OIDC_ISSUER":        "https://auth.example.com",
		"GATEWAY_OIDC_CLIENT_ID":     "assemble",
		"GATEWAY_OIDC_CLIENT_SECRET": secret,
		"GATEWAY_OIDC_REDIRECT_URL":  "https://assemble.example.com/auth/callback",
		"GATEWAY_SESSION_SECRET":     secret,
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Stations.BaseURL != "" || cfg.Board.BaseURL != "" {
		t.Fatalf("stations %q board %q", cfg.Stations.BaseURL, cfg.Board.BaseURL)
	}
}

func TestLoadRejectsRelativeStationsURL(t *testing.T) {
	secret := strings.Repeat("s", 32)
	_, err := conf.Load[config.Config](conf.Prefix("GATEWAY"), conf.FromMap(map[string]string{
		"GATEWAY_STATIONS_BASE_URL":  "/stations",
		"GATEWAY_OIDC_ISSUER":        "https://auth.example.com",
		"GATEWAY_OIDC_CLIENT_ID":     "assemble",
		"GATEWAY_OIDC_CLIENT_SECRET": secret,
		"GATEWAY_OIDC_REDIRECT_URL":  "https://assemble.example.com/auth/callback",
		"GATEWAY_SESSION_SECRET":     secret,
	}))
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestLoadRejectsRelativeBoardURL(t *testing.T) {
	secret := strings.Repeat("s", 32)
	_, err := conf.Load[config.Config](conf.Prefix("GATEWAY"), conf.FromMap(map[string]string{
		"GATEWAY_BOARD_BASE_URL":     "/board",
		"GATEWAY_OIDC_ISSUER":        "https://auth.example.com",
		"GATEWAY_OIDC_CLIENT_ID":     "assemble",
		"GATEWAY_OIDC_CLIENT_SECRET": secret,
		"GATEWAY_OIDC_REDIRECT_URL":  "https://assemble.example.com/auth/callback",
		"GATEWAY_SESSION_SECRET":     secret,
	}))
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestLoadRejectsRelativeAccountsURL(t *testing.T) {
	secret := strings.Repeat("s", 32)
	_, err := conf.Load[config.Config](conf.Prefix("GATEWAY"), conf.FromMap(map[string]string{
		"GATEWAY_ACCOUNTS_BASE_URL":  "/accounts",
		"GATEWAY_OIDC_ISSUER":        "https://auth.example.com",
		"GATEWAY_OIDC_CLIENT_ID":     "assemble",
		"GATEWAY_OIDC_CLIENT_SECRET": secret,
		"GATEWAY_OIDC_REDIRECT_URL":  "https://assemble.example.com/auth/callback",
		"GATEWAY_SESSION_SECRET":     secret,
	}))
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestLoadRejectsShortSecret(t *testing.T) {
	_, err := conf.Load[config.Config](conf.Prefix("GATEWAY"), conf.FromMap(map[string]string{
		"GATEWAY_ACCOUNTS_BASE_URL":  "http://accounts:8080",
		"GATEWAY_OIDC_ISSUER":        "https://idp.example",
		"GATEWAY_OIDC_CLIENT_ID":     "assemble",
		"GATEWAY_OIDC_CLIENT_SECRET": "short",
		"GATEWAY_OIDC_REDIRECT_URL":  "https://app.example/auth/callback",
		"GATEWAY_SESSION_SECRET":     "too-short",
	}))
	if err == nil {
		t.Fatal("expected error")
	}
}
