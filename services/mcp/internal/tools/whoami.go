package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// User is the signed-in account a tool may read from the request context.
type User struct {
	ID          string `json:"id"`
	Email       string `json:"email"`
	DisplayName string `json:"displayName"`
}

type userContextKey struct{}

// WithUser returns a context that carries the signed-in user.
func WithUser(ctx context.Context, u User) context.Context {
	return context.WithValue(ctx, userContextKey{}, u)
}

func currentUser(ctx context.Context) (User, bool) {
	u, ok := ctx.Value(userContextKey{}).(User)
	return u, ok
}

const whoamiDescription = "Show the signed-in Assemble user."

func addWhoami(s *mcp.Server) {
	s.AddTool(whoamiDefinition(), whoami)
}

func whoamiDefinition() *mcp.Tool {
	return &mcp.Tool{
		Name:        "whoami",
		Description: whoamiDescription,
		InputSchema: objectSchema(nil, nil),
		OutputSchema: objectSchema(map[string]*jsonschema.Schema{
			"id":          {Type: "string"},
			"email":       {Type: "string"},
			"displayName": {Type: "string"},
		}, []string{"id", "email", "displayName"}),
	}
}

func objectSchema(properties map[string]*jsonschema.Schema, required []string) *jsonschema.Schema {
	if properties == nil {
		properties = map[string]*jsonschema.Schema{}
	}
	return &jsonschema.Schema{
		Type:                 "object",
		Properties:           properties,
		Required:             required,
		AdditionalProperties: &jsonschema.Schema{Not: &jsonschema.Schema{}},
		PropertyOrder:        required,
	}
}

func whoami(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if req == nil || req.Params == nil || req.Params.Name != "whoami" || !emptyObject(req.Params.Arguments) {
		return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: "invalid params"}
	}
	user, ok := currentUser(ctx)
	if !ok {
		return nil, errors.New("no signed-in user")
	}
	text, err := json.Marshal(user)
	if err != nil {
		return nil, err
	}
	return &mcp.CallToolResult{
		Content:           []mcp.Content{&mcp.TextContent{Text: string(text)}},
		StructuredContent: user,
	}, nil
}

// emptyObject reports whether raw is omitted or a JSON object with no fields.
// Null, arrays, and objects with fields are rejected.
func emptyObject(raw json.RawMessage) bool {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return true
	}
	if raw[0] != '{' {
		return false
	}
	var m map[string]json.RawMessage
	return json.Unmarshal(raw, &m) == nil && len(m) == 0
}
