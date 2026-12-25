package tools

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Izmno/assemble/services/mcp/internal/board" // pragma: allowlist secret
)

// maxItemTitle is the longest item title, counted in Unicode code points
// after trimming. The board stores the same limit.
const maxItemTitle = 200

//go:embed create_item.md
var createItemDoc string

//go:embed create_item.examples.json
var createItemExamples []byte

type createItemInput struct {
	Title       string  `json:"title" jsonschema:"Title. Required after trimming, at most 200 characters."`
	Description *string `json:"description,omitempty" jsonschema:"Item description. Omit it when the item has none."`
	Source      *string `json:"source,omitempty" jsonschema:"Source link. Omit it when the item has none."`
	StationID   *string `json:"stationId,omitempty" jsonschema:"Station the item starts at. Omit it to leave the item in the Inbox. The station must be on the line."`
	ProjectID   *string `json:"projectId,omitempty" jsonschema:"Optional project id from list_projects. Omit for no project."`
}

type itemProject struct {
	ID   string `json:"id" jsonschema:"Project id."`
	Name string `json:"name" jsonschema:"Project name."`
}

type createdItem struct {
	ID        string       `json:"id" jsonschema:"Item id."`
	Title     string       `json:"title" jsonschema:"Item title."`
	StationID *string      `json:"stationId" jsonschema:"Station the item starts at. Null means the Inbox."`
	Status    string       `json:"status" jsonschema:"Current status. A new item is in_progress."`
	CreatedAt string       `json:"createdAt" jsonschema:"When the item was added, as an RFC3339 timestamp."`
	Project   *itemProject `json:"project" jsonschema:"Project the item belongs to. Null when the item has none."`
}

type createItemOutput struct {
	Item createdItem `json:"item" jsonschema:"The stored item. stationId is null for an Inbox item. There is no station name; list_work has station names. project is null when the item has none."`
}

func createItem(d Deps) Tool {
	t := def[createItemInput, createItemOutput]{
		name:        "create_item",
		description: createItemDoc,
		examples:    createItemExamples,
		// A retry creates another item.
		hints: hints{readOnly: no, destructive: no, idempotent: no, openWorld: no},
		schema: func(in, _ *jsonschema.Schema) {
			if title := in.Properties["title"]; title != nil {
				title.MinLength = jsonschema.Ptr(1)
				title.MaxLength = jsonschema.Ptr(maxItemTitle)
			}
		},
		handler: createItemHandler(d),
	}.tool()
	// The published schema limits title to 200 characters and rejects unknown
	// fields. The SDK would apply that before this handler, so a long title
	// would not come back as invalid_request. Decode the arguments here.
	h := createItemHandler(d)
	t.add = func(s *mcp.Server, tool *mcp.Tool) {
		s.AddTool(tool, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			var raw json.RawMessage
			if req != nil && req.Params != nil {
				raw = req.Params.Arguments
			}
			in, err := decodeCreateItem(raw)
			if err != nil {
				return toolError(err), nil
			}
			res, out, err := h(ctx, req, in)
			if err != nil {
				return toolError(err), nil
			}
			return createItemResult(res, out)
		})
	}
	return t
}

func decodeCreateItem(raw json.RawMessage) (createItemInput, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return createItemInput{}, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var in createItemInput
	if err := dec.Decode(&in); err != nil {
		return createItemInput{}, errors.New("invalid_request: arguments are not valid")
	}
	return in, nil
}

func createItemResult(res *mcp.CallToolResult, out createItemOutput) (*mcp.CallToolResult, error) {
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

func createItemHandler(d Deps) mcp.ToolHandlerFor[createItemInput, createItemOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in createItemInput) (*mcp.CallToolResult, createItemOutput, error) {
		title, err := itemTitle(in.Title)
		if err != nil {
			return nil, createItemOutput{}, err
		}
		if err := checkCreateProjectID(in.ProjectID); err != nil {
			return nil, createItemOutput{}, err
		}
		user, ok := currentUser(ctx)
		if !ok || user.ID == "" {
			return nil, createItemOutput{}, errors.New("unavailable: no signed-in user")
		}
		if d.Board == nil {
			return nil, createItemOutput{}, errBoardUnconfigured
		}
		item, err := d.Board.CreateItem(ctx, board.NewItem{
			UserID:      user.ID,
			Title:       title,
			Description: in.Description,
			Source:      in.Source,
			StationID:   in.StationID,
			ProjectID:   in.ProjectID,
		})
		if err != nil {
			return nil, createItemOutput{}, boardFailure(err)
		}
		return nil, createItemOutput{Item: createdItem{
			ID:        item.ID,
			Title:     item.Title,
			StationID: item.StationID,
			Status:    item.Status,
			CreatedAt: item.CreatedAt,
			Project:   projectSummary(item.Project),
		}}, nil
	}
}

// itemTitle trims title and checks the board's limit. Description and source
// are left for the board.
func itemTitle(raw string) (string, error) {
	title := strings.TrimSpace(raw)
	if title == "" {
		return "", errors.New("invalid_request: title is required")
	}
	if utf8.RuneCountInString(title) > maxItemTitle {
		return "", errors.New("invalid_request: title must be at most 200 characters")
	}
	return title, nil
}

func checkCreateProjectID(id *string) error {
	if id == nil {
		return nil
	}
	if !canonicalUUID(*id) {
		return errors.New("invalid_request: projectId must name a stored project")
	}
	return nil
}

func projectSummary(project *board.ProjectRef) *itemProject {
	if project == nil {
		return nil
	}
	return &itemProject{ID: project.ID, Name: project.Name}
}
