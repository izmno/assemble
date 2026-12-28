package tools

import (
	"context"
	_ "embed"
	"errors"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Izmno/assemble/services/mcp/internal/board" // pragma: allowlist secret
)

// maxListedItems is the most items one list returns. The board already
// keeps the newest 200.
const maxListedItems = 200

//go:embed list_items.md
var listItemsDoc string

//go:embed list_items.examples.json
var listItemsExamples []byte

type listItemsInput struct {
	StationID string `json:"stationId,omitempty" jsonschema:"A station id, or inbox for items with no station. Omit it to list every item. An unknown station id is an empty list."`
	ProjectID string `json:"projectId,omitempty" jsonschema:"Project id, or none for items without a project. Omit it to list items across all projects."`
}

type listedItem struct {
	ID              string       `json:"id" jsonschema:"Item id."`
	Title           string       `json:"title" jsonschema:"Item title."`
	StationID       *string      `json:"stationId" jsonschema:"Station that holds the item. Null means the Inbox."`
	Status          string       `json:"status" jsonschema:"Current status, such as in_progress, inspecting, awaiting_review, changes_requested, or done."`
	StatusChangedAt string       `json:"statusChangedAt" jsonschema:"When the status last changed, as an RFC3339 timestamp."`
	Claim           *board.Claim `json:"claim" jsonschema:"Active claim, or null when the item is not claimed. claim.agent is {id, name} or null."`
	Project         *itemProject `json:"project" jsonschema:"Project the item belongs to. Null when the item has none."`
}

type listItemsOutput struct {
	Items []listedItem `json:"items" jsonschema:"Items newest first, at most 200. Empty when there are none."`
}

func listItems(d Deps) Tool {
	return def[listItemsInput, listItemsOutput]{
		name:        "list_items",
		description: listItemsDoc,
		examples:    listItemsExamples,
		hints:       hints{readOnly: yes, destructive: no, idempotent: yes, openWorld: no},
		schema: func(_, out *jsonschema.Schema) {
			concreteArrays(out)
		},
		handler: listItemsHandler(d),
	}.tool()
}

func listItemsHandler(d Deps) mcp.ToolHandlerFor[listItemsInput, listItemsOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in listItemsInput) (*mcp.CallToolResult, listItemsOutput, error) {
		if err := checkListProjectID(in.ProjectID); err != nil {
			return nil, listItemsOutput{}, err
		}
		user, ok := currentUser(ctx)
		if !ok || user.ID == "" {
			return nil, listItemsOutput{}, errors.New("unavailable: no signed-in user")
		}
		if d.Board == nil {
			return nil, listItemsOutput{}, errBoardUnconfigured
		}
		items, err := d.Board.ListItems(ctx, in.StationID, in.ProjectID)
		if err != nil {
			return nil, listItemsOutput{}, boardFailure(err)
		}
		return nil, listItemsOutput{Items: listItemViews(items)}, nil
	}
}

func listItemViews(items []board.ProjectedItem) []listedItem {
	if len(items) > maxListedItems {
		items = items[:maxListedItems]
	}
	out := make([]listedItem, 0, len(items))
	for _, item := range items {
		out = append(out, listedItem{
			ID:              item.ID,
			Title:           item.Title,
			StationID:       item.StationID,
			Status:          item.Status,
			StatusChangedAt: item.StatusChangedAt,
			Claim:           item.Claim,
			Project:         projectSummary(item.Project),
		})
	}
	return out
}

func checkListProjectID(id string) error {
	if id == "" || id == "none" || canonicalUUID(id) {
		return nil
	}
	return errors.New("invalid_request: projectId must be a project id or none")
}
