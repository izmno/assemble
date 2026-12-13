// Package runtime is the small shared surface for the assemble process.
//
// Each service stays a normal HTTP API. In all-in-one mode the command
// starts every service on one groundwork app and passes the earlier
// services' handlers through Deps, so callers stay on the HTTP client and
// never open a second public port. Split processes ignore Deps and use a
// base URL from the environment.
package runtime

import (
	"log/slog"
	"net/http"
	"os"
	"time"
)

// DrainDelay is how long a process stays in the draining state before it
// stops listeners. Readiness fails during the wait; requests still finish.
const DrainDelay = 5 * time.Second

// Names used by the process command. A service that calls another one looks
// the callee up by these names. Add a new name here when a caller needs it.
const (
	Accounts = "accounts"
	Stations = "stations"
	Board    = "board"
	MCP      = "mcp"
	Gateway  = "gateway"
)

// Deps carries in-process handlers registered by services that have already
// started. The map is nil when a service runs in its own process.
type Deps struct {
	Handlers map[string]http.Handler
}

// Handler returns the in-process handler for name, or nil when that service
// is not running in this process.
func (d Deps) Handler(name string) http.Handler {
	if d.Handlers == nil {
		return nil
	}
	return d.Handlers[name]
}

// ProcessLogger is the JSON logger for process lifecycle lines.
func ProcessLogger() *slog.Logger {
	return slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
}

// Logger is a JSON logger for one service. level is that service's own
// configured level, so accounts and the gateway can differ in one process.
func Logger(service string, level slog.Level) *slog.Logger {
	return slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level})).With("service", service)
}
