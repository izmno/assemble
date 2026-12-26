// Package gateway runs the public HTTP server.
//
// The browser talks only to this process: /api, /auth, and the embedded
// dashboard are the same origin. Run expects GATEWAY_ACCOUNTS_BASE_URL,
// GATEWAY_STATIONS_BASE_URL, GATEWAY_BOARD_BASE_URL, and
// GATEWAY_ARTIFACTS_BASE_URL and calls those services over the network.
// Mount, used by assemble all, calls the in-process handlers instead and
// does not read those URLs. MCP session routes use the in-process mcp
// handler when it is registered, and otherwise return an empty list or
// not found.
package gateway

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/Izmno/groundwork/app" // pragma: allowlist secret

	"github.com/Izmno/assemble/pkg/httpsvc"                         // pragma: allowlist secret
	"github.com/Izmno/assemble/pkg/inproc"                          // pragma: allowlist secret
	"github.com/Izmno/assemble/pkg/runtime"                         // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/accounts"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/artifacts" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/auth"      // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/board"     // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/config"    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/httpapi"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/mcp"       // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/stations"  // pragma: allowlist secret
)

const artifactsService = "artifacts"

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
// When deps contains the accounts, stations, board, or artifacts handler,
// those calls stay in-process and the matching base URL is ignored. The
// returned handler is the public server, including the dashboard.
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
	line, err := stationsClient(cfg, deps, log)
	if err != nil {
		return nil, err
	}
	items, err := boardClient(cfg, deps, log)
	if err != nil {
		return nil, err
	}
	types, err := artifactsClient(cfg, deps, log)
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
	srv := httpapi.New(oidcSvc, users, line, items, cookies, func() bool {
		return a.State() == app.StateRunning
	}, log).WithArtifacts(types).WithArtifactLimit(cfg.Artifacts.MaxArtifactBytes)
	if mcpHandler := deps.Handler(runtime.MCP); mcpHandler != nil {
		log.Info("mcp sessions client", "mode", "in-process")
		srv = srv.WithSessions(mcp.NewWithClient(inproc.BaseURL, inproc.Client(mcpHandler)))
	} else {
		log.Info("mcp sessions client", "mode", "off")
	}
	hub := httpapi.NewEventHub(items, log)
	srv = srv.WithEvents(hub)
	a.BeforeStop(func(context.Context) error {
		hub.Close()
		return nil
	})
	handler := httpapi.Router(srv)
	// Discovery runs before the listener opens, so /readyz is not served
	// until the issuer metadata has been fetched.
	a.Add(oidcSvc)
	a.Add(httpsvc.New("http", cfg.HTTP.Addr, handler))
	return handler, nil
}

// Healthcheck exits successfully when this process's /readyz returns 200.
// assemble healthcheck uses it for the all-in-one process, whose public
// listener is the gateway. /readyz also checks accounts, stations, and the board.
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

func stationsClient(cfg config.Config, deps runtime.Deps, log *slog.Logger) (*stations.Client, error) {
	if h := deps.Handler(runtime.Stations); h != nil {
		log.Info("stations client", "mode", "in-process")
		return stations.NewWithClient(inproc.BaseURL, inproc.Client(h)), nil
	}
	if cfg.Stations.BaseURL == "" {
		return nil, errors.New("gateway requires GATEWAY_STATIONS_BASE_URL when it runs on its own")
	}
	log.Info("stations client", "mode", "http")
	return stations.New(cfg.Stations.BaseURL), nil
}

func boardClient(cfg config.Config, deps runtime.Deps, log *slog.Logger) (*board.Client, error) {
	if h := deps.Handler(runtime.Board); h != nil {
		log.Info("board client", "mode", "in-process")
		return board.NewWithClient(inproc.BaseURL, inproc.Client(h)), nil
	}
	if cfg.Board.BaseURL == "" {
		return nil, errors.New("gateway requires GATEWAY_BOARD_BASE_URL when it runs on its own")
	}
	log.Info("board client", "mode", "http")
	return board.New(cfg.Board.BaseURL), nil
}

func artifactsClient(cfg config.Config, deps runtime.Deps, log *slog.Logger) (*artifacts.Client, error) {
	if h := deps.Handler(artifactsService); h != nil {
		log.Info("artifacts client", "mode", "in-process")
		return artifacts.NewWithClient(inproc.BaseURL, inproc.Client(h)), nil
	}
	if cfg.Artifacts.BaseURL == "" {
		return nil, errors.New("gateway requires GATEWAY_ARTIFACTS_BASE_URL when it runs on its own")
	}
	log.Info("artifacts client", "mode", "http")
	return artifacts.New(cfg.Artifacts.BaseURL), nil
}
