package tools

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Izmno/assemble/services/mcp/internal/board" // pragma: allowlist secret
)

//go:embed create_project.md
var createProjectDoc string

//go:embed create_project.examples.json
var createProjectExamples []byte

type createProjectInput struct {
	Name        string  `json:"name" jsonschema:"Project name. Required, trimmed, 1 to 64 characters, unique ignoring case."`
	Description *string `json:"description,omitempty" jsonschema:"Project description. Omit it, send null, or send an empty string when the project has none. At most 500 characters, stored as sent."`
}

func createProject(d Deps) Tool {
	t := def[createProjectInput, projectAnswer]{
		name:        "create_project",
		description: createProjectDoc,
		examples:    createProjectExamples,
		hints:       hints{readOnly: no, destructive: no, idempotent: no, openWorld: no},
		handler:     createProjectHandler(d),
	}.tool()
	// The published schema rejects unknown fields. The SDK would apply that
	// before this handler, so a bad name would not come back as
	// invalid_request naming name. Decode the arguments here.
	h := createProjectHandler(d)
	t.add = func(s *mcp.Server, tool *mcp.Tool) {
		s.AddTool(tool, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			var raw json.RawMessage
			if req != nil && req.Params != nil {
				raw = req.Params.Arguments
			}
			in, err := decodeCreateProject(raw)
			if err != nil {
				return toolError(err), nil
			}
			res, out, err := h(ctx, req, in)
			if err != nil {
				return toolError(err), nil
			}
			return projectResult(res, out)
		})
	}
	return t
}

func decodeCreateProject(raw json.RawMessage) (createProjectInput, error) {
	obj, err := decodeProjectArgs(raw, map[string]bool{"name": true, "description": true})
	if err != nil {
		return createProjectInput{}, err
	}
	nameRaw, hasName := obj["name"]
	if !hasName {
		return createProjectInput{}, errors.New("invalid_request: name must be 1 to 64 characters")
	}
	name, ok := jsonString(nameRaw)
	if !ok {
		return createProjectInput{}, errors.New("invalid_request: name must be 1 to 64 characters")
	}
	in := createProjectInput{Name: name}
	if descRaw, hasDesc := obj["description"]; hasDesc {
		desc, ok := jsonStringOrNull(descRaw)
		if !ok {
			return createProjectInput{}, errors.New("invalid_request: description must be at most 500 characters")
		}
		in.Description = desc
	}
	return in, nil
}

func createProjectHandler(d Deps) mcp.ToolHandlerFor[createProjectInput, projectAnswer] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in createProjectInput) (*mcp.CallToolResult, projectAnswer, error) {
		name, err := projectName(in.Name)
		if err != nil {
			return nil, projectAnswer{}, err
		}
		if err := checkProjectDescription(in.Description); err != nil {
			return nil, projectAnswer{}, err
		}
		user, ok := currentUser(ctx)
		if !ok || user.ID == "" {
			return nil, projectAnswer{}, errors.New("unavailable: no signed-in user")
		}
		if d.Board == nil {
			return nil, projectAnswer{}, errBoardUnconfigured
		}
		created, err := d.Board.CreateProject(ctx, board.NewProject{
			Name:        name,
			Description: storedDescription(in.Description),
		})
		if err != nil {
			return nil, projectAnswer{}, createProjectFailure(ctx, d, err)
		}
		return nil, projectAnswer{Project: projectView(created.ID, created.Name, created.Description)}, nil
	}
}

func createProjectFailure(ctx context.Context, d Deps, err error) error {
	var api *board.APIError
	if errors.As(err, &api) && api.Status == http.StatusBadRequest {
		projects, listErr := d.Board.ListProjects(ctx)
		if listErr != nil {
			return boardFailure(listErr)
		}
		if len(projects) >= maxProjects {
			return errors.New("invalid_request: at most 100 projects")
		}
	}
	return projectFailure(err)
}
