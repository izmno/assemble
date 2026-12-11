package config_test

import (
	"testing"

	"github.com/Izmno/groundwork/conf" // pragma: allowlist secret

	"github.com/Izmno/assemble/services/stations/internal/config" // pragma: allowlist secret
)

func TestLoad(t *testing.T) {
	cfg, err := conf.Load[config.Config](conf.Prefix("STATIONS"), conf.Strict(), conf.FromMap(map[string]string{
		"STATIONS_DB_DSN": "assemble:assemble@tcp(127.0.0.1:3306)/assemble?parseTime=true",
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

func TestLoadRejectsBadDSN(t *testing.T) {
	_, err := conf.Load[config.Config](conf.Prefix("STATIONS"), conf.FromMap(map[string]string{
		"STATIONS_DB_DSN": "not a dsn",
	}))
	if err == nil {
		t.Fatal("expected error")
	}
}
