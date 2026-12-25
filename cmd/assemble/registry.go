package main

import (
	"context"
	"net/http"

	"github.com/Izmno/groundwork/app" // pragma: allowlist secret

	"github.com/Izmno/assemble/pkg/runtime"        // pragma: allowlist secret
	"github.com/Izmno/assemble/services/accounts"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/artifacts" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board"     // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/mcp"       // pragma: allowlist secret
	"github.com/Izmno/assemble/services/stations"  // pragma: allowlist secret
)

// command is one service the assemble binary can run.
//
// To add a service:
//  1. Implement Run, Mount, and Healthcheck under services/<name>.
//     Run returns an error to refuse startup before listening. Services that
//     call app.Main exit on their own and are wrapped so Run's error is nil.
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
	run     func() error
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
		run:     start(accounts.Run),
		mount:   accounts.Mount,
		health:  accounts.Healthcheck,
		migrate: accounts.Migrate,
	},
	{
		name:    runtime.Stations,
		summary: "The shared assembly line of stations",
		subs:    []string{"serve", "migrate", "healthcheck"},
		run:     start(stations.Run),
		mount:   stations.Mount,
		health:  stations.Healthcheck,
		migrate: stations.Migrate,
	},
	{
		name:    runtime.Board,
		summary: "Board items",
		subs:    []string{"serve", "migrate", "healthcheck"},
		run:     start(board.Run),
		mount:   board.Mount,
		health:  board.Healthcheck,
		migrate: board.Migrate,
	},
	{
		name:    runtime.MCP,
		summary: "MCP endpoint for AI assistants",
		subs:    []string{"serve", "healthcheck"},
		run:     mcp.Run,
		mount:   mcp.Mount,
		health:  mcp.Healthcheck,
	},
	{
		name:    "artifacts",
		summary: "Artifact types and stored artifacts",
		subs:    []string{"serve", "migrate", "healthcheck"},
		run:     start(artifacts.Run),
		mount:   artifacts.Mount,
		health:  artifacts.Healthcheck,
		migrate: artifacts.Migrate,
	},
	{
		name:    runtime.Gateway,
		summary: "Public API, login, and the web UI",
		subs:    []string{"serve", "healthcheck"},
		run:     start(gateway.Run),
		mount:   gateway.Mount,
		health:  gateway.Healthcheck,
	},
}

// start adapts a listener that exits from app.Main.
func start(fn func()) func() error {
	return func() error {
		fn()
		return nil
	}
}
