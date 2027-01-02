// Package tools defines every tool the MCP server exposes.
//
// A tool is three files named after it, kept side by side in this package:
//
//	<name>.go             input and output types, hints, and the handler
//	<name>.md             the description, written for the model
//	<name>.examples.json  example calls, appended to the description
//
// The .go file embeds the other two and declares the tool with a def
// literal. all lists every tool defined that way, in registration order.
// whoami is registered after that list: its name, description, and schemas
// are fixed. Nothing outside this package registers tools on the server.
//
// tools_test.go checks every tool in all, and
// testdata/tools_list.golden.json records exactly what a client sees.
// Regenerate it with: go test ./services/mcp/... -update
package tools

import (
	"fmt"
	"log/slog"
	"os"
	"runtime/debug"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Deps holds what tool handlers need to reach the services that own the
// data. Handlers call those services' APIs, never their stores.
// Board may be nil when the board is not configured. list_work, get_item,
// create_item, set_item_project, list_items, list_projects, get_project,
// create_project, update_project, get_artifact, claim_work, release_work,
// submit_artifact, submit_inspection, post_message, and review_item then
// report that it is unavailable.
// Stations may be nil when stations is not configured. list_lines then
// reports that it is unavailable.
type Deps struct {
	Board    Board
	Stations Stations
}

// all lists every tool defined with def, in registration order.
// whoami is registered after this list.
func all(d Deps) []Tool {
	return []Tool{listWork(d), getItem(d), createItem(d), setItemProject(d), listItems(d), listLines(d), listProjects(d), getProject(d), createProject(d), updateProject(d), getArtifact(d), claimWork(d), releaseWork(d), submitArtifact(d), submitInspection(d), postMessage(d), reviewItem(d)}
}

// NewServer builds the MCP server with every tool registered.
// It fails when a tool definition is invalid, so the process does not
// start with a broken tool.
func NewServer(d Deps, log *slog.Logger) (*mcp.Server, error) {
	return newServer(all(d), version(), log, true)
}

func newServer(list []Tool, version string, log *slog.Logger, withWhoami bool) (*mcp.Server, error) {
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
	if withWhoami {
		addWhoami(s)
	}
	return s, nil
}

// version is the server version reported to MCP clients.
// ASSEMBLE_VERSION is used when it is set and not blank after trimming.
// Otherwise the main module version from the Go build information is used,
// or "(devel)" when that is empty.
func version() string {
	if v := strings.TrimSpace(os.Getenv("ASSEMBLE_VERSION")); v != "" {
		return v
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		return info.Main.Version
	}
	return "(devel)"
}
