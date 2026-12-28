package tools

import (
	"context"
	_ "embed"
	"errors"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Izmno/assemble/services/mcp/internal/board" // pragma: allowlist secret
)

//go:embed submit_artifact.md
var submitArtifactDoc string

//go:embed submit_artifact.examples.json
var submitArtifactExamples []byte

type submitArtifactInput struct {
	ItemID  string  `json:"itemId" jsonschema:"Item to hand the artifact in for."`
	Content string  `json:"content" jsonschema:"Text of this version."`
	Type    *string `json:"type,omitempty" jsonschema:"Artifact type. Omit it, or send text. No other type exists."`
	Note    *string `json:"note,omitempty" jsonschema:"Optional note stored with this version."`
	Agent   *string `json:"agent,omitempty" jsonschema:"Optional agent name."`
}

type submitArtifactOutput struct {
	Artifact board.Artifact `json:"artifact" jsonschema:"The stored version, including its content. Inspections is empty until someone inspects it."`
}

func submitArtifact(d Deps) Tool {
	return def[submitArtifactInput, submitArtifactOutput]{
		name:        "submit_artifact",
		description: submitArtifactDoc,
		examples:    submitArtifactExamples,
		hints:       hints{readOnly: no, destructive: no, idempotent: no, openWorld: no},
		schema: func(in, out *jsonschema.Schema) {
			if id := in.Properties["itemId"]; id != nil {
				id.MinLength = jsonschema.Ptr(1)
			}
			concreteArrays(out)
		},
		handler: submitArtifactHandler(d),
	}.tool()
}

func submitArtifactHandler(d Deps) mcp.ToolHandlerFor[submitArtifactInput, submitArtifactOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in submitArtifactInput) (*mcp.CallToolResult, submitArtifactOutput, error) {
		if strings.TrimSpace(in.ItemID) == "" {
			return nil, submitArtifactOutput{}, errors.New("invalid_request: itemId is required")
		}
		if in.Type != nil && *in.Type != "text" {
			return nil, submitArtifactOutput{}, errors.New("invalid_request: type must be text")
		}
		user, ok := currentUser(ctx)
		if !ok || user.ID == "" {
			return nil, submitArtifactOutput{}, errors.New("unavailable: no signed-in user")
		}
		if d.Board == nil {
			return nil, submitArtifactOutput{}, errBoardUnconfigured
		}
		art, err := d.Board.SubmitArtifact(ctx, in.ItemID, board.NewArtifact{
			UserID:  user.ID,
			Content: in.Content,
			Type:    in.Type,
			Note:    in.Note,
			Agent:   in.Agent,
		})
		if err != nil {
			return nil, submitArtifactOutput{}, submitAgentFailure(err, in.Agent)
		}
		normalizeArtifact(&art)
		return nil, submitArtifactOutput{Artifact: art}, nil
	}
}
