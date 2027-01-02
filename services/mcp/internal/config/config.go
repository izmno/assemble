// Package config loads the mcp service's environment configuration.
package config

import (
	"errors"
	"log/slog"
	"net/url"
	"strings"

	"github.com/Izmno/groundwork/conf" // pragma: allowlist secret
	"github.com/go-sql-driver/mysql"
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
	// DB is optional. An empty DSN leaves connection records off.
	DB struct {
		DSN string `env:"DSN" conf:"secret" desc:"MySQL DSN for connection records. Empty turns connection records off"`
	} `env:"DB"`
	// PublicURL is the absolute URL clients use to reach this server.
	// Empty disables the listener. A path is allowed; its origin is what
	// the Origin check compares.
	PublicURL string `env:"PUBLIC_URL" desc:"Public base URL. Empty disables the MCP listener"`
	// AllowedOrigins are extra browser origins that may call /mcp.
	// Comma-separated. The public URL's origin is always allowed too.
	AllowedOrigins []string `env:"ALLOWED_ORIGINS" desc:"Extra allowed browser origins, comma-separated"`
	OIDC           struct {
		Issuer    string   `env:"ISSUER" desc:"OIDC issuer URL. Empty disables MCP sign-in"`
		Audiences []string `env:"AUDIENCES" desc:"Accepted token audiences, comma-separated"`
	} `env:"OIDC"`
	Accounts struct {
		// BaseURL is required for assemble mcp when MCP_OIDC_ISSUER is set.
		// assemble all calls accounts in-process and ignores it.
		BaseURL string `env:"BASE_URL" desc:"Accounts base URL. Required for assemble mcp; ignored by assemble all"`
	} `env:"ACCOUNTS"`
	// Board is optional. assemble all calls the board in-process and ignores BaseURL.
	// assemble mcp needs BaseURL when sign-in is configured.
	Board struct {
		BaseURL string `env:"BASE_URL" desc:"Board base URL. Required for assemble mcp when sign-in is configured; ignored by assemble all"`
	} `env:"BOARD"`
	// Stations is optional. assemble all calls stations in-process and ignores BaseURL.
	// An empty BaseURL leaves list_lines unavailable when no in-process handler is registered.
	Stations struct {
		BaseURL string `env:"BASE_URL" desc:"Stations base URL. Optional; assemble all calls stations in-process and ignores it"`
	} `env:"STATIONS"`
}

// Load reads Config from the environment.
func Load() (Config, error) {
	return conf.Load[Config](conf.Prefix("MCP"), conf.Strict())
}

// Validate checks values the tags cannot express.
// An empty PublicURL is valid and means the listener stays off.
// An empty issuer leaves sign-in unconfigured.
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
	if c.OIDC.Issuer != "" {
		if err := absoluteHTTPURL(c.OIDC.Issuer); err != nil {
			errs = append(errs, conf.FieldError("OIDC.Issuer", err))
		}
	}
	for _, aud := range c.OIDC.Audiences {
		if strings.TrimSpace(aud) == "" {
			errs = append(errs, conf.FieldError("OIDC.Audiences", errors.New("must not be blank")))
		}
	}
	if c.Accounts.BaseURL != "" {
		if err := absoluteHTTPURL(c.Accounts.BaseURL); err != nil {
			errs = append(errs, conf.FieldError("Accounts.BaseURL", err))
		}
	}
	if c.Board.BaseURL != "" {
		if err := absoluteHTTPURL(c.Board.BaseURL); err != nil {
			errs = append(errs, conf.FieldError("Board.BaseURL", err))
		}
	}
	if c.Stations.BaseURL != "" {
		if err := absoluteHTTPURL(c.Stations.BaseURL); err != nil {
			errs = append(errs, conf.FieldError("Stations.BaseURL", err))
		}
	}
	if c.DB.DSN != "" {
		if _, err := mysql.ParseDSN(c.DB.DSN); err != nil {
			errs = append(errs, conf.FieldError("DB.DSN", errors.New("must be a MySQL DSN")))
		}
	}
	return errors.Join(errs...)
}

// ResourceURL is the MCP resource identifier. It is PublicURL without a
// trailing slash. /mcp is appended when the path does not already end in /mcp.
func (c Config) ResourceURL() string {
	raw := strings.TrimRight(c.PublicURL, "/")
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return raw
	}
	if !strings.HasSuffix(u.Path, "/mcp") {
		u.Path += "/mcp"
	}
	return u.String()
}

// MetadataPath is the protected-resource metadata path for ResourceURL.
func (c Config) MetadataPath() string {
	return "/.well-known/oauth-protected-resource" + resourcePath(c.ResourceURL())
}

// MetadataURL is the absolute metadata URL: the resource origin plus MetadataPath.
func (c Config) MetadataURL() string {
	u, err := url.Parse(c.ResourceURL())
	if err != nil || u.Scheme == "" || u.Host == "" {
		return c.MetadataPath()
	}
	return u.Scheme + "://" + u.Host + c.MetadataPath()
}

// AcceptedAudiences is the configured audience list, or the resource URL
// when the list is empty.
func (c Config) AcceptedAudiences() []string {
	if len(c.OIDC.Audiences) == 0 {
		return []string{c.ResourceURL()}
	}
	return append([]string(nil), c.OIDC.Audiences...)
}

func resourcePath(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Path == "" {
		return "/mcp"
	}
	if !strings.HasPrefix(u.Path, "/") {
		return "/" + u.Path
	}
	return u.Path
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
