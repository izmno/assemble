// Package config loads the gateway's environment configuration.
package config

import (
	"errors"
	"log/slog"
	"net/url"

	"github.com/Izmno/groundwork/conf" // pragma: allowlist secret
)

// Config is the gateway process configuration.
// Names are prefixed with GATEWAY_. Secret fields also accept a _FILE
// variable pointing at a file whose contents are the value.
type Config struct {
	HTTP struct {
		Addr string `env:"ADDR" default:":8080" desc:"Listen address"`
	} `env:"HTTP"`
	Log struct {
		Level slog.Level `env:"LEVEL" default:"info" desc:"Log level (debug, info, warn, error)"`
	} `env:"LOG"`
	Accounts struct {
		// BaseURL is required for `assemble gateway`. `assemble all` calls
		// accounts in-process and ignores it.
		BaseURL string `env:"BASE_URL" desc:"Accounts base URL. Required for assemble gateway; ignored by assemble all"`
	} `env:"ACCOUNTS"`
	Stations struct {
		// BaseURL is required for `assemble gateway`. `assemble all` calls
		// stations in-process and ignores it.
		BaseURL string `env:"BASE_URL" desc:"Stations base URL. Required for assemble gateway; ignored by assemble all"`
	} `env:"STATIONS"`
	Board struct {
		// BaseURL is required for `assemble gateway`. `assemble all` calls
		// the board service in-process and ignores it.
		BaseURL string `env:"BASE_URL" desc:"Board base URL. Required for assemble gateway; ignored by assemble all"`
	} `env:"BOARD"`
	Artifacts struct {
		// BaseURL is required for `assemble gateway`. `assemble all` calls
		// artifacts in-process and ignores it.
		BaseURL string `env:"BASE_URL" desc:"Artifacts base URL. Required for assemble gateway; ignored by assemble all"`
		// MaxArtifactBytes is the global artifact size limit. The default is 10 MiB.
		MaxArtifactBytes int64 `env:"MAX_ARTIFACT_BYTES" default:"10485760" desc:"Maximum artifact size in bytes"`
	} `env:"ARTIFACTS"`
	OIDC struct {
		Issuer       string `env:"ISSUER" conf:"required,notempty" desc:"OIDC issuer URL"`
		ClientID     string `env:"CLIENT_ID" conf:"required,notempty" desc:"OIDC client id"`
		ClientSecret string `env:"CLIENT_SECRET" conf:"required,notempty,secret" desc:"OIDC client secret"`
		RedirectURL  string `env:"REDIRECT_URL" conf:"required,notempty" desc:"OIDC redirect URL registered at the issuer"`
	} `env:"OIDC"`
	Session struct {
		CookieName string `env:"COOKIE_NAME" default:"assemble_session" conf:"notempty" desc:"Session cookie name"`
		Secret     string `env:"SECRET" conf:"required,notempty,secret" desc:"HMAC key for the OIDC transaction cookie"`
		Secure     bool   `env:"SECURE" default:"true" desc:"Set the Secure flag on cookies"`
		OIDCCookie string `env:"OIDC_COOKIE" default:"assemble_oidc" conf:"notempty" desc:"Short-lived OIDC transaction cookie name"`
	} `env:"SESSION"`
}

// Load reads Config from the environment.
func Load() (Config, error) {
	return conf.Load[Config](conf.Prefix("GATEWAY"), conf.Strict())
}

// Validate checks values that the tags cannot express.
func (c Config) Validate() error {
	var errs []error
	if c.Accounts.BaseURL != "" {
		if err := absoluteURL(c.Accounts.BaseURL); err != nil {
			errs = append(errs, conf.FieldError("Accounts.BaseURL", err))
		}
	}
	if c.Stations.BaseURL != "" {
		if err := absoluteURL(c.Stations.BaseURL); err != nil {
			errs = append(errs, conf.FieldError("Stations.BaseURL", err))
		}
	}
	if c.Board.BaseURL != "" {
		if err := absoluteURL(c.Board.BaseURL); err != nil {
			errs = append(errs, conf.FieldError("Board.BaseURL", err))
		}
	}
	if c.Artifacts.BaseURL != "" {
		if err := absoluteURL(c.Artifacts.BaseURL); err != nil {
			errs = append(errs, conf.FieldError("Artifacts.BaseURL", err))
		}
	}
	if c.Artifacts.MaxArtifactBytes < 1 {
		errs = append(errs, conf.FieldError("Artifacts.MaxArtifactBytes", errors.New("must be a whole number from 1 to 9223372036854775807")))
	}
	if err := absoluteURL(c.OIDC.Issuer); err != nil {
		errs = append(errs, conf.FieldError("OIDC.Issuer", err))
	}
	if err := absoluteURL(c.OIDC.RedirectURL); err != nil {
		errs = append(errs, conf.FieldError("OIDC.RedirectURL", err))
	}
	if len(c.Session.Secret) < 32 {
		errs = append(errs, conf.FieldError("Session.Secret", errors.New("must be at least 32 characters")))
	}
	return errors.Join(errs...)
}

func absoluteURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return errors.New("must be an absolute http or https URL")
	}
	return nil
}
