// Package config loads the mcp service's environment configuration.
package config

import (
	"errors"
	"log/slog"
	"net/url"

	"github.com/Izmno/groundwork/conf" // pragma: allowlist secret
)

// Config is the mcp process configuration.
// Names are prefixed with MCP_. An empty PublicURL disables the listener.
type Config struct {
	HTTP struct {
		Addr string `env:"ADDR" default:":8084" desc:"Listen address"`
	} `env:"HTTP"`
	Log struct {
		Level slog.Level `env:"LEVEL" default:"info" desc:"Log level (debug, info, warn, error)"`
	} `env:"LOG"`
	// PublicURL is the absolute URL clients use to reach this server.
	// Empty disables the listener. A path is allowed; its origin is what
	// the Origin check compares.
	PublicURL string `env:"PUBLIC_URL" desc:"Public base URL. Empty disables the MCP listener"`
	// AllowedOrigins are extra browser origins that may call /mcp.
	// Comma-separated. The public URL's origin is always allowed too.
	AllowedOrigins []string `env:"ALLOWED_ORIGINS" desc:"Extra allowed browser origins, comma-separated"`
}

// Load reads Config from the environment.
func Load() (Config, error) {
	return conf.Load[Config](conf.Prefix("MCP"), conf.Strict())
}

// Validate checks values the tags cannot express.
// An empty PublicURL is valid and means the listener stays off.
func (c Config) Validate() error {
	var errs []error
	if c.PublicURL != "" {
		if err := absoluteHTTPURL(c.PublicURL); err != nil {
			errs = append(errs, conf.FieldError("PublicURL", err))
		}
	}
	for _, origin := range c.AllowedOrigins {
		if err := httpOrigin(origin); err != nil {
			errs = append(errs, conf.FieldError("AllowedOrigins", err))
		}
	}
	return errors.Join(errs...)
}

func absoluteHTTPURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return errors.New("must be an absolute http or https URL")
	}
	return nil
}

func httpOrigin(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") ||
		u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return errors.New("must be an http or https origin with no path, query, or fragment")
	}
	return nil
}
