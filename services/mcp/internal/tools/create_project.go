package tools

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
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
	Rules       *string `json:"rules,omitempty" jsonschema:"Project rules. Omit it or send an empty string to store no rules. At most 10000 characters, stored as sent."`
	LineID      *string `json:"lineId,omitempty" jsonschema:"Line id from list_lines. Omit it or send null to use the first line."`
}

type createProjectCall struct {
	Name        string
	Description *string
	Rules       *string
	LineID      *string
	HasLineID   bool
}

func createProject(d Deps) Tool {
	t := def[createProjectInput, projectRulesAnswer]{
		name:        "create_project",
		description: createProjectDoc,
		examples:    createProjectExamples,
		hints:       hints{readOnly: no, destructive: no, idempotent: no, openWorld: no},
		handler:     createProjectTypedHandler(d),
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
			return projectRulesResult(res, out)
		})
	}
	return t
}

func decodeCreateProject(raw json.RawMessage) (createProjectCall, error) {
	obj, err := decodeProjectArgs(raw, map[string]bool{"name": true, "description": true, "rules": true, "lineId": true})
	if err != nil {
		return createProjectCall{}, err
	}
	nameRaw, hasName := obj["name"]
	if !hasName {
		return createProjectCall{}, errors.New("invalid_request: name must be 1 to 64 characters")
	}
	name, ok := jsonString(nameRaw)
	if !ok {
		return createProjectCall{}, errors.New("invalid_request: name must be 1 to 64 characters")
	}
	in := createProjectCall{Name: name}
	if descRaw, hasDesc := obj["description"]; hasDesc {
		desc, ok := jsonStringOrNull(descRaw)
		if !ok {
			return createProjectCall{}, errors.New("invalid_request: description must be at most 500 characters")
		}
		in.Description = desc
	}
	if rulesRaw, hasRules := obj["rules"]; hasRules {
		rules, ok := jsonString(rulesRaw)
		if !ok {
			return createProjectCall{}, errors.New("invalid_request: rules must be at most 10000 characters")
		}
		in.Rules = &rules
	}
	if lineRaw, hasLine := obj["lineId"]; hasLine {
		line, err := decodeLineID(lineRaw)
		if err != nil {
			return createProjectCall{}, err
		}
		in.LineID = line
		in.HasLineID = true
	}
	return in, nil
}

func createProjectTypedHandler(d Deps) mcp.ToolHandlerFor[createProjectInput, projectRulesAnswer] {
	return func(ctx context.Context, req *mcp.CallToolRequest, in createProjectInput) (*mcp.CallToolResult, projectRulesAnswer, error) {
		call := createProjectCall{Name: in.Name, Description: in.Description, Rules: in.Rules}
		if in.LineID != nil {
			call.LineID = in.LineID
			call.HasLineID = true
		}
		return createProjectHandler(d)(ctx, req, call)
	}
}

func createProjectHandler(d Deps) mcp.ToolHandlerFor[createProjectCall, projectRulesAnswer] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in createProjectCall) (*mcp.CallToolResult, projectRulesAnswer, error) {
		name, err := projectName(in.Name)
		if err != nil {
			return nil, projectRulesAnswer{}, err
		}
		if err := checkProjectDescription(in.Description); err != nil {
			return nil, projectRulesAnswer{}, err
		}
		if in.Rules != nil {
			if err := checkProjectRules(*in.Rules); err != nil {
				return nil, projectRulesAnswer{}, err
			}
		}
		user, ok := currentUser(ctx)
		if !ok || user.ID == "" {
			return nil, projectRulesAnswer{}, errors.New("unavailable: no signed-in user")
		}
		if d.Board == nil {
			return nil, projectRulesAnswer{}, errBoardUnconfigured
		}
		created, err := d.Board.CreateProject(ctx, board.NewProject{
			Name:        name,
			Description: storedDescription(in.Description),
			LineID:      in.LineID,
			SetLineID:   in.HasLineID,
		})
		if err != nil {
			return nil, projectRulesAnswer{}, createProjectFailure(ctx, d, err, in)
		}
		rules, revision := "", 0
		if in.Rules != nil && *in.Rules != "" {
			stored, err := d.Board.PutProjectRules(ctx, created.ID, board.ProjectRulesWrite{
				UserID:   user.ID,
				Rules:    *in.Rules,
				Revision: 0,
			})
			if err != nil {
				return nil, projectRulesAnswer{}, fmt.Errorf("unavailable: the project was created and its rules were not saved; project id %s", created.ID)
			}
			rules, revision = stored.Rules, stored.Revision
		}
		return nil, projectRulesAnswer{Project: ruledProjectView(created.ID, created.Name, created.Description, rules, revision, created.LineID)}, nil
	}
}

func createProjectFailure(ctx context.Context, d Deps, err error, in createProjectCall) error {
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
	return projectLineFailure(err, in.LineID, in.HasLineID)
}
