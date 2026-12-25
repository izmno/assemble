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

func validGatewayEnv(secret string) map[string]string {
	return map[string]string{
		"GATEWAY_ACCOUNTS_BASE_URL":  "http://accounts:8080",
		"GATEWAY_STATIONS_BASE_URL":  "http://stations:8080",
		"GATEWAY_BOARD_BASE_URL":     "http://board:8080",
		"GATEWAY_OIDC_ISSUER":        "https://auth.example.com",
		"GATEWAY_OIDC_CLIENT_ID":     "assemble",
		"GATEWAY_OIDC_CLIENT_SECRET": secret,
		"GATEWAY_OIDC_REDIRECT_URL":  "https://assemble.example.com/auth/callback",
		"GATEWAY_SESSION_SECRET":     secret,
	}
}

func loadGateway(t *testing.T, env map[string]string) (config.Config, error) {
	t.Helper()
	return conf.Load[config.Config](conf.Prefix("GATEWAY"), conf.Strict(), conf.FromMap(env))
}

func TestGWSET01_ValidArtifactsSettingsLoad(t *testing.T) {
	secret := strings.Repeat("s", 32)
	env := validGatewayEnv(secret)
	env["GATEWAY_ARTIFACTS_BASE_URL"] = "http://artifacts:8080"
	env["GATEWAY_ARTIFACTS_MAX_ARTIFACT_BYTES"] = "10485760"
	cfg, err := loadGateway(t, env)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Artifacts.BaseURL != "http://artifacts:8080" || cfg.Artifacts.MaxArtifactBytes != 10485760 {
		t.Fatalf("artifacts %+v", cfg.Artifacts)
	}

	for _, addr := range []string{
		"http://artifacts:8080",
		"https://artifacts.example.com/base",
		"HTTP://artifacts:8080",
	} {
		env["GATEWAY_ARTIFACTS_BASE_URL"] = addr
		cfg, err := loadGateway(t, env)
		if err != nil {
			t.Fatalf("%s: %v", addr, err)
		}
		if cfg.Artifacts.BaseURL != addr {
			t.Fatalf("addr %q got %q", addr, cfg.Artifacts.BaseURL)
		}
	}
}

func TestGWSET02_ArtifactsAddressOptional(t *testing.T) {
	secret := strings.Repeat("s", 32)
	cfg, err := loadGateway(t, validGatewayEnv(secret))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Artifacts.BaseURL != "" {
		t.Fatalf("absent address %q", cfg.Artifacts.BaseURL)
	}

	env := validGatewayEnv(secret)
	env["GATEWAY_ARTIFACTS_BASE_URL"] = ""
	cfg, err = loadGateway(t, env)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Artifacts.BaseURL != "" {
		t.Fatalf("empty address %q", cfg.Artifacts.BaseURL)
	}
}

func TestGWSET03_DefaultArtifactsLimit(t *testing.T) {
	secret := strings.Repeat("s", 32)
	cfg, err := loadGateway(t, validGatewayEnv(secret))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Artifacts.MaxArtifactBytes != 10485760 {
		t.Fatalf("default limit %d", cfg.Artifacts.MaxArtifactBytes)
	}

	env := validGatewayEnv(secret)
	env["GATEWAY_ARTIFACTS_MAX_ARTIFACT_BYTES"] = "1"
	cfg, err = loadGateway(t, env)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Artifacts.MaxArtifactBytes != 1 {
		t.Fatalf("limit %d", cfg.Artifacts.MaxArtifactBytes)
	}

	env["GATEWAY_ARTIFACTS_MAX_ARTIFACT_BYTES"] = "9223372036854775807"
	cfg, err = loadGateway(t, env)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Artifacts.MaxArtifactBytes != 9223372036854775807 {
		t.Fatalf("max limit %d", cfg.Artifacts.MaxArtifactBytes)
	}
}

