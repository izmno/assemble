// Command gateway is the only HTTP server the browser talks to.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/Izmno/groundwork/app" // pragma: allowlist secret

	"github.com/Izmno/assemble/pkg/httpsvc"                        // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/accounts" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/auth"     // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/config"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/httpapi"  // pragma: allowlist secret
)

func main() {
	logger, level := newLogger()
	slog.SetDefault(logger)

	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "serve":
		case "healthcheck":
			cfg, err := config.Load()
			if err != nil || httpsvc.Probe(cfg.HTTP.Addr) != nil {
				os.Exit(1)
			}
			return
		default:
			fmt.Fprintf(os.Stderr, "usage: gateway [serve|healthcheck]\n")
			os.Exit(2)
		}
	}

	app.Main(func(ctx context.Context, a *app.App) error {
		cfg, err := config.Load()
		if err != nil {
			return err
		}
		level.Set(cfg.Log.Level)
		oidcSvc := auth.NewService(cfg)
		users := accounts.New(cfg.Accounts.BaseURL)
		cookies := auth.Cookies{
			SessionName: cfg.Session.CookieName,
			TxnName:     cfg.Session.OIDCCookie,
			Secret:      []byte(cfg.Session.Secret),
			Secure:      cfg.Session.Secure,
		}
		handler := httpapi.Router(httpapi.New(oidcSvc, users, cookies, func() bool {
			return a.State() == app.StateRunning
		}, logger))
		// Discovery runs before the listener opens, so /readyz is not served
		// until the issuer's metadata has been fetched.
		a.Add(oidcSvc)
		a.Add(httpsvc.New("http", cfg.HTTP.Addr, handler))
		return a.Run(ctx)
	}, app.WithLogger(logger), app.WithDrainDelay(5*time.Second))
}

func newLogger() (*slog.Logger, *slog.LevelVar) {
	level := new(slog.LevelVar)
	level.Set(slog.LevelInfo)
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level}))
	return logger, level
}
