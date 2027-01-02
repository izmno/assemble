package tools

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Izmno/assemble/services/mcp/internal/board" // pragma: allowlist secret
)

//go:embed update_project.md
var updateProjectDoc string

//go:embed update_project.examples.json
var updateProjectExamples []byte

type updateProjectInput struct {
	ProjectID     string  `json:"projectId" jsonschema:"Project id from list_projects."`
	Name          string  `json:"name,omitempty" jsonschema:"Replacement name. Omit it to keep the current name. Trimmed, 1 to 64 characters, unique ignoring case."`
	Description   *string `json:"description,omitempty" jsonschema:"Replacement description. Omit it to keep the current description. Null or an empty string removes it. At most 500 characters, stored as sent."`
	Rules         *string `json:"rules,omitempty" jsonschema:"Replacement rules. Omit them to keep the current rules. An empty string removes them. At most 10000 characters, stored as sent. Requires rulesRevision from get_project."`
	RulesRevision *int    `json:"rulesRevision,omitempty" jsonschema:"Current rules revision from get_project. Required when rules is sent. An integer of at least 0."`
	LineID        *string `json:"lineId,omitempty" jsonschema:"Replacement line id from list_lines. Omit it to keep the current line. Null puts the project back on the first line."`
}

func updateProject(d Deps) Tool {
	t := def[updateProjectInput, projectRulesAnswer]{
		name:        "update_project",
		description: updateProjectDoc,
		examples:    updateProjectExamples,
		hints:       hints{readOnly: no, destructive: yes, idempotent: yes, openWorld: no},
		handler:     updateProjectTypedHandler(d),
	}.tool()
	// The published schema rejects unknown fields. The SDK would apply that
	// before this handler, so a bad name would not come back as
	// invalid_request naming name. Decode the arguments here.
	h := updateProjectHandler(d)
	t.add = func(s *mcp.Server, tool *mcp.Tool) {
		s.AddTool(tool, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			var raw json.RawMessage
			if req != nil && req.Params != nil {
				raw = req.Params.Arguments
			}
			in, err := decodeUpdateProject(raw)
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

type updateProjectCall struct {
	ProjectID      string
	Name           *string
	Description    *string
	HasDescription bool
	Rules          *string
	RulesRevision  *int
	LineID         *string
	HasLineID      bool
}

func decodeUpdateProject(raw json.RawMessage) (updateProjectCall, error) {
	obj, err := decodeProjectArgs(raw, map[string]bool{"projectId": true, "name": true, "description": true, "rules": true, "rulesRevision": true, "lineId": true})
	if err != nil {
		return updateProjectCall{}, err
	}
	idRaw, hasID := obj["projectId"]
	if !hasID {
		return updateProjectCall{}, errors.New("invalid_request: arguments are not valid")
	}
	id, ok := jsonString(idRaw)
	if !ok {
		return updateProjectCall{}, errors.New("invalid_request: arguments are not valid")
	}
	in := updateProjectCall{ProjectID: id}
	if nameRaw, hasName := obj["name"]; hasName {
		name, ok := jsonString(nameRaw)
		if !ok {
			return updateProjectCall{}, errors.New("invalid_request: name must be 1 to 64 characters")
		}
		in.Name = &name
	}
	if descRaw, hasDesc := obj["description"]; hasDesc {
		desc, ok := jsonStringOrNull(descRaw)
		if !ok {
			return updateProjectCall{}, errors.New("invalid_request: description must be at most 500 characters")
		}
		in.Description = desc
		in.HasDescription = true
	}
	if rulesRaw, hasRules := obj["rules"]; hasRules {
		rules, ok := jsonString(rulesRaw)
		if !ok {
			return updateProjectCall{}, errors.New("invalid_request: rules must be at most 10000 characters")
		}
		in.Rules = &rules
	}
	if revRaw, hasRev := obj["rulesRevision"]; hasRev {
		rev, ok := jsonInt(revRaw)
		if !ok {
			return updateProjectCall{}, errors.New("invalid_request: rulesRevision must be an integer of at least 0")
		}
		in.RulesRevision = &rev
	}
	if lineRaw, hasLine := obj["lineId"]; hasLine {
		line, err := decodeLineID(lineRaw)
		if err != nil {
			return updateProjectCall{}, err
		}
		in.LineID = line
		in.HasLineID = true
	}
	return in, nil
}

func updateProjectTypedHandler(d Deps) mcp.ToolHandlerFor[updateProjectInput, projectRulesAnswer] {
	return func(ctx context.Context, req *mcp.CallToolRequest, in updateProjectInput) (*mcp.CallToolResult, projectRulesAnswer, error) {
		call := updateProjectCall{ProjectID: in.ProjectID, Rules: in.Rules, RulesRevision: in.RulesRevision}
		if in.Name != "" {
			name := in.Name
			call.Name = &name
		}
		if in.Description != nil {
			call.Description = in.Description
			call.HasDescription = true
		}
		if in.LineID != nil {
			call.LineID = in.LineID
			call.HasLineID = true
		}
		return updateProjectHandler(d)(ctx, req, call)
	}
}

func updateProjectHandler(d Deps) mcp.ToolHandlerFor[updateProjectCall, projectRulesAnswer] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in updateProjectCall) (*mcp.CallToolResult, projectRulesAnswer, error) {
		var name *string
		if in.Name != nil {
			trimmed, err := projectName(*in.Name)
			if err != nil {
				return nil, projectRulesAnswer{}, err
			}
			name = &trimmed
		}
		if err := checkProjectDescription(in.Description); err != nil {
			return nil, projectRulesAnswer{}, err
		}
		if in.Rules != nil {
			if err := checkProjectRules(*in.Rules); err != nil {
				return nil, projectRulesAnswer{}, err
			}
		}
		if in.Rules != nil && in.RulesRevision == nil {
			return nil, projectRulesAnswer{}, errors.New("invalid_request: rulesRevision is required with rules and comes from get_project")
		}
		if in.Rules == nil && in.RulesRevision != nil {
			return nil, projectRulesAnswer{}, errors.New("invalid_request: rulesRevision is required with rules and comes from get_project")
		}
		if name == nil && !in.HasDescription && in.Rules == nil && !in.HasLineID {
			return nil, projectRulesAnswer{}, errors.New("invalid_request: at least one of name, description, rules, and lineId is required")
		}
		user, ok := currentUser(ctx)
		if !ok || user.ID == "" {
			return nil, projectRulesAnswer{}, errors.New("unavailable: no signed-in user")
		}
		if d.Board == nil {
			return nil, projectRulesAnswer{}, errBoardUnconfigured
		}

		var project board.Project
		savedMeta := false
		if name != nil || in.HasDescription || in.HasLineID {
			updated, err := d.Board.UpdateProject(ctx, in.ProjectID, board.ProjectPatch{
				Name:           name,
				Description:    storedDescription(in.Description),
				SetDescription: in.HasDescription,
				LineID:         in.LineID,
				SetLineID:      in.HasLineID,
			})
			if err != nil {
				return nil, projectRulesAnswer{}, projectLineFailure(err, in.LineID, in.HasLineID)
			}
			project = updated
			savedMeta = true
		}

		var rules string
		var revision int
		if in.Rules != nil {
			stored, err := d.Board.PutProjectRules(ctx, in.ProjectID, board.ProjectRulesWrite{
				UserID:   user.ID,
				Rules:    *in.Rules,
				Revision: *in.RulesRevision,
			})
			if err != nil {
				if savedMeta {
					return nil, projectRulesAnswer{}, partialRulesFailure(err)
				}
				return nil, projectRulesAnswer{}, projectRulesWriteFailure(err)
			}
			rules, revision = stored.Rules, stored.Revision
		} else {
			stored, err := d.Board.GetProjectRulesState(ctx, in.ProjectID)
			if err != nil {
				return nil, projectRulesAnswer{}, projectRulesReadFailure(err)
			}
			rules, revision = stored.Rules, stored.Revision
		}

		if !savedMeta {
			projects, err := d.Board.ListProjects(ctx)
			if err != nil {
				return nil, projectRulesAnswer{}, boardFailure(err)
			}
			found, ok := findListedProject(projects, in.ProjectID)
			if !ok {
				return nil, projectRulesAnswer{}, errors.New("not_found: project not found")
			}
			project = found
		}
		return nil, projectRulesAnswer{Project: ruledProjectView(project.ID, project.Name, project.Description, rules, revision, project.LineID)}, nil
	}
}
