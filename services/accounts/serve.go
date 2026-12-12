// Package accounts runs the accounts service.
//
// Run listens on ACCOUNTS_HTTP_ADDR. Mount registers the database on a shared
// groundwork app and returns the HTTP handler for in-process callers. Mount
// does not open a port: assemble all is the only public listener, and that
// listener is the gateway.
package accounts

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/Izmno/groundwork/app" // pragma: allowlist secret

	"github.com/Izmno/assemble/pkg/httpsvc"                         // pragma: allowlist secret
	"github.com/Izmno/assemble/pkg/runtime"                         // pragma: allowlist secret
	"github.com/Izmno/assemble/services/accounts/internal/apikeys"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/accounts/internal/config"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/accounts/internal/httpapi"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/accounts/internal/identity" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/accounts/internal/store"    // pragma: allowlist secret
)

// Run serves the accounts HTTP API until the process is signaled.
func Run() {
	logger := runtime.ProcessLogger()
	slog.SetDefault(logger)
	app.Main(func(ctx context.Context, a *app.App) error {
		h, cfg, err := setup(ctx, a)
		if err != nil {
			return err
		}
		a.Add(httpsvc.New("http", cfg.HTTP.Addr, h))
		return a.Run(ctx)
	}, app.WithLogger(logger), app.WithDrainDelay(runtime.DrainDelay))
}

// Mount prepares accounts on a and returns its API handler. The handler is
// not listening; callers in the same process use it through pkg/inproc.
func Mount(ctx context.Context, a *app.App, _ runtime.Deps) (http.Handler, error) {
	h, _, err := setup(ctx, a)
	return h, err
}

// Migrate applies the SQL migrations and returns.
func Migrate() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	db, err := store.Open(cfg.DB.DSN)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := store.Wait(context.Background(), db, 60*time.Second); err != nil {
		return err
	}
	return store.Migrate(cfg.DB.DSN)
}

// Healthcheck exits successfully when this process's /readyz returns 200.
func Healthcheck() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	return httpsvc.Probe(cfg.HTTP.Addr)
}

func setup(ctx context.Context, a *app.App) (http.Handler, config.Config, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, config.Config{}, err
	}
	log := runtime.Logger(runtime.Accounts, cfg.Log.Level)
	db, err := store.Open(cfg.DB.DSN)
	if err != nil {
		return nil, config.Config{}, err
	}
	if err := store.Wait(ctx, db, 60*time.Second); err != nil {
		_ = db.Close()
		return nil, config.Config{}, err
	}
	if err := store.Migrate(cfg.DB.DSN); err != nil {
		_ = db.Close()
		return nil, config.Config{}, err
	}
	mysqlStore := store.NewMySQL(db)
	svc := identity.New(mysqlStore, cfg.Session.TTL)
	keys := apikeys.New(mysqlStore)
	handler := httpapi.Router(httpapi.New(svc, keys, db, func() bool {
		return a.State() == app.StateRunning
	}, log))
	// The pool is registered before HTTP so it stops last, after requests drain.
	a.Add(app.FromCloser("mysql", db))
	return handler, cfg, nil
}
