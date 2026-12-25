package tools

import (
	"context"
	_ "embed"
	"errors"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Izmno/assemble/services/mcp/internal/board" // pragma: allowlist secret
)

//go:embed list_projects.md
var listProjectsDoc string

//go:embed list_projects.examples.json
var listProjectsExamples []byte

type listProjectsInput struct{}

type listedProject struct {
	ID          string  `json:"id" jsonschema:"Project id."`
	Name        string  `json:"name" jsonschema:"Project name."`
	Description *string `json:"description" jsonschema:"Project description. Null when the project has none."`
}

type listProjectsOutput struct {
	Projects []listedProject `json:"projects" jsonschema:"Projects sorted by name, ignoring case. Empty when there are none."`
}

func listProjects(d Deps) Tool {
	return def[listProjectsInput, listProjectsOutput]{
		name:        "list_projects",
		description: listProjectsDoc,
		examples:    listProjectsExamples,
		hints:       hints{readOnly: yes, destructive: no, idempotent: yes, openWorld: no},
		schema: func(in, out *jsonschema.Schema) {
			if in.Properties == nil {
				in.Properties = map[string]*jsonschema.Schema{}
			}
			concreteArrays(out)
		},
		handler: listProjectsHandler(d),
	}.tool()
}

func listProjectsHandler(d Deps) mcp.ToolHandlerFor[listProjectsInput, listProjectsOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, _ listProjectsInput) (*mcp.CallToolResult, listProjectsOutput, error) {
		user, ok := currentUser(ctx)
		if !ok || user.ID == "" {
			return nil, listProjectsOutput{}, errors.New("unavailable: no signed-in user")
		}
		if d.Board == nil {
			return nil, listProjectsOutput{}, errBoardUnconfigured
		}
		projects, err := d.Board.ListProjects(ctx)
		if err != nil {
			return nil, listProjectsOutput{}, boardFailure(err)
		}
		return nil, listProjectsOutput{Projects: projectViews(projects)}, nil
	}
}

func projectViews(projects []board.Project) []listedProject {
	out := make([]listedProject, 0, len(projects))
	for _, project := range projects {
		out = append(out, listedProject{
			ID:          project.ID,
			Name:        project.Name,
			Description: project.Description,
		})
	}
	return out
}
