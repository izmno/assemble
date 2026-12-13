package tools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// echo_text is a fixture: the server exposes no tools yet, and these tests
// show that the definition machinery and the conformance checks work.

type echoInput struct {
	Text  string `json:"text" jsonschema:"the text to echo back"`
	Times int    `json:"times,omitempty" jsonschema:"how many times to repeat it; default 1"`
}

type echoOutput struct {
	Echo string `json:"echo" jsonschema:"the text, repeated"`
}

func echoDef() def[echoInput, echoOutput] {
	return def[echoInput, echoOutput]{
		name:        "echo_text",
		description: "Echo text back.\n\nUse it to check that a client can call tools.\n",
		examples:    []byte(`[{"title": "Echo a word twice", "input": {"text": "hi", "times": 2}, "note": "times defaults to 1."}]`),
		hints:       hints{readOnly: yes, destructive: no, idempotent: yes, openWorld: no},
		handler: func(_ context.Context, _ *mcp.CallToolRequest, in echoInput) (*mcp.CallToolResult, echoOutput, error) {
			return nil, echoOutput{Echo: strings.Repeat(in.Text, max(in.Times, 1))}, nil
		},
	}
}

// files returns the package files a tool definition embeds.
func files(tools ...Tool) fstest.MapFS {
	fsys := fstest.MapFS{}
	for _, t := range tools {
		fsys[t.name+".md"] = &fstest.MapFile{Data: []byte(t.description)}
		fsys[t.name+".examples.json"] = &fstest.MapFile{Data: t.examples}
	}
	return fsys
}

func TestFixtureConforms(t *testing.T) {
	tool := echoDef().tool()
	if err := conformance([]Tool{tool}, files(tool)); err != nil {
		t.Fatal(err)
	}
}

func TestFixtureOverMCP(t *testing.T) {
	cs := connect(t, []Tool{echoDef().tool()}, false)
	ctx := context.Background()
	res, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Tools) != 1 {
		t.Fatalf("tools %d", len(res.Tools))
	}
	got := res.Tools[0]
	wantDesc := "Echo text back.\n\nUse it to check that a client can call tools.\n\n## Examples\n\nEcho a word twice:\n\n```json\n{\"text\":\"hi\",\"times\":2}\n```\n\ntimes defaults to 1."
	if got.Description != wantDesc {
		t.Fatalf("description\n%s", got.Description)
	}
	if a := got.Annotations; a == nil || !a.ReadOnlyHint || !a.IdempotentHint || a.DestructiveHint == nil || *a.DestructiveHint || a.OpenWorldHint == nil || *a.OpenWorldHint {
		t.Fatalf("annotations %+v", got.Annotations)
	}
	schema, _ := json.Marshal(got.InputSchema)
	for _, want := range []string{`"examples":[{"text":"hi","times":2}]`, `"required":["text"]`, `"description":"the text to echo back"`} {
		if !strings.Contains(string(schema), want) {
			t.Fatalf("input schema missing %s: %s", want, schema)
		}
	}
	if got.OutputSchema == nil {
		t.Fatal("no output schema")
	}

	call, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "echo_text", Arguments: map[string]any{"text": "ab", "times": 2}})
	if err != nil || call.IsError {
		t.Fatalf("call %+v %v", call, err)
	}
	out, _ := json.Marshal(call.StructuredContent)
	if string(out) != `{"echo":"abab"}` {
		t.Fatalf("structured %s", out)
	}
	call, err = cs.CallTool(ctx, &mcp.CallToolParams{Name: "echo_text", Arguments: map[string]any{"times": 2}})
	if err == nil && (call == nil || !call.IsError) {
		t.Fatalf("missing required input accepted: %+v", call)
	}
}

func TestConformanceRejects(t *testing.T) {
	type bare struct {
		X string `json:"x"`
	}
	bareTool := def[bare, any]{
		name:        "bare_tool",
		description: "Bare.",
		examples:    []byte(`[{"title": "Call it", "input": {"x": "y"}}]`),
		hints:       hints{readOnly: yes, destructive: no, idempotent: yes, openWorld: no},
		handler: func(context.Context, *mcp.CallToolRequest, bare) (*mcp.CallToolResult, any, error) {
			return &mcp.CallToolResult{}, nil, nil
		},
	}.tool()

	cases := []struct {
		name string
		mut  func(*def[echoInput, echoOutput])
		list func(Tool) []Tool
		fsys func(fstest.MapFS)
		want string
	}{
		{name: "camel case name", mut: func(d *def[echoInput, echoOutput]) { d.name = "echoText" }, want: "snake_case"},
		{name: "one word name", mut: func(d *def[echoInput, echoOutput]) { d.name = "echo" }, want: "snake_case"},
		{name: "duplicate", list: func(t Tool) []Tool { return []Tool{t, t} }, want: "registered twice"},
		{name: "empty description", mut: func(d *def[echoInput, echoOutput]) { d.description = " \n" }, want: "description is empty"},
		{name: "hint unset", mut: func(d *def[echoInput, echoOutput]) { d.hints.openWorld = unset }, want: "hint openWorld is not set"},
		{name: "no examples", mut: func(d *def[echoInput, echoOutput]) { d.examples = []byte(`[]`) }, want: "has no examples"},
		{name: "example off schema", mut: func(d *def[echoInput, echoOutput]) {
			d.examples = []byte(`[{"title": "No text", "input": {"times": 2}}]`)
		}, want: "does not match the input schema"},
		{name: "example unknown field", mut: func(d *def[echoInput, echoOutput]) {
			d.examples = []byte(`[{"title": "T", "input": {"text": "a"}, "output": {}}]`)
		}, want: "unknown field"},
		{name: "example without title", mut: func(d *def[echoInput, echoOutput]) {
			d.examples = []byte(`[{"input": {"text": "a"}}]`)
		}, want: "has no title"},
		{name: "over budget", mut: func(d *def[echoInput, echoOutput]) {
			d.description = strings.Repeat("x", maxDescription)
		}, want: "over the budget"},
		{name: "undescribed property", list: func(Tool) []Tool { return []Tool{bareTool} }, want: "property input.x has no description"},
		{name: "missing file", fsys: func(f fstest.MapFS) { delete(f, "echo_text.md") }, want: "missing echo_text.md"},
		{name: "stale file", fsys: func(f fstest.MapFS) {
			f["echo_text.examples.json"] = &fstest.MapFile{Data: []byte(`[]`)}
		}, want: "does not embed echo_text.examples.json"},
		{name: "orphan file", fsys: func(f fstest.MapFS) {
			f["old_tool.md"] = &fstest.MapFile{Data: []byte("Old.")}
		}, want: "no registered tool old_tool"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := echoDef()
			if tc.mut != nil {
				tc.mut(&d)
			}
			tool := d.tool()
			list := []Tool{tool}
			if tc.list != nil {
				list = tc.list(tool)
			}
			fsys := files(list...)
			if tc.fsys != nil {
				tc.fsys(fsys)
			}
			err := conformance(list, fsys)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want %q, got %v", tc.want, err)
			}
		})
	}
}

func TestNewServerRejectsBadExamples(t *testing.T) {
	d := echoDef()
	d.examples = []byte(`[{"title": "No text", "input": {}}]`)
	if _, err := newServer([]Tool{d.tool()}, "test", nil, false); err == nil || !strings.Contains(err.Error(), "tool echo_text") {
		t.Fatalf("err %v", err)
	}
}
