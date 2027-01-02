package tools

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Izmno/assemble/services/mcp/internal/board" // pragma: allowlist secret
)

//go:embed set_item_project.md
var setItemProjectDoc string

//go:embed set_item_project.examples.json
var setItemProjectExamples []byte

type setItemProjectInput struct {
	ItemID    string  `json:"itemId" jsonschema:"Item to move."`
	ProjectID *string `json:"projectId" jsonschema:"Project id from list_projects, or null for no project. Required. Null means no project."`
}

type movedItem struct {
	ID              string       `json:"id" jsonschema:"Item id."`
	Title           string       `json:"title" jsonschema:"Item title."`
	Project         *itemProject `json:"project" jsonschema:"Project the item belongs to after the change. Null when the item has none."`
	PreviousProject *itemProject `json:"previousProject" jsonschema:"Project the item had when this call read it before the write. Null when the item had none."`
}

type setItemProjectOutput struct {
	Item movedItem `json:"item" jsonschema:"The item after the project change, with the previous project."`
}

type setItemProjectCall struct {
	ItemID    string
	ProjectID *string
}

func setItemProject(d Deps) Tool {
	t := def[setItemProjectInput, setItemProjectOutput]{
		name:        "set_item_project",
		description: setItemProjectDoc,
		examples:    setItemProjectExamples,
		hints:       hints{readOnly: no, destructive: yes, idempotent: yes, openWorld: no},
		handler:     setItemProjectTypedHandler(d),
	}.tool()
	// The published schema requires projectId and rejects unknown fields.
	// The SDK would apply that before this handler, so a missing projectId
	// would not come back as invalid_request naming projectId. Decode the
	// arguments here.
	h := setItemProjectHandler(d)
	t.add = func(s *mcp.Server, tool *mcp.Tool) {
		s.AddTool(tool, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			var raw json.RawMessage
			if req != nil && req.Params != nil {
				raw = req.Params.Arguments
			}
			in, err := decodeSetItemProject(raw)
			if err != nil {
				return toolError(err), nil
			}
			res, out, err := h(ctx, req, in)
			if err != nil {
				return toolError(err), nil
			}
			return setItemProjectResult(res, out)
		})
	}
	return t
}

func decodeSetItemProject(raw json.RawMessage) (setItemProjectCall, error) {
	obj, err := decodeProjectArgs(raw, map[string]bool{"itemId": true, "projectId": true})
	if err != nil {
		return setItemProjectCall{}, err
	}
	idRaw, hasID := obj["itemId"]
	if !hasID {
		return setItemProjectCall{}, errors.New("invalid_request: arguments are not valid")
	}
	id, ok := jsonString(idRaw)
	if !ok {
		return setItemProjectCall{}, errors.New("invalid_request: arguments are not valid")
	}
	projRaw, hasProject := obj["projectId"]
	if !hasProject {
		return setItemProjectCall{}, errors.New("invalid_request: projectId is required; null means no project")
	}
	projectID, ok := jsonStringOrNull(projRaw)
	if !ok {
		return setItemProjectCall{}, errors.New("invalid_request: arguments are not valid")
	}
	return setItemProjectCall{ItemID: id, ProjectID: projectID}, nil
}

func setItemProjectTypedHandler(d Deps) mcp.ToolHandlerFor[setItemProjectInput, setItemProjectOutput] {
	return func(ctx context.Context, req *mcp.CallToolRequest, in setItemProjectInput) (*mcp.CallToolResult, setItemProjectOutput, error) {
		return setItemProjectHandler(d)(ctx, req, setItemProjectCall{ItemID: in.ItemID, ProjectID: in.ProjectID})
	}
}

func setItemProjectHandler(d Deps) mcp.ToolHandlerFor[setItemProjectCall, setItemProjectOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in setItemProjectCall) (*mcp.CallToolResult, setItemProjectOutput, error) {
		if err := checkMoveProjectID(in.ProjectID); err != nil {
			return nil, setItemProjectOutput{}, err
		}
		user, ok := currentUser(ctx)
		if !ok || user.ID == "" {
			return nil, setItemProjectOutput{}, errors.New("unavailable: no signed-in user")
		}
		if d.Board == nil {
			return nil, setItemProjectOutput{}, errBoardUnconfigured
		}
		item, err := d.Board.GetItemEdit(ctx, in.ItemID)
		if err != nil {
			return nil, setItemProjectOutput{}, moveReadFailure(err)
		}
		updated, err := d.Board.PatchItemProject(ctx, item.ID, board.ItemProjectPatch{
			UserID:    user.ID,
			Revision:  item.Revision,
			ProjectID: in.ProjectID,
		})
		if isStaleRevision(err) {
			item, err = d.Board.GetItemEdit(ctx, in.ItemID)
			if err != nil {
				return nil, setItemProjectOutput{}, moveReadFailure(err)
			}
			updated, err = d.Board.PatchItemProject(ctx, item.ID, board.ItemProjectPatch{
				UserID:    user.ID,
				Revision:  item.Revision,
				ProjectID: in.ProjectID,
			})
		}
		if err != nil {
			return nil, setItemProjectOutput{}, moveWriteFailure(err)
		}
		return nil, setItemProjectOutput{Item: movedItem{
			ID:              updated.ID,
			Title:           updated.Title,
			Project:         projectSummary(updated.Project),
			PreviousProject: projectSummary(item.Project),
		}}, nil
	}
}

func checkMoveProjectID(id *string) error {
	if id == nil {
		return nil
	}
	if !canonicalUUID(*id) {
		return errors.New("invalid_request: projectId must name a stored project")
	}
	return nil
}

func setItemProjectResult(res *mcp.CallToolResult, out setItemProjectOutput) (*mcp.CallToolResult, error) {
	if res == nil {
		res = &mcp.CallToolResult{}
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return nil, err
	}
	res.StructuredContent = json.RawMessage(raw)
	if res.Content == nil {
		res.Content = []mcp.Content{&mcp.TextContent{Text: string(raw)}}
	}
	return res, nil
}
