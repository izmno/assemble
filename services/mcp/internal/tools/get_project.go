package tools

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

//go:embed get_project.md
var getProjectDoc string

//go:embed get_project.examples.json
var getProjectExamples []byte

type getProjectInput struct {
	ProjectID string `json:"projectId" jsonschema:"Project id from list_projects."`
}

func getProject(d Deps) Tool {
	t := def[getProjectInput, projectRulesAnswer]{
		name:        "get_project",
		description: getProjectDoc,
		examples:    getProjectExamples,
		hints:       hints{readOnly: yes, destructive: no, idempotent: yes, openWorld: no},
		handler:     getProjectTypedHandler(d),
	}.tool()
	// The published schema rejects unknown fields. Decode the arguments
	// here so a missing or non-string projectId comes back as invalid_request.
	h := getProjectHandler(d)
	t.add = func(s *mcp.Server, tool *mcp.Tool) {
		s.AddTool(tool, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			var raw json.RawMessage
			if req != nil && req.Params != nil {
				raw = req.Params.Arguments
			}
			in, err := decodeGetProject(raw)
			if err != nil {
				return toolError(err), nil
			}
			res, out, err := h(ctx, req, in)
			if err != nil {
				return toolError(err), nil
			}
			return projectRulesResult(res, out)
		})
	}
	return t
}

func decodeGetProject(raw json.RawMessage) (getProjectInput, error) {
	obj, err := decodeProjectArgs(raw, map[string]bool{"projectId": true})
	if err != nil {
		return getProjectInput{}, err
	}
	idRaw, hasID := obj["projectId"]
	if !hasID {
		return getProjectInput{}, errors.New("invalid_request: arguments are not valid")
	}
	id, ok := jsonString(idRaw)
	if !ok {
		return getProjectInput{}, errors.New("invalid_request: arguments are not valid")
	}
	return getProjectInput{ProjectID: id}, nil
}

func getProjectTypedHandler(d Deps) mcp.ToolHandlerFor[getProjectInput, projectRulesAnswer] {
	return func(ctx context.Context, req *mcp.CallToolRequest, in getProjectInput) (*mcp.CallToolResult, projectRulesAnswer, error) {
		return getProjectHandler(d)(ctx, req, in)
	}
}

func getProjectHandler(d Deps) mcp.ToolHandlerFor[getProjectInput, projectRulesAnswer] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in getProjectInput) (*mcp.CallToolResult, projectRulesAnswer, error) {
		user, ok := currentUser(ctx)
		if !ok || user.ID == "" {
			return nil, projectRulesAnswer{}, errors.New("unavailable: no signed-in user")
		}
		if d.Board == nil {
			return nil, projectRulesAnswer{}, errBoardUnconfigured
		}
		projects, err := d.Board.ListProjects(ctx)
		if err != nil {
			return nil, projectRulesAnswer{}, boardFailure(err)
		}
		project, found := findListedProject(projects, in.ProjectID)
		if !found {
			return nil, projectRulesAnswer{}, errors.New("not_found: project not found")
		}
		rules, err := d.Board.GetProjectRulesState(ctx, project.ID)
		if err != nil {
			return nil, projectRulesAnswer{}, projectRulesReadFailure(err)
		}
		return nil, projectRulesAnswer{Project: ruledProjectView(project.ID, project.Name, project.Description, rules.Rules, rules.Revision, project.LineID)}, nil
	}
}
