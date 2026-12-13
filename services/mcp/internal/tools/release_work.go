package tools

import (
	"context"
	_ "embed"
	"errors"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

//go:embed release_work.md
var releaseWorkDoc string

//go:embed release_work.examples.json
var releaseWorkExamples []byte

type releaseWorkInput struct {
	ItemID string `json:"itemId" jsonschema:"Item to give back."`
}

type releaseWorkOutput struct {
	Released bool `json:"released" jsonschema:"True when the call finishes, including when there was no claim to release."`
}

func releaseWork(d Deps) Tool {
	return def[releaseWorkInput, releaseWorkOutput]{
		name:        "release_work",
		description: releaseWorkDoc,
		examples:    releaseWorkExamples,
		hints:       hints{readOnly: no, destructive: yes, idempotent: yes, openWorld: no},
		schema: func(in, _ *jsonschema.Schema) {
			if id := in.Properties["itemId"]; id != nil {
				id.MinLength = jsonschema.Ptr(1)
			}
		},
		handler: releaseWorkHandler(d),
	}.tool()
}

func releaseWorkHandler(d Deps) mcp.ToolHandlerFor[releaseWorkInput, releaseWorkOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in releaseWorkInput) (*mcp.CallToolResult, releaseWorkOutput, error) {
		if strings.TrimSpace(in.ItemID) == "" {
			return nil, releaseWorkOutput{}, errors.New("invalid_request: itemId is required")
		}
		user, ok := currentUser(ctx)
		if !ok || user.ID == "" {
			return nil, releaseWorkOutput{}, errors.New("unavailable: no signed-in user")
		}
		if d.Board == nil {
			return nil, releaseWorkOutput{}, errBoardUnconfigured
		}
		if err := d.Board.ReleaseWork(ctx, in.ItemID, user.ID); err != nil {
			return nil, releaseWorkOutput{}, claimFailure(err)
		}
		return nil, releaseWorkOutput{Released: true}, nil
	}
}
