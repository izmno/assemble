// Package mcp runs the MCP endpoint for AI assistants.
//
// The listener is off unless MCP_PUBLIC_URL is set. Run and Healthcheck
// fail closed when it is unset. Mount adds no server in that case, so
// assemble all keeps running with only the gateway port. When the URL is
// set, Run listens on MCP_HTTP_ADDR (default :8084) and Mount listens on
// that same address. Nothing calls this service in-process. The operator's
// reverse proxy routes /mcp and /.well-known/oauth-protected-resource* to
// this listener.
//
// MCP_OIDC_ISSUER is the OIDC issuer for bearer tokens. Empty leaves
// sign-in unconfigured: /mcp answers 503 and /readyz stays 200.
// MCP_OIDC_AUDIENCES is the comma-separated audience list; the default is
// the MCP resource URL. When the issuer is set, Run requires
// MCP_ACCOUNTS_BASE_URL. Mount uses the in-process accounts handler when
// one is registered and ignores that URL.
//
// When MCP sign-in is configured, /mcp also accepts an API key sent as
// "Authorization: Bearer asm_...". The key is checked with the accounts
// API key verify call. No extra configuration is required.
package mcp

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/Izmno/groundwork/app" // pragma: allowlist secret

	"github.com/Izmno/assemble/pkg/httpsvc"                    // pragma: allowlist secret
	"github.com/Izmno/assemble/pkg/inproc"                     // pragma: allowlist secret
	"github.com/Izmno/assemble/pkg/runtime"                    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/mcp/internal/accounts" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/mcp/internal/config"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/mcp/internal/httpapi"  // pragma: allowlist secret
)

const name = "mcp"

// Run serves the MCP endpoint until the process is signaled.
// It returns an error when MCP_PUBLIC_URL is unset, when the issuer is
// set without MCP_ACCOUNTS_BASE_URL, or when the configuration does not
// load, so the process can exit 1 without opening a port.
func Run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if err := requirePublicURL(cfg); err != nil {
		return err
	}
	users, err := accountsClient(cfg, runtime.Deps{})
	if err != nil {
		return err
	}
	logger := runtime.ProcessLogger()
	slog.SetDefault(logger)
	app.Main(func(ctx context.Context, a *app.App) error {
		a.Add(httpsvc.New("http", cfg.HTTP.Addr, handler(a, cfg, users)))
		return a.Run(ctx)
	}, app.WithLogger(logger), app.WithDrainDelay(runtime.DrainDelay))
	return nil
}

// Mount registers the MCP listener on a when MCP_PUBLIC_URL is set.
// The returned handler is always nil: this is a public edge, and no
// other service calls it in-process. An unset URL adds no server.
// When the issuer is set, an in-process accounts handler is used and
// MCP_ACCOUNTS_BASE_URL is ignored. Otherwise that URL is required.
func Mount(_ context.Context, a *app.App, deps runtime.Deps) (http.Handler, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}
	if cfg.PublicURL == "" {
		return nil, nil
	}
	users, err := accountsClient(cfg, deps)
	if err != nil {
		return nil, err
	}
	a.Add(httpsvc.New(name, cfg.HTTP.Addr, handler(a, cfg, users)))
	return nil, nil
}

// Healthcheck exits successfully when this process's /readyz returns 200.
// It fails when MCP_PUBLIC_URL is unset, so a disabled process is not ready.
func Healthcheck() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if err := requirePublicURL(cfg); err != nil {
		return err
	}
	return httpsvc.Probe(cfg.HTTP.Addr)
}

func requirePublicURL(cfg config.Config) error {
	if cfg.PublicURL == "" {
		return errors.New("missing MCP_PUBLIC_URL")
	}
	return nil
}

func accountsClient(cfg config.Config, deps runtime.Deps) (*accounts.Client, error) {
	if cfg.OIDC.Issuer == "" {
		return nil, nil
	}
	if h := deps.Handler(runtime.Accounts); h != nil {
		return accounts.New(inproc.BaseURL, inproc.Client(h)), nil
	}
	if cfg.Accounts.BaseURL == "" {
		return nil, errors.New("missing MCP_ACCOUNTS_BASE_URL")
	}
	return accounts.New(cfg.Accounts.BaseURL, nil), nil
}

func handler(a *app.App, cfg config.Config, users *accounts.Client) http.Handler {
	return httpapi.New(cfg, users, func() bool {
		return a.State() == app.StateRunning
	}, runtime.Logger(name, cfg.Log.Level))
}
