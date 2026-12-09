// Package gateway runs the public HTTP server.
//
// The browser talks only to this process: /api, /auth, and the embedded
// dashboard are the same origin. Run expects GATEWAY_ACCOUNTS_BASE_URL and
// calls accounts over the network. Mount, used by assemble all, calls the
// in-process accounts handler instead and does not read that URL.
package gateway

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/Izmno/groundwork/app" // pragma: allowlist secret

	"github.com/Izmno/assemble/pkg/httpsvc"                        // pragma: allowlist secret
	"github.com/Izmno/assemble/pkg/inproc"                         // pragma: allowlist secret
	"github.com/Izmno/assemble/pkg/runtime"                        // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/accounts" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/auth"     // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/config"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/httpapi"  // pragma: allowlist secret
)

// Run serves the gateway until the process is signaled.
func Run() {
	logger := runtime.ProcessLogger()
	slog.SetDefault(logger)
	app.Main(func(ctx context.Context, a *app.App) error {
		if _, err := Mount(ctx, a, runtime.Deps{}); err != nil {
			return err
		}
		return a.Run(ctx)
	}, app.WithLogger(logger), app.WithDrainDelay(runtime.DrainDelay))
}

// Mount registers OIDC discovery and the public HTTP server on a.
// When deps contains the accounts handler, calls stay in-process and
// GATEWAY_ACCOUNTS_BASE_URL is ignored. The returned handler is the public
// server, including the dashboard.
func Mount(_ context.Context, a *app.App, deps runtime.Deps) (http.Handler, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}
	log := runtime.Logger(runtime.Gateway, cfg.Log.Level)
	users, err := accountsClient(cfg, deps, log)
	if err != nil {
		return nil, err
	}
	oidcSvc := auth.NewService(cfg)
	cookies := auth.Cookies{
		SessionName: cfg.Session.CookieName,
		TxnName:     cfg.Session.OIDCCookie,
		Secret:      []byte(cfg.Session.Secret),
		Secure:      cfg.Session.Secure,
	}
	handler := httpapi.Router(httpapi.New(oidcSvc, users, cookies, func() bool {
		return a.State() == app.StateRunning
	}, log))
	// Discovery runs before the listener opens, so /readyz is not served
	// until the issuer metadata has been fetched.
	a.Add(oidcSvc)
	a.Add(httpsvc.New("http", cfg.HTTP.Addr, handler))
	return handler, nil
}

// Healthcheck exits successfully when this process's /readyz returns 200.
// assemble healthcheck uses it for the all-in-one process, whose public
// listener is the gateway. /readyz also checks accounts.
func Healthcheck() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	return httpsvc.Probe(cfg.HTTP.Addr)
}

func accountsClient(cfg config.Config, deps runtime.Deps, log *slog.Logger) (*accounts.Client, error) {
	if h := deps.Handler(runtime.Accounts); h != nil {
		log.Info("accounts client", "mode", "in-process")
		return accounts.NewWithClient(inproc.BaseURL, inproc.Client(h)), nil
	}
	if cfg.Accounts.BaseURL == "" {
		return nil, errors.New("gateway requires GATEWAY_ACCOUNTS_BASE_URL when it runs on its own")
	}
	log.Info("accounts client", "mode", "http")
	return accounts.New(cfg.Accounts.BaseURL), nil
}
