package config_test

import (
	"testing"

	"github.com/Izmno/groundwork/conf" // pragma: allowlist secret

	"github.com/Izmno/assemble/services/board/internal/config" // pragma: allowlist secret
)

func TestLoad(t *testing.T) {
	cfg, err := conf.Load[config.Config](conf.Prefix("BOARD"), conf.Strict(), conf.FromMap(map[string]string{
		"BOARD_DB_DSN": "assemble:assemble@tcp(127.0.0.1:3306)/assemble?parseTime=true",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTP.Addr != ":8080" {
		t.Fatalf("addr %q", cfg.HTTP.Addr)
	}
	if cfg.Log.Level.String() != "INFO" {
		t.Fatalf("level %s", cfg.Log.Level)
	}
}

func TestLoadAccountsBaseURL(t *testing.T) {
	cfg, err := conf.Load[config.Config](conf.Prefix("BOARD"), conf.Strict(), conf.FromMap(map[string]string{
		"BOARD_DB_DSN":            "assemble:assemble@tcp(127.0.0.1:3306)/assemble?parseTime=true",
		"BOARD_ACCOUNTS_BASE_URL": "http://accounts:8080",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Accounts.BaseURL != "http://accounts:8080" {
		t.Fatalf("base url %q", cfg.Accounts.BaseURL)
	}
	_, err = conf.Load[config.Config](conf.Prefix("BOARD"), conf.FromMap(map[string]string{
		"BOARD_DB_DSN":            "assemble:assemble@tcp(127.0.0.1:3306)/assemble?parseTime=true",
		"BOARD_ACCOUNTS_BASE_URL": "/accounts",
	}))
	if err == nil {
		t.Fatal("relative base url accepted")
	}
}

func TestLoadArtifactsBaseURL(t *testing.T) {
	cfg, err := conf.Load[config.Config](conf.Prefix("BOARD"), conf.Strict(), conf.FromMap(map[string]string{
		"BOARD_DB_DSN":             "assemble:assemble@tcp(127.0.0.1:3306)/assemble?parseTime=true",
		"BOARD_ARTIFACTS_BASE_URL": "http://artifacts:8080",
	}))
	if err != nil || cfg.Artifacts.BaseURL != "http://artifacts:8080" {
		t.Fatalf("%v %q", err, cfg.Artifacts.BaseURL)
	}
}

func TestLoadStationsBaseURL(t *testing.T) {
	cfg, err := conf.Load[config.Config](conf.Prefix("BOARD"), conf.Strict(), conf.FromMap(map[string]string{
		"BOARD_DB_DSN":            "assemble:assemble@tcp(127.0.0.1:3306)/assemble?parseTime=true",
		"BOARD_STATIONS_BASE_URL": "http://example.com",
	}))
	if err != nil || cfg.Stations.BaseURL != "http://example.com" {
		t.Fatalf("%v %q", err, cfg.Stations.BaseURL)
	}
}

func TestLoadRejectsBadDSN(t *testing.T) {
	_, err := conf.Load[config.Config](conf.Prefix("BOARD"), conf.FromMap(map[string]string{
		"BOARD_DB_DSN": "not a dsn",
	}))
	if err == nil {
		t.Fatal("expected error")
	}
}