func TestGWSET04_RejectsInvalidArtifactsAddress(t *testing.T) {
	secret := strings.Repeat("s", 32)
	for _, addr := range []string{"artifacts:8080", "/artifacts", "ftp://artifacts", "http://", " "} {
		env := validGatewayEnv(secret)
		env["GATEWAY_ARTIFACTS_BASE_URL"] = addr
		_, err := loadGateway(t, env)
		if err == nil {
			t.Fatalf("%q: expected error", addr)
		}
		if !strings.Contains(err.Error(), "GATEWAY_ARTIFACTS_BASE_URL") {
			t.Fatalf("%q: %v", addr, err)
		}
		if strings.TrimSpace(addr) != "" && strings.Contains(err.Error(), addr) {
			t.Fatalf("%q: error printed the address: %v", addr, err)
		}
	}

	env := validGatewayEnv(secret)
	env["GATEWAY_ARTIFACTS_BASE_URL"] = "ftp://user:s3cret-value@artifacts"
	_, err := loadGateway(t, env)
	if err == nil {
		t.Fatal("expected error")
	}
	if strings.Contains(err.Error(), "s3cret-value") || strings.Contains(err.Error(), "ftp://user") {
		t.Fatalf("refused start printed the address: %v", err)
	}
}

func TestGWSET05_RejectsInvalidArtifactsLimit(t *testing.T) {
	secret := strings.Repeat("s", 32)
	for _, limit := range []string{"0", "-1", "", "ten", "1.5", "1.048576e+07", "9223372036854775808"} {
		env := validGatewayEnv(secret)
		env["GATEWAY_ARTIFACTS_MAX_ARTIFACT_BYTES"] = limit
		_, err := loadGateway(t, env)
		if err == nil {
			t.Fatalf("%q: expected error", limit)
		}
		if !strings.Contains(err.Error(), "GATEWAY_ARTIFACTS_MAX_ARTIFACT_BYTES") {
			t.Fatalf("%q: %v", limit, err)
		}
	}
}

func TestGWSET04And05_BothInvalidSettingsNamed(t *testing.T) {
	secret := strings.Repeat("s", 32)
	env := validGatewayEnv(secret)
	env["GATEWAY_ARTIFACTS_BASE_URL"] = "artifacts:8080"
	env["GATEWAY_ARTIFACTS_MAX_ARTIFACT_BYTES"] = "0"
	_, err := loadGateway(t, env)
	if err == nil {
		t.Fatal("expected error")
	}
	msg := err.Error()
	if !strings.Contains(msg, "GATEWAY_ARTIFACTS_BASE_URL") || !strings.Contains(msg, "GATEWAY_ARTIFACTS_MAX_ARTIFACT_BYTES") {
		t.Fatalf("both names: %v", err)
	}
}

func TestGWSET08_UnknownArtifactsNamesRefused(t *testing.T) {
	secret := strings.Repeat("s", 32)
	for _, name := range []string{
		"GATEWAY_ARTIFACTS_BASE_URI",
		"GATEWAY_ARTIFACTS_BASE_URL_FILE",
		"GATEWAY_ARTIFACTS_MAX_ARTIFACT_BYTES_FILE",
	} {
		env := validGatewayEnv(secret)
		env[name] = "http://artifacts:8080"
		_, err := loadGateway(t, env)
		if err == nil {
			t.Fatalf("%s: expected error", name)
		}
		if !strings.Contains(err.Error(), name) {
			t.Fatalf("%s: %v", name, err)
		}
	}
}

func TestGWSET09_ExistingStationsURLStillRequiredAtStart(t *testing.T) {
	secret := strings.Repeat("s", 32)
	env := validGatewayEnv(secret)
	delete(env, "GATEWAY_STATIONS_BASE_URL")
	cfg, err := loadGateway(t, env)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Stations.BaseURL != "" {
		t.Fatalf("stations %q", cfg.Stations.BaseURL)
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
