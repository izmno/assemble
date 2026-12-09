// Package config loads the accounts service's environment configuration.
package config

import (
	"errors"
	"log/slog"
	"time"

	"github.com/Izmno/groundwork/conf" // pragma: allowlist secret
	"github.com/go-sql-driver/mysql"
)

// Config is the accounts process configuration.
// Names are prefixed with ACCOUNTS_. The DSN is secret and also accepts
// ACCOUNTS_DB_DSN_FILE.
type Config struct {
	HTTP struct {
		Addr string `env:"ADDR" default:":8080" desc:"Listen address"`
	} `env:"HTTP"`
	Log struct {
		Level slog.Level `env:"LEVEL" default:"info" desc:"Log level (debug, info, warn, error)"`
	} `env:"LOG"`
	DB struct {
		DSN string `env:"DSN" conf:"required,notempty,secret" desc:"MySQL DSN (user:pass@tcp(host:3306)/assemble)"`
	} `env:"DB"`
	Session struct {
		TTL time.Duration `env:"TTL" default:"168h" desc:"Session lifetime"`
	} `env:"SESSION"`
}

// Load reads Config from the environment.
func Load() (Config, error) {
	return conf.Load[Config](conf.Prefix("ACCOUNTS"), conf.Strict())
}

// Validate checks the DSN shape and the session lifetime.
// The DSN error text is not included, because a driver error can echo it.
func (c Config) Validate() error {
	if _, err := mysql.ParseDSN(c.DB.DSN); err != nil {
		return conf.FieldError("DB.DSN", errors.New("must be a MySQL DSN"))
	}
	if c.Session.TTL <= 0 {
		return conf.FieldError("Session.TTL", errors.New("must be positive"))
	}
	return nil
}
