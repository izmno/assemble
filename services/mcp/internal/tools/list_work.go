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
	Role      string  `json:"role" jsonschema:"builder or inspector. The caller chooses this; how they signed in does not."`
	StationID string  `json:"stationId,omitempty" jsonschema:"Station to list. Omit it to list every station. An unknown station id is an empty list."`
	ProjectID *string `json:"projectId,omitempty" jsonschema:"Project id from list_projects, or none for items with no project. Omit it to list work across all projects."`
	Agent     *string `json:"agent,omitempty" jsonschema:"Optional agent name for role=inspector."`
}

type listWorkOutput struct {
	Work     []board.WorkEntry   `json:"work" jsonschema:"Items waiting for this role, oldest status change first. Empty when there is nothing to do. Each entry includes worker, or null."`
	Projects []board.WorkProject `json:"projects" jsonschema:"Each project of the returned items, listed once, with its rules. Empty when none of the items has a project."`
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
		projectID := ""
		if in.ProjectID != nil {
			projectID = *in.ProjectID
		}
		if err := checkListProjectID(projectID); err != nil {
			return nil, listWorkOutput{}, err
		}
		user, ok := currentUser(ctx)
		if !ok || user.ID == "" {
			return nil, listWorkOutput{}, errors.New("unavailable: no signed-in user")
		}
		if d.Board == nil {
			return nil, listWorkOutput{}, errors.New("unavailable: board is not configured")
		}
		listed, err := d.Board.ListWork(ctx, in.Role, in.StationID, user.ID, projectID, in.Agent)
		if err != nil {
			return nil, listWorkOutput{}, boardFailure(err)
		}
		return nil, listWorkOutput{Work: normalizeWork(listed.Work), Projects: nonempty(listed.Projects)}, nil
	}
}
