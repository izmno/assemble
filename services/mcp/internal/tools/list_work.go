package tools

import (
	"context"
	_ "embed"
	"errors"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Izmno/assemble/services/mcp/internal/board" // pragma: allowlist secret
)

//go:embed list_work.md
var listWorkDoc string

//go:embed list_work.examples.json
var listWorkExamples []byte

type listWorkInput struct {
	Role      string `json:"role" jsonschema:"builder or inspector. The caller chooses this; how they signed in does not."`
	StationID string `json:"stationId,omitempty" jsonschema:"Station to list. Omit it to list every station. An unknown station id is an empty list."`
}

type listWorkOutput struct {
	Work []board.WorkEntry `json:"work" jsonschema:"Items waiting for this role, oldest status change first. Empty when there is nothing to do."`
}

func listWork(d Deps) Tool {
	return def[listWorkInput, listWorkOutput]{
		name:        "list_work",
		description: listWorkDoc,
		examples:    listWorkExamples,
		hints:       hints{readOnly: yes, destructive: no, idempotent: yes, openWorld: no},
		schema: func(in, out *jsonschema.Schema) {
			if role := in.Properties["role"]; role != nil {
				role.Enum = []any{"builder", "inspector"}
			}
			concreteArrays(out)
		},
		handler: listWorkHandler(d),
	}.tool()
}

func listWorkHandler(d Deps) mcp.ToolHandlerFor[listWorkInput, listWorkOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in listWorkInput) (*mcp.CallToolResult, listWorkOutput, error) {
		if in.Role != "builder" && in.Role != "inspector" {
			return nil, listWorkOutput{}, errors.New("invalid_request: role must be builder or inspector")
		}
		user, ok := currentUser(ctx)
		if !ok || user.ID == "" {
			return nil, listWorkOutput{}, errors.New("unavailable: no signed-in user")
		}
		if d.Board == nil {
			return nil, listWorkOutput{}, errors.New("unavailable: board is not configured")
		}
		work, err := d.Board.ListWork(ctx, in.Role, in.StationID, user.ID)
		if err != nil {
			return nil, listWorkOutput{}, boardFailure(err)
		}
		return nil, listWorkOutput{Work: normalizeWork(work)}, nil
	}
}
