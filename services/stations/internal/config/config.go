// Package config loads the stations service's environment configuration.
package config

import (
	"errors"
	"log/slog"

	"github.com/Izmno/groundwork/conf" // pragma: allowlist secret
	"github.com/go-sql-driver/mysql"
)

// Config is the stations process configuration.
// Names are prefixed with STATIONS_. The DSN is secret and also accepts
// STATIONS_DB_DSN_FILE.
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
}

// Load reads Config from the environment.
func Load() (Config, error) {
	return conf.Load[Config](conf.Prefix("STATIONS"), conf.Strict())
}

// Validate checks the DSN shape. The driver error text is not included,
// because it can echo the DSN.
func (c Config) Validate() error {
	if _, err := mysql.ParseDSN(c.DB.DSN); err != nil {
		return conf.FieldError("DB.DSN", errors.New("must be a MySQL DSN"))
	}
	return nil
}
