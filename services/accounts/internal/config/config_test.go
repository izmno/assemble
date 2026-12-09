package config_test

import (
	"testing"
	"time"

	"github.com/Izmno/groundwork/conf" // pragma: allowlist secret

	"github.com/Izmno/assemble/services/accounts/internal/config" // pragma: allowlist secret
)

func TestLoad(t *testing.T) {
	cfg, err := conf.Load[config.Config](conf.Prefix("ACCOUNTS"), conf.Strict(), conf.FromMap(map[string]string{
		"ACCOUNTS_DB_DSN": "assemble:assemble@tcp(127.0.0.1:3306)/assemble?parseTime=true",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTP.Addr != ":8080" {
		t.Fatalf("addr %q", cfg.HTTP.Addr)
	}
	if cfg.Session.TTL != 168*time.Hour {
		t.Fatalf("ttl %s", cfg.Session.TTL)
	}
}

func TestLoadRejectsBadDSN(t *testing.T) {
	_, err := conf.Load[config.Config](conf.Prefix("ACCOUNTS"), conf.FromMap(map[string]string{
		"ACCOUNTS_DB_DSN": "not a dsn",
	}))
	if err == nil {
		t.Fatal("expected error")
	}
}
