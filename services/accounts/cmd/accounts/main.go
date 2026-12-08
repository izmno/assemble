// Command accounts serves the internal user and session API.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/Izmno/groundwork/app" // pragma: allowlist secret

	"github.com/Izmno/assemble/pkg/httpsvc"                         // pragma: allowlist secret
	"github.com/Izmno/assemble/services/accounts/internal/config"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/accounts/internal/httpapi"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/accounts/internal/identity" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/accounts/internal/store"    // pragma: allowlist secret
)

func main() {
	logger, level := newLogger()
	slog.SetDefault(logger)

	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "serve":
		case "migrate":
			if err := migrate(); err != nil {
				logger.Error("migrate", "err", err)
				os.Exit(1)
			}
			return
		case "healthcheck":
			cfg, err := config.Load()
			if err != nil || httpsvc.Probe(cfg.HTTP.Addr) != nil {
				os.Exit(1)
			}
			return
		default:
			fmt.Fprintf(os.Stderr, "usage: accounts [serve|migrate|healthcheck]\n")
			os.Exit(2)
		}
	}

	app.Main(func(ctx context.Context, a *app.App) error {
		cfg, err := config.Load()
		if err != nil {
			return err
		}
		level.Set(cfg.Log.Level)
		db, err := store.Open(cfg.DB.DSN)
		if err != nil {
			return err
		}
		if err := store.Wait(ctx, db, 60*time.Second); err != nil {
			_ = db.Close()
			return err
		}
		if err := store.Migrate(cfg.DB.DSN); err != nil {
			_ = db.Close()
			return err
		}
		svc := identity.New(store.NewMySQL(db), cfg.Session.TTL)
		handler := httpapi.Router(httpapi.New(svc, db, func() bool {
			return a.State() == app.StateRunning
		}, logger))
		// The pool is registered first so it stops last, after HTTP has drained.
		a.Add(app.FromCloser("mysql", db))
		a.Add(httpsvc.New("http", cfg.HTTP.Addr, handler))
		return a.Run(ctx)
	}, app.WithLogger(logger), app.WithDrainDelay(5*time.Second))
}

func migrate() error {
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

func newLogger() (*slog.Logger, *slog.LevelVar) {
	level := new(slog.LevelVar)
	level.Set(slog.LevelInfo)
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level}))
	return logger, level
}
