package tools

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Izmno/assemble/services/mcp/internal/stations" // pragma: allowlist secret
)

//go:embed list_lines.md
var listLinesDoc string

//go:embed list_lines.examples.json
var listLinesExamples []byte

type listLinesInput struct{}

type listedLine struct {
	ID      string `json:"id" jsonschema:"Line id."`
	Name    string `json:"name" jsonschema:"Line name."`
	IsFirst bool   `json:"isFirst" jsonschema:"True for the first line, which items without a project and projects with no chosen line use. False for every other line."`
}

type listLinesOutput struct {
	Lines []listedLine `json:"lines" jsonschema:"Every line, first line first, then the other lines in the order they were added. Empty when there are none."`
}

func listLines(d Deps) Tool {
	tool := def[listLinesInput, listLinesOutput]{
		name:        "list_lines",
		description: listLinesDoc,
		examples:    listLinesExamples,
		hints:       hints{readOnly: yes, destructive: no, idempotent: yes, openWorld: no},
		schema: func(in, out *jsonschema.Schema) {
			if in.Properties == nil {
				in.Properties = map[string]*jsonschema.Schema{}
			}
			concreteArrays(out)
		},
		handler: listLinesHandler(d),
	}.tool()
	handler := listLinesHandler(d)
	// The SDK reports schema failures as validating "arguments". list_lines
	// answers those calls with invalid_request, including a non-object body.
	tool.add = func(s *mcp.Server, published *mcp.Tool) {
		s.AddTool(published, listLinesRaw(handler))
	}
	return tool
}

func listLinesRaw(handler mcp.ToolHandlerFor[listLinesInput, listLinesOutput]) mcp.ToolHandler {
	return func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		if req == nil || req.Params == nil || !emptyObject(req.Params.Arguments) {
			var res mcp.CallToolResult
			res.SetError(errors.New("invalid_request: arguments must be an empty object"))
			return &res, nil
		}
		_, out, err := handler(ctx, req, listLinesInput{})
		if err != nil {
			var res mcp.CallToolResult
			res.SetError(err)
			return &res, nil
		}
		raw, err := json.Marshal(out)
		if err != nil {
			return nil, err
		}
		return &mcp.CallToolResult{
			Content:           []mcp.Content{&mcp.TextContent{Text: string(raw)}},
			StructuredContent: json.RawMessage(raw),
		}, nil
	}
}

func listLinesHandler(d Deps) mcp.ToolHandlerFor[listLinesInput, listLinesOutput] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, _ listLinesInput) (*mcp.CallToolResult, listLinesOutput, error) {
		user, ok := currentUser(ctx)
		if !ok || user.ID == "" {
			return nil, listLinesOutput{}, errors.New("unavailable: no signed-in user")
		}
		if d.Stations == nil {
			return nil, listLinesOutput{}, errStationsUnconfigured
		}
		lines, err := d.Stations.ListLines(ctx)
		if err != nil {
			return nil, listLinesOutput{}, stationsFailure(err)
		}
		return nil, listLinesOutput{Lines: lineViews(lines)}, nil
	}
}

func lineViews(lines []stations.Line) []listedLine {
	out := make([]listedLine, 0, len(lines))
	for i, line := range lines {
		out = append(out, listedLine{
			ID:      line.ID,
			Name:    line.Name,
			IsFirst: i == 0,
		})
	}
	return out
}
