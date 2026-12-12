// Package mcp runs the MCP endpoint for AI assistants.
//
// The listener is off unless MCP_PUBLIC_URL is set. Run and Healthcheck
// fail closed when it is unset. Mount adds no server in that case, so
// assemble all keeps running with only the gateway port. When the URL is
// set, Run listens on MCP_HTTP_ADDR (default :8084) and Mount listens on
// that same address. Nothing calls this service in-process. The operator's
// reverse proxy routes /mcp to this listener.
package mcp

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/Izmno/groundwork/app" // pragma: allowlist secret

	"github.com/Izmno/assemble/pkg/httpsvc"                   // pragma: allowlist secret
	"github.com/Izmno/assemble/pkg/runtime"                   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/mcp/internal/config"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/mcp/internal/httpapi" // pragma: allowlist secret
)

const name = "mcp"

// Run serves the MCP endpoint until the process is signaled.
// It returns an error when MCP_PUBLIC_URL is unset or the configuration
// does not load, so the process can exit 1 without opening a port.
func Run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if err := requirePublicURL(cfg); err != nil {
		return err
	}
	logger := runtime.ProcessLogger()
	slog.SetDefault(logger)
	app.Main(func(ctx context.Context, a *app.App) error {
		a.Add(httpsvc.New("http", cfg.HTTP.Addr, handler(a, cfg)))
		return a.Run(ctx)
	}, app.WithLogger(logger), app.WithDrainDelay(runtime.DrainDelay))
	return nil
}

// Mount registers the MCP listener on a when MCP_PUBLIC_URL is set.
// The returned handler is always nil: this is a public edge, and no
// other service calls it in-process. An unset URL adds no server.
func Mount(_ context.Context, a *app.App, _ runtime.Deps) (http.Handler, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}
	if cfg.PublicURL == "" {
		return nil, nil
	}
	a.Add(httpsvc.New(name, cfg.HTTP.Addr, handler(a, cfg)))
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

func handler(a *app.App, cfg config.Config) http.Handler {
	allowed := make([]string, 0, 1+len(cfg.AllowedOrigins))
	allowed = append(allowed, cfg.PublicURL)
	allowed = append(allowed, cfg.AllowedOrigins...)
	return httpapi.New(allowed, func() bool {
		return a.State() == app.StateRunning
	}, runtime.Logger(name, cfg.Log.Level))
}
