package main

import (
	"context"
	"net/http"

	"github.com/Izmno/groundwork/app" // pragma: allowlist secret

	"github.com/Izmno/assemble/pkg/runtime"       // pragma: allowlist secret
	"github.com/Izmno/assemble/services/accounts" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board"    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/stations" // pragma: allowlist secret
)

// command is one service the assemble binary can run.
//
// To add a service:
//  1. Implement Run, Mount, and Healthcheck under services/<name>.
//     Mount registers groundwork services and returns the HTTP handler other
//     services call in-process, or nil when nothing calls it that way.
//  2. Append the service below. Order is startup order: Mount may use
//     handlers already stored for earlier names.
//  3. A caller keeps its HTTP client. In Mount, pass deps.Handler(name) to
//     pkg/inproc. In Run, keep using that service's base URL from the
//     environment.
//
// The Dockerfile does not change. assemble all and the per-service commands
// both come from this list.
type command struct {
	name    string
	summary string
	subs    []string
	run     func()
	mount   func(context.Context, *app.App, runtime.Deps) (http.Handler, error)
	health  func() error
	migrate func() error
}

// serviceList is the startup order for assemble all.
var serviceList = []command{
	{
		name:    runtime.Accounts,
		summary: "Users and sessions",
		subs:    []string{"serve", "migrate", "healthcheck"},
		run:     accounts.Run,
		mount:   accounts.Mount,
		health:  accounts.Healthcheck,
		migrate: accounts.Migrate,
	},
	{
		name:    runtime.Stations,
		summary: "The shared assembly line of stations",
		subs:    []string{"serve", "migrate", "healthcheck"},
		run:     stations.Run,
		mount:   stations.Mount,
		health:  stations.Healthcheck,
		migrate: stations.Migrate,
	},
	{
		name:    runtime.Board,
		summary: "Board items",
		subs:    []string{"serve", "migrate", "healthcheck"},
		run:     board.Run,
		mount:   board.Mount,
		health:  board.Healthcheck,
		migrate: board.Migrate,
	},
	{
		name:    runtime.Gateway,
		summary: "Public API, login, and the web UI",
		subs:    []string{"serve", "healthcheck"},
		run:     gateway.Run,
		mount:   gateway.Mount,
		health:  gateway.Healthcheck,
	},
}
