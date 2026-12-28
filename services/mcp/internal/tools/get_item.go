package tools

import (
	"context"
	_ "embed"
	"fmt"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Izmno/assemble/services/mcp/internal/board" // pragma: allowlist secret
)

//go:embed get_item.md
var getItemDoc string

//go:embed get_item.examples.json
var getItemExamples []byte

type getItemInput struct {
	ItemID string `json:"itemId" jsonschema:"Item to read."`
}

type getItemOutput struct {
	Item      board.ProjectedItem     `json:"item" jsonschema:"The item, including the project it belongs to or null."`
	Rules     string                  `json:"rules" jsonschema:"Current rules of the item's project, at most 10000 characters. Empty when the project has none or the item has no project."`
	Artifacts []board.ArtifactSummary `json:"artifacts" jsonschema:"Artifact summaries from every station, newest first, without content. Empty when the item has none."`
	Messages  []board.Message         `json:"messages" jsonschema:"Conversation at the item's current station, oldest first. The Inbox conversation when the item is in the Inbox. Empty when there are no messages."`
}

func getItem(d Deps) Tool {
	return def[getItemInput, getItemOutput]{
		name:        "get_item",
		description: getItemDoc,
		examples:    getItemExamples,
		hints:       hints{readOnly: yes, destructive: no, idempotent: yes, openWorld: no},
		schema: func(in, out *jsonschema.Schema) {
			if id := in.Properties["itemId"]; id != nil {
				id.MinLength = jsonschema.Ptr(1)
			}
			concreteArrays(out)
		},
		handler: func(ctx context.Context, _ *mcp.CallToolRequest, in getItemInput) (*mcp.CallToolResult, getItemOutput, error) {
			if strings.TrimSpace(in.ItemID) == "" {
				return nil, getItemOutput{}, fmt.Errorf("invalid_request: itemId is required")
			}
			if d.Board == nil {
				return nil, getItemOutput{}, errBoardUnconfigured
			}
			item, err := d.Board.GetItem(ctx, in.ItemID)
			if err != nil {
				return nil, getItemOutput{}, boardFailure(err)
			}
			rules := ""
			if item.Project != nil {
				rules, err = d.Board.GetProjectRules(ctx, item.Project.ID)
				if err != nil {
					return nil, getItemOutput{}, rulesFailure(err)
				}
			}
			arts, err := d.Board.ListArtifacts(ctx, in.ItemID)
			if err != nil {
				return nil, getItemOutput{}, boardFailure(err)
			}
			msgs, err := d.Board.ListMessages(ctx, in.ItemID)
			if err != nil {
				return nil, getItemOutput{}, boardFailure(err)
			}
			return nil, getItemOutput{Item: item, Rules: rules, Artifacts: nonempty(arts), Messages: nonempty(msgs)}, nil
		},
	}.tool()
}
