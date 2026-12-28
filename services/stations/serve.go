// Package stations runs the stations service.
//
// Run listens on STATIONS_HTTP_ADDR. Mount registers the database on a shared
// groundwork app and returns the HTTP handler for in-process callers. Mount
// does not open a port: assemble all is the only public listener, and that
// listener is the gateway.
package stations

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/Izmno/groundwork/app" // pragma: allowlist secret

	"github.com/Izmno/assemble/pkg/httpsvc"                        // pragma: allowlist secret
	"github.com/Izmno/assemble/pkg/runtime"                        // pragma: allowlist secret
	"github.com/Izmno/assemble/services/stations/internal/agents"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/stations/internal/config"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/stations/internal/httpapi" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/stations/internal/line"    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/stations/internal/lines"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/stations/internal/store"   // pragma: allowlist secret
)

// Run serves the stations HTTP API until the process is signaled.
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

// Mount prepares stations on a and returns its API handler. The handler is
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

// MemoryHandler serves the stations API on an in-memory line. Tests use it
// to exercise the gateway against the real stations rules without MySQL.
func MemoryHandler() http.Handler {
	mem := line.NewMemory()
	store := agents.NewMemory()
	mem.SetAgents(store.Name)
	mem.SetWorkers(store)
	store.SetHistory(mem)
	svc := line.New(mem)
	named := agents.New(store)
	namedLines := lines.New(line.NewMemoryLines(lines.NewMemory(), mem))
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	return httpapi.Router(httpapi.New(svc, named, namedLines, nil, func() bool { return true }, log))
}

func setup(ctx context.Context, a *app.App) (http.Handler, config.Config, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, config.Config{}, err
	}
	log := runtime.Logger(runtime.Stations, cfg.Log.Level)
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
	svc := line.New(store.NewMySQL(db))
	named := agents.New(store.NewAgents(db))
	namedLines := lines.New(store.NewLines(db))
	handler := httpapi.Router(httpapi.New(svc, named, namedLines, db, func() bool {
		return a.State() == app.StateRunning
	}, log))
	// The pool is registered before HTTP so it stops last, after requests drain.
	// The name is distinct from accounts, which registers its own pool as "mysql"
	// on the same groundwork app in assemble all.
	a.Add(app.FromCloser("stations-mysql", db))
	return handler, cfg, nil
}
