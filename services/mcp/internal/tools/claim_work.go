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

//go:embed claim_work.md
var claimWorkDoc string

//go:embed claim_work.examples.json
var claimWorkExamples []byte

type claimWorkInput struct {
	ItemID string  `json:"itemId" jsonschema:"Item to reserve."`
	Role   string  `json:"role" jsonschema:"builder or inspector. The caller chooses this; how they signed in does not."`
	Agent  *string `json:"agent,omitempty" jsonschema:"Optional agent name."`
}

type claimWorkOutput struct {
	Claim board.Claim `json:"claim" jsonschema:"Lease recorded for this item: who holds it, the agent or null, the role, and when the 30 minutes end."`
}

func claimWork(d Deps) Tool {
	return def[claimWorkInput, claimWorkOutput]{
		name:        "claim_work",
		description: claimWorkDoc,
		examples:    claimWorkExamples,
		hints:       hints{readOnly: no, destructive: no, idempotent: no, openWorld: no},
		schema: func(in, _ *jsonschema.Schema) {
			if id := in.Properties["itemId"]; id != nil {
				id.MinLength = jsonschema.Ptr(1)
			}
			if role := in.Properties["role"]; role != nil {
				role.Enum = []any{"builder", "inspector"}
			}
		},
		handler: claimWorkHandler(d),
	}.tool()
}

func claimWorkHandler(d Deps) mcp.ToolHandlerFor[claimWorkInput, claimWorkOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in claimWorkInput) (*mcp.CallToolResult, claimWorkOutput, error) {
		if strings.TrimSpace(in.ItemID) == "" {
			return nil, claimWorkOutput{}, errors.New("invalid_request: itemId is required")
		}
		if in.Role != "builder" && in.Role != "inspector" {
			return nil, claimWorkOutput{}, errors.New("invalid_request: role must be builder or inspector")
		}
		user, ok := currentUser(ctx)
		if !ok || user.ID == "" {
			return nil, claimWorkOutput{}, errors.New("unavailable: no signed-in user")
		}
		if d.Board == nil {
			return nil, claimWorkOutput{}, errBoardUnconfigured
		}
		claim, err := d.Board.ClaimWork(ctx, in.ItemID, in.Role, user.ID, in.Agent)
		if err != nil {
			return nil, claimWorkOutput{}, claimWorkFailure(err, in.Agent)
		}
		return nil, claimWorkOutput{Claim: claim}, nil
	}
}
