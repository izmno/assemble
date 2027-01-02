// Package mcp runs the MCP endpoint for AI assistants.
//
// The MCP protocol is the official Go SDK, served statelessly, so any
// replica can answer a request. Tools are defined in internal/tools.
//
// The listener is off unless MCP_PUBLIC_URL is set. Run and Healthcheck
// fail closed when it is unset. Mount adds no server in that case, so
// assemble all keeps running with only the gateway port. When the URL is
// set, Run listens on MCP_HTTP_ADDR (default :8084) and Mount listens on
// that same address. The operator's reverse proxy routes /mcp and
// /.well-known/oauth-protected-resource* to this listener.
//
// MCP_DB_DSN is the MySQL DSN for one connection record per user and
// client. MCP_DB_DSN_FILE is accepted too. Records are off when the DSN
// is empty, and the service behaves as it did without them. When the DSN
// is set, Mount returns an internal handler that lists and ends those
// records. That handler is for in-process callers only and is never added
// to the public listener. Run does not serve it.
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
//
// MCP_BOARD_BASE_URL is the board base URL for the work tools.
// Run and Mount use an in-process board handler when one is registered
// and otherwise this URL. They return "missing MCP_BOARD_BASE_URL" only
// when the listener and sign-in are both configured and neither source is
// available. With sign-in off, an unset URL leaves those tools unavailable
// and the process still starts.
//
// MCP_STATIONS_BASE_URL is the optional stations base URL for list_lines.
// Run and Mount use an in-process stations handler when one is registered
// and otherwise this URL. An unset URL or a stations service that is down
// leaves list_lines unavailable and does not stop start-up.
package mcp

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/Izmno/groundwork/app" // pragma: allowlist secret

	"github.com/Izmno/assemble/pkg/httpsvc"                       // pragma: allowlist secret
	"github.com/Izmno/assemble/pkg/inproc"                        // pragma: allowlist secret
	"github.com/Izmno/assemble/pkg/runtime"                       // pragma: allowlist secret
	"github.com/Izmno/assemble/services/mcp/internal/accounts"    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/mcp/internal/board"       // pragma: allowlist secret
	"github.com/Izmno/assemble/services/mcp/internal/config"      // pragma: allowlist secret
	"github.com/Izmno/assemble/services/mcp/internal/connections" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/mcp/internal/httpapi"     // pragma: allowlist secret
	"github.com/Izmno/assemble/services/mcp/internal/stations"    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/mcp/internal/store"       // pragma: allowlist secret
)

const name = "mcp"

// Run serves the MCP endpoint until the process is signaled.
// It returns an error when MCP_PUBLIC_URL is unset, when the issuer is
// set without MCP_ACCOUNTS_BASE_URL, when sign-in is configured without
// a board, when MCP_DB_DSN is set and the database cannot be opened,
// when the MCP server cannot be built, or when the configuration does
// not load, so the process can exit 1 without opening a port.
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
	boardAPI, err := boardClient(cfg, runtime.Deps{})
	if err != nil {
		return err
	}
	stationsAPI := stationsClient(cfg, runtime.Deps{})
	logger := runtime.ProcessLogger()
	slog.SetDefault(logger)
	app.Main(func(ctx context.Context, a *app.App) error {
		conns, err := openStore(ctx, a, cfg, logger)
		if err != nil {
			return err
		}
		h, err := handler(a, cfg, users, conns, boardAPI, stationsAPI)
		if err != nil {
			return err
		}
		a.Add(httpsvc.New("http", cfg.HTTP.Addr, h))
		return a.Run(ctx)
	}, app.WithLogger(logger), app.WithDrainDelay(runtime.DrainDelay))
	return nil
}

// Mount registers the MCP listener on a when MCP_PUBLIC_URL is set.
// An unset URL adds no server. When the issuer is set, an in-process
// accounts handler is used and MCP_ACCOUNTS_BASE_URL is ignored.
// Otherwise that URL is required. The board is the in-process handler
// when one is registered, and MCP_BOARD_BASE_URL otherwise. That URL is
// required only when sign-in is configured and no in-process board is
// registered. Stations is the in-process handler when one is registered,
// and MCP_STATIONS_BASE_URL otherwise. An unset stations URL does not
// stop Mount. When MCP_DB_DSN is set, the returned handler lists and ends
// connection records for in-process callers. It is nil when records are off.
func Mount(ctx context.Context, a *app.App, deps runtime.Deps) (http.Handler, error) {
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
	boardAPI, err := boardClient(cfg, deps)
	if err != nil {
		return nil, err
	}
	stationsAPI := stationsClient(cfg, deps)
	log := runtime.Logger(name, cfg.Log.Level)
	conns, err := openStore(ctx, a, cfg, log)
	if err != nil {
		return nil, err
	}
	h, err := handler(a, cfg, users, conns, boardAPI, stationsAPI)
	if err != nil {
		return nil, err
	}
	a.Add(httpsvc.New(name, cfg.HTTP.Addr, h))
	if conns == nil {
		return nil, nil
	}
	return httpapi.NewInternal(conns, log), nil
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

// boardClient prefers the in-process board handler. A nil client means the
// tools that read the board report it as unavailable. The URL is required
// only when the listener and sign-in are both configured.
func boardClient(cfg config.Config, deps runtime.Deps) (*board.Client, error) {
	if h := deps.Handler(runtime.Board); h != nil {
		return board.NewWithClient(inproc.BaseURL, inproc.Client(h)), nil
	}
	if cfg.Board.BaseURL != "" {
		return board.New(cfg.Board.BaseURL), nil
	}
	if cfg.PublicURL != "" && cfg.OIDC.Issuer != "" {
		return nil, errors.New("missing MCP_BOARD_BASE_URL")
	}
	return nil, nil
}

// stationsClient prefers the in-process stations handler. A nil client
// means list_lines reports stations as unavailable. The URL is never
// required at start-up.
func stationsClient(cfg config.Config, deps runtime.Deps) *stations.Client {
	if h := deps.Handler(runtime.Stations); h != nil {
		return stations.NewWithClient(inproc.BaseURL, inproc.Client(h))
	}
	if cfg.Stations.BaseURL != "" {
		return stations.New(cfg.Stations.BaseURL)
	}
	return nil
}

func openStore(ctx context.Context, a *app.App, cfg config.Config, log *slog.Logger) (*connections.Service, error) {
	if cfg.DB.DSN == "" {
		log.Warn("connection records are off")
		return nil, nil
	}
	db, err := store.Open(cfg.DB.DSN)
	if err != nil {
		return nil, err
	}
	if err := store.Wait(ctx, db, 60*time.Second); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := store.Migrate(cfg.DB.DSN); err != nil {
		_ = db.Close()
		return nil, err
	}
	// The pool is registered before HTTP so it stops last, after requests drain.
	a.Add(app.FromCloser("mysql-mcp", db))
	return connections.New(store.NewMySQL(db), nil), nil
}

func handler(a *app.App, cfg config.Config, users *accounts.Client, conns *connections.Service, boardAPI *board.Client, stationsAPI *stations.Client) (http.Handler, error) {
	var opts []httpapi.Option
	if conns != nil {
		opts = append(opts, httpapi.WithConnections(conns))
	}
	if boardAPI != nil {
		opts = append(opts, httpapi.WithBoard(boardAPI))
	}
	if stationsAPI != nil {
		opts = append(opts, httpapi.WithStations(stationsAPI))
	}
	return httpapi.New(cfg, users, func() bool {
		return a.State() == app.StateRunning
	}, runtime.Logger(name, cfg.Log.Level), opts...)
}
