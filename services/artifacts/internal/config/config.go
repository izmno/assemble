// Package config loads the artifacts service's environment configuration.
package config

import (
	"errors"
	"log/slog"
	"net/url"
	"strconv"

	"github.com/Izmno/groundwork/conf" // pragma: allowlist secret
	"github.com/go-sql-driver/mysql"
)

// Config is the artifacts process configuration.
// Names are prefixed with ARTIFACTS_. Secret settings also accept a _FILE
// variable pointing at a file whose contents are the value.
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
	S3 struct {
		Endpoint  string `env:"ENDPOINT" conf:"required,notempty" desc:"S3-compatible endpoint URL"`
		Bucket    string `env:"BUCKET" conf:"required,notempty" desc:"Bucket that holds artifact objects"`
		Region    string `env:"REGION" default:"us-east-1" conf:"notempty" desc:"S3 region"`
		AccessKey string `env:"ACCESS_KEY" conf:"required,notempty,secret" desc:"S3 access key"`
		SecretKey string `env:"SECRET_KEY" conf:"required,notempty,secret" desc:"S3 secret key"`
		PathStyle string `env:"PATH_STYLE" default:"true" desc:"Use path-style S3 addressing (true or false)"`
	} `env:"S3"`
	MaxArtifactBytes int64 `env:"MAX_ARTIFACT_BYTES" default:"10485760" desc:"Maximum artifact size in bytes"`
	MaxTypeBytes     int64 `env:"MAX_TYPE_BYTES" default:"1048576" desc:"Maximum artifact type size in bytes"`
	RenderCacheBytes int64 `env:"RENDER_CACHE_BYTES" default:"67108864" desc:"Total size in bytes of kept rendered pages"`
}

// Load reads Config from the environment.
func Load() (Config, error) {
	return conf.Load[Config](conf.Prefix("ARTIFACTS"), conf.Strict())
}

// Validate checks values that the tags cannot express. The driver error
// text is not included, because it can echo the DSN.
func (c Config) Validate() error {
	var errs []error
	if _, err := mysql.ParseDSN(c.DB.DSN); err != nil {
		errs = append(errs, conf.FieldError("DB.DSN", errors.New("must be a MySQL DSN")))
	}
	if err := absoluteURL(c.S3.Endpoint); err != nil {
		errs = append(errs, conf.FieldError("S3.Endpoint", err))
	}
	if c.S3.PathStyle != "true" && c.S3.PathStyle != "false" {
		errs = append(errs, conf.FieldError("S3.PathStyle", errors.New("must be true or false")))
	}
	if c.MaxArtifactBytes < 1 {
		errs = append(errs, conf.FieldError("MaxArtifactBytes", errors.New("must be a whole number of 1 or more")))
	}
	if c.MaxTypeBytes < 1 {
		errs = append(errs, conf.FieldError("MaxTypeBytes", errors.New("must be a whole number of 1 or more")))
	}
	if c.RenderCacheBytes < 0 {
		errs = append(errs, conf.FieldError("RenderCacheBytes", errors.New("must be a whole number of 0 or more")))
	}
	return errors.Join(errs...)
}

// UsePathStyle reports whether S3 requests use path-style addressing.
func (c Config) UsePathStyle() bool {
	v, _ := strconv.ParseBool(c.S3.PathStyle)
	return v
}

func absoluteURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return errors.New("must be an absolute http or https URL")
	}
	return nil
}
