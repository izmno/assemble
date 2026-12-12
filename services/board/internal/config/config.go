// Package config loads the board service's environment configuration.
package config

import (
	"errors"
	"log/slog"
	"net/url"

	"github.com/Izmno/groundwork/conf" // pragma: allowlist secret
	"github.com/go-sql-driver/mysql"
)

// Config is the board process configuration.
// Names are prefixed with BOARD_. The DSN is secret and also accepts
// BOARD_DB_DSN_FILE. It must name the same database accounts uses: items
// reference the users table.
type Config struct {
	HTTP struct {
		Addr string `env:"ADDR" default:":8080" desc:"Listen address"`
	} `env:"HTTP"`
	Log struct {
		Level slog.Level `env:"LEVEL" default:"info" desc:"Log level (debug, info, warn, error)"`
	} `env:"LOG"`
	DB struct {
		DSN string `env:"DSN" conf:"required,notempty,secret" desc:"MySQL DSN for the shared assemble database"`
	} `env:"DB"`
	Accounts struct {
		// BaseURL is required for `assemble board`. `assemble all` calls
		// accounts in-process and ignores it.
		BaseURL string `env:"BASE_URL" desc:"Accounts base URL. Required for assemble board; ignored by assemble all"`
	} `env:"ACCOUNTS"`
}

// Load reads Config from the environment.
func Load() (Config, error) {
	return conf.Load[Config](conf.Prefix("BOARD"), conf.Strict())
}

// Validate checks the DSN shape and the accounts URL. The driver error
// text is not included, because it can echo the DSN.
func (c Config) Validate() error {
	var errs []error
	if _, err := mysql.ParseDSN(c.DB.DSN); err != nil {
		errs = append(errs, conf.FieldError("DB.DSN", errors.New("must be a MySQL DSN")))
	}
	if c.Accounts.BaseURL != "" {
		u, err := url.Parse(c.Accounts.BaseURL)
		if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
			errs = append(errs, conf.FieldError("Accounts.BaseURL", errors.New("must be an absolute http or https URL")))
		}
	}
	return errors.Join(errs...)
}
