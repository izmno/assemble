package tools

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Izmno/assemble/services/mcp/internal/board" // pragma: allowlist secret
)

//go:embed post_message.md
var postMessageDoc string

//go:embed post_message.examples.json
var postMessageExamples []byte

type postMessageInput struct {
	ItemID  string  `json:"itemId" jsonschema:"Item whose conversation gets the message."`
	Kind    string  `json:"kind" jsonschema:"comment, question, or answer."`
	Body    string  `json:"body" jsonschema:"Message text, Markdown allowed. At most 10000 characters."`
	ReplyTo *string `json:"replyTo,omitempty" jsonschema:"For an answer: id of the question it answers. Omit it for a comment or question."`
	As      string  `json:"as,omitempty" jsonschema:"agent or person. Omit it, or send agent, for the active claim role, else builder. person stores role human for the signed-in user."`
}

type postMessageOutput struct {
	Message board.Message `json:"message" jsonschema:"The stored message, including who it is from, its role, and the station conversation it joined."`
}

func postMessage(d Deps) Tool {
	t := def[postMessageInput, postMessageOutput]{
		name:        "post_message",
		description: postMessageDoc,
		examples:    postMessageExamples,
		hints:       hints{readOnly: no, destructive: no, idempotent: no, openWorld: no},
		schema: func(in, _ *jsonschema.Schema) {
			if id := in.Properties["itemId"]; id != nil {
				id.MinLength = jsonschema.Ptr(1)
			}
			if kind := in.Properties["kind"]; kind != nil {
				kind.Enum = []any{"comment", "question", "answer"}
			}
			if as := in.Properties["as"]; as != nil {
				as.Enum = []any{"agent", "person"}
			}
		},
		handler: postMessageHandler(d),
	}.tool()
	// The published schema lists as as agent or person. The SDK would reject
	// any other value before the handler, so the caller would not see
	// invalid_request. Register the handler directly and check as there.
	h := postMessageHandler(d)
	t.add = func(s *mcp.Server, tool *mcp.Tool) {
		s.AddTool(tool, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			var raw json.RawMessage
			if req != nil && req.Params != nil {
				raw = req.Params.Arguments
			}
			in, err := decodePostMessage(raw)
			if err != nil {
				return toolError(err), nil
			}
			res, out, err := h(ctx, req, in)
			if err != nil {
				return toolError(err), nil
			}
			return toolResult(res, out)
		})
	}
	return t
}

func decodePostMessage(raw json.RawMessage) (postMessageInput, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return postMessageInput{}, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var in postMessageInput
	if err := dec.Decode(&in); err != nil {
		return postMessageInput{}, errors.New("invalid_request: arguments are not valid")
	}
	return in, nil
}

func toolError(err error) *mcp.CallToolResult {
	res := &mcp.CallToolResult{}
	res.SetError(err)
	return res
}

func toolResult(res *mcp.CallToolResult, out postMessageOutput) (*mcp.CallToolResult, error) {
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

func postMessageHandler(d Deps) mcp.ToolHandlerFor[postMessageInput, postMessageOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in postMessageInput) (*mcp.CallToolResult, postMessageOutput, error) {
		if err := validatePostMessage(in); err != nil {
			return nil, postMessageOutput{}, err
		}
		user, ok := currentUser(ctx)
		if !ok || user.ID == "" {
			return nil, postMessageOutput{}, errors.New("unavailable: no signed-in user")
		}
		if d.Board == nil {
			return nil, postMessageOutput{}, errBoardUnconfigured
		}
		item, err := d.Board.GetItem(ctx, in.ItemID)
		if err != nil {
			return nil, postMessageOutput{}, boardFailure(err)
		}
		var replyTo *string
		if in.Kind == "answer" {
			replyTo = in.ReplyTo
		}
		msg, err := d.Board.CreateMessage(ctx, in.ItemID, board.NewMessage{
			UserID:  user.ID,
			Role:    postMessageRole(user, item.Claim, in.As),
			Kind:    in.Kind,
			Body:    in.Body,
			ReplyTo: replyTo,
		})
		if err != nil {
			return nil, postMessageOutput{}, boardFailure(err)
		}
		return nil, postMessageOutput{Message: msg}, nil
	}
}

func validatePostMessage(in postMessageInput) error {
	if strings.TrimSpace(in.ItemID) == "" {
		return errors.New("invalid_request: itemId is required")
	}
	if in.Kind != "comment" && in.Kind != "question" && in.Kind != "answer" {
		return errors.New("invalid_request: kind must be comment, question, or answer")
	}
	if strings.TrimSpace(in.Body) == "" {
		return errors.New("invalid_request: body is required")
	}
	blankReply := in.ReplyTo == nil || strings.TrimSpace(*in.ReplyTo) == ""
	if in.Kind == "answer" && blankReply {
		return errors.New("invalid_request: replyTo is required for an answer")
	}
	if (in.Kind == "comment" || in.Kind == "question") && !blankReply {
		return errors.New("invalid_request: replyTo is only allowed on an answer")
	}
	if in.As != "" && in.As != "agent" && in.As != "person" {
		return errors.New("invalid_request: as must be agent or person")
	}
	return nil
}

// postMessageRole is human when as is person, even if a claim is active.
// An omitted as, or agent, keeps the active claim role, else builder.
// The author is always the signed-in user, never a value from the input.
func postMessageRole(user User, claim *board.Claim, as string) string {
	if as == "person" {
		return "human"
	}
	return messageRole(user, claim)
}

// messageRole is the role of the caller's active claim, or builder.
// The board's claim carries a display name, so the match is by name.
// The role is never taken from how the caller connected, and it is never human.
func messageRole(user User, claim *board.Claim) string {
	if claim == nil || strings.TrimSpace(claim.By) == "" {
		return "builder"
	}
	if strings.TrimSpace(claim.By) != strings.TrimSpace(user.DisplayName) {
		return "builder"
	}
	if claim.Role != "builder" && claim.Role != "inspector" {
		return "builder"
	}
	return claim.Role
}
