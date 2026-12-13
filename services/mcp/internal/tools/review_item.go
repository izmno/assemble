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

//go:embed review_item.md
var reviewItemDoc string

//go:embed review_item.examples.json
var reviewItemExamples []byte

type reviewItemInput struct {
	ItemID          string  `json:"itemId" jsonschema:"Item to decide on."`
	Decision        string  `json:"decision" jsonschema:"approve, request_changes, or send_back."`
	Comment         *string `json:"comment,omitempty" jsonschema:"Why. Required for request_changes and send_back, optional for approve. At most 2000 characters."`
	TargetStationID *string `json:"targetStationId,omitempty" jsonschema:"For send_back: the earlier station the item returns to. Not allowed for the other decisions."`
}

type reviewItemOutput struct {
	Item board.Item `json:"item" jsonschema:"The item after the decision, with its new station and status."`
}

func reviewItem(d Deps) Tool {
	return def[reviewItemInput, reviewItemOutput]{
		name:        "review_item",
		description: reviewItemDoc,
		examples:    reviewItemExamples,
		// A later decision or a new artifact can undo this one.
		hints: hints{readOnly: no, destructive: no, idempotent: no, openWorld: no},
		schema: func(in, _ *jsonschema.Schema) {
			if id := in.Properties["itemId"]; id != nil {
				id.MinLength = jsonschema.Ptr(1)
			}
			if decision := in.Properties["decision"]; decision != nil {
				decision.Enum = []any{"approve", "request_changes", "send_back"}
			}
		},
		handler: reviewItemHandler(d),
	}.tool()
}

func reviewItemHandler(d Deps) mcp.ToolHandlerFor[reviewItemInput, reviewItemOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in reviewItemInput) (*mcp.CallToolResult, reviewItemOutput, error) {
		if err := validateReviewItem(in); err != nil {
			return nil, reviewItemOutput{}, err
		}
		user, ok := currentUser(ctx)
		if !ok || user.ID == "" {
			return nil, reviewItemOutput{}, errors.New("unavailable: no signed-in user")
		}
		if d.Board == nil {
			return nil, reviewItemOutput{}, errBoardUnconfigured
		}
		// The board records the signed-in user and no actor kind.
		decision := board.ReviewDecision{UserID: user.ID, Decision: in.Decision, Comment: in.Comment}
		if in.Decision == "send_back" {
			decision.TargetStationID = in.TargetStationID
		}
		item, err := d.Board.ReviewItem(ctx, in.ItemID, decision)
		if err != nil {
			return nil, reviewItemOutput{}, reviewFailure(err)
		}
		return nil, reviewItemOutput{Item: item}, nil
	}
}

func validateReviewItem(in reviewItemInput) error {
	if strings.TrimSpace(in.ItemID) == "" {
		return errors.New("invalid_request: itemId is required")
	}
	if in.Decision != "approve" && in.Decision != "request_changes" && in.Decision != "send_back" {
		return errors.New("invalid_request: decision must be approve, request_changes, or send_back")
	}
	if (in.Decision == "request_changes" || in.Decision == "send_back") && blank(in.Comment) {
		return errors.New("invalid_request: comment is required")
	}
	if in.Decision == "send_back" && blank(in.TargetStationID) {
		return errors.New("invalid_request: targetStationId is required for send_back")
	}
	if (in.Decision == "approve" || in.Decision == "request_changes") && !blank(in.TargetStationID) {
		return errors.New("invalid_request: targetStationId is only allowed with send_back")
	}
	return nil
}

func blank(s *string) bool {
	return s == nil || strings.TrimSpace(*s) == ""
}
