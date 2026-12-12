// Package tools defines every tool the MCP server exposes (ADR 0002).
//
// A tool is three files named after it, kept side by side in this package:
//
//	<name>.go             input and output types, hints, and the handler
//	<name>.md             the description, written for the model
//	<name>.examples.json  example calls, appended to the description
//
// The .go file embeds the other two and declares the tool with a def
// literal. all lists every tool. Nothing outside this package registers
// tools on the server.
//
// tools_test.go checks every tool against the ADR's documentation rules,
// and testdata/tools_list.golden.json records exactly what a client sees.
// Regenerate it with: go test ./services/mcp/... -update
package tools

import (
	"fmt"
	"log/slog"
	"runtime/debug"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Deps holds what tool handlers need to reach the services that own the
// data. Handlers call those services' APIs, never their stores (ADR 0001).
// Fields are added as tools need them.
type Deps struct{}

// all lists every tool the server exposes, in registration order.
func all(_ Deps) []Tool {
	return []Tool{}
}

// NewServer builds the MCP server with every tool registered.
// It fails when a tool definition is invalid, so the process does not
// start with a broken tool.
func NewServer(d Deps, log *slog.Logger) (*mcp.Server, error) {
	return newServer(all(d), version(), log)
}

func newServer(list []Tool, version string, log *slog.Logger) (*mcp.Server, error) {
	s := mcp.NewServer(&mcp.Implementation{Name: "assemble", Version: version}, &mcp.ServerOptions{
		Logger: log,
		// Declared explicitly so tools/list answers even with no tools.
		// ListChanged stays false: a stateless server cannot notify.
		Capabilities: &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{}},
	})
	for _, t := range list {
		def, err := t.definition()
		if err != nil {
			return nil, fmt.Errorf("tool %s: %w", t.name, err)
		}
		t.add(s, def)
	}
	return s, nil
}

func version() string {
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		return info.Main.Version
	}
	return "(devel)"
}
