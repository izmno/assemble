package tools

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Izmno/assemble/services/mcp/internal/board" // pragma: allowlist secret
)

// publishedTools returns the tools/list result an MCP client receives.
func publishedTools(t *testing.T) map[string]*mcp.Tool {
	t.Helper()
	cs := connectServer(t)
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	out := make(map[string]*mcp.Tool, len(res.Tools))
	for _, tool := range res.Tools {
		out[tool.Name] = tool
	}
	return out
}

func publishedTool(t *testing.T, name string) *mcp.Tool {
	t.Helper()
	tool, ok := publishedTools(t)[name]
	if !ok {
		t.Fatalf("tools/list has no %s", name)
	}
	return tool
}

func inputSchema(t *testing.T, tool *mcp.Tool) map[string]any {
	t.Helper()
	raw, err := json.Marshal(tool.InputSchema)
	if err != nil {
		t.Fatal(err)
	}
	var schema map[string]any
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	return schema
}

func schemaTypes(v any) []string {
	switch t := v.(type) {
	case string:
		return []string{t}
	case []any:
		out := make([]string, 0, len(t))
		for _, item := range t {
			s, _ := item.(string)
			out = append(out, s)
		}
		return out
	default:
		return nil
	}
}

func schemaRequired(schema map[string]any) []string {
	raw, _ := schema["required"].([]any)
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		s, _ := item.(string)
		out = append(out, s)
	}
	return out
}

func assertContainsAll(t *testing.T, text string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in %q", want, text)
		}
	}
}

// TestClaimWorkLineDescription covers MCP-LIN-01 and the claim_work matrix
// rows: project's line, fallback with no project, fallback when the project
// has no line of its own, and no_stations.
func TestClaimWorkLineDescription(t *testing.T) {
	desc := publishedTool(t, "claim_work").Description
	cases := []struct {
		name  string
		wants []string
	}{
		{name: "project line", wants: []string{"first station of its project's line"}},
		{name: "no project fallback", wants: []string{"first line when the item has no project"}},
		{name: "project has no line", wants: []string{"its project has no line of its own"}},
		{name: "no_stations", wants: []string{"no_stations is returned when that line has no stations"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertContainsAll(t, desc, tc.wants...)
		})
	}
}

// TestSubmitArtifactLineDescription covers MCP-LIN-02 and the submit_artifact
// matrix rows: project's line, fallback with no project, fallback when the
// project has no line of its own, and no_stations.
func TestSubmitArtifactLineDescription(t *testing.T) {
	desc := publishedTool(t, "submit_artifact").Description
	cases := []struct {
		name  string
		wants []string
	}{
		{name: "project line", wants: []string{"first station of its project's line"}},
		{name: "no project fallback", wants: []string{"first line when the item has no project"}},
		{name: "project has no line", wants: []string{"its project has no line of its own"}},
		{name: "no_stations", wants: []string{"no_stations is returned when that line has no stations"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertContainsAll(t, desc, tc.wants...)
		})
	}
}

// TestCreateItemStationAnyLine covers MCP-LIN-03: the published stationId
// description accepts a station of any line.
func TestCreateItemStationAnyLine(t *testing.T) {
	tool := publishedTool(t, "create_item")
	schema := inputSchema(t, tool)
	props, _ := schema["properties"].(map[string]any)
	station, _ := props["stationId"].(map[string]any)
	desc, _ := station["description"].(string)
	if !strings.Contains(strings.ToLower(desc), "station of any line") {
		t.Fatalf("stationId description %q", desc)
	}
	if strings.Contains(desc, "on the line") {
		t.Fatalf("stationId still implies a single line: %q", desc)
	}
}

// TestMCPLineContractUnchanged covers MCP-LIN-04 and the unchanged-contract
// matrix row: tool names, input property names/types/required lists, and
// runtime answers of list_work, claim_work, submit_artifact, and create_item.
func TestMCPLineContractUnchanged(t *testing.T) {
	tools := publishedTools(t)
	wantNames := []string{
		"claim_work", "create_item", "create_project", "get_artifact", "get_item", "get_project", "list_items",
		"list_lines", "list_projects", "list_work", "post_message", "release_work", "review_item",
		"set_item_project", "submit_artifact", "submit_inspection", "update_project", "whoami",
	}
	if len(tools) != len(wantNames) {
		t.Fatalf("tool count %d, want %d", len(tools), len(wantNames))
	}
	for _, name := range wantNames {
		if tools[name] == nil {
			t.Fatalf("missing tool %s", name)
		}
	}

	wantInputs := map[string]struct {
		required []string
		props    map[string][]string
	}{
		"claim_work": {
			required: []string{"itemId", "role"},
			props: map[string][]string{
				"agent":  {"null", "string"},
				"itemId": {"string"},
				"role":   {"string"},
			},
		},
		"create_item": {
			required: []string{"title"},
			props: map[string][]string{
				"description": {"null", "string"},
				"projectId":   {"null", "string"},
				"source":      {"null", "string"},
				"stationId":   {"null", "string"},
				"title":       {"string"},
			},
		},
		"get_artifact": {
			required: []string{"itemId"},
			props: map[string][]string{
				"itemId":    {"string"},
				"stationId": {"string"},
				"version":   {"integer"},
			},
		},
		"get_item": {
			required: []string{"itemId"},
			props:    map[string][]string{"itemId": {"string"}},
		},
		"get_project": {
			required: []string{"projectId"},
			props:    map[string][]string{"projectId": {"string"}},
		},
		"list_items": {
			props: map[string][]string{
				"projectId": {"string"},
				"stationId": {"string"},
			},
		},
		"list_lines":    {},
		"list_projects": {},
		"list_work": {
			required: []string{"role"},
			props: map[string][]string{
				"agent":     {"null", "string"},
				"projectId": {"null", "string"},
				"role":      {"string"},
				"stationId": {"string"},
			},
		},
		"post_message": {
			required: []string{"itemId", "kind", "body"},
			props: map[string][]string{
				"as":      {"string"},
				"body":    {"string"},
				"itemId":  {"string"},
				"kind":    {"string"},
				"replyTo": {"null", "string"},
			},
		},
		"release_work": {
			required: []string{"itemId"},
			props:    map[string][]string{"itemId": {"string"}},
		},
		"set_item_project": {
			required: []string{"itemId", "projectId"},
			props: map[string][]string{
				"itemId":    {"string"},
				"projectId": {"null", "string"},
			},
		},
		"review_item": {
			required: []string{"itemId", "decision"},
			props: map[string][]string{
				"comment":         {"null", "string"},
				"decision":        {"string"},
				"itemId":          {"string"},
				"targetStationId": {"null", "string"},
			},
		},
		"submit_artifact": {
			required: []string{"itemId", "content"},
			props: map[string][]string{
				"agent":   {"null", "string"},
				"content": {"string"},
				"itemId":  {"string"},
				"note":    {"null", "string"},
				"type":    {"null", "string"},
			},
		},
		"submit_inspection": {
			required: []string{"itemId", "version", "kind", "verdict"},
			props: map[string][]string{
				"agent":    {"null", "string"},
				"findings": {"null", "array"},
				"itemId":   {"string"},
				"kind":     {"string"},
				"summary":  {"null", "string"},
				"verdict":  {"string"},
				"version":  {"integer"},
			},
		},
		"whoami": {},
	}
	for name, want := range wantInputs {
		t.Run("schema/"+name, func(t *testing.T) {
			schema := inputSchema(t, tools[name])
			gotReq := schemaRequired(schema)
			wantReq := want.required
			if wantReq == nil {
				wantReq = []string{}
			}
			if !reflect.DeepEqual(gotReq, wantReq) {
				t.Fatalf("required %v, want %v", gotReq, wantReq)
			}
			props, _ := schema["properties"].(map[string]any)
			if len(props) != len(want.props) {
				t.Fatalf("properties %v, want %v", keys(props), keysOf(want.props))
			}
			for prop, types := range want.props {
				p, _ := props[prop].(map[string]any)
				if p == nil {
					t.Fatalf("missing property %s", prop)
				}
				if got := schemaTypes(p["type"]); !reflect.DeepEqual(got, types) {
					t.Fatalf("%s type %v, want %v", prop, got, types)
				}
			}
		})
	}

	user := User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"}
	t.Run("runtime/list_work", func(t *testing.T) {
		fake := &fakeBoard{entries: map[string][]board.WorkEntry{"builder": {builderEntry()}}}
		cs := connectBoard(t, fake, user)
		body := structured(t, callTool(t, cs, "list_work", map[string]any{"role": "builder"}))
		work, _ := body["work"].([]any)
		if len(work) != 1 {
			t.Fatalf("%s", mustJSON(body))
		}
		if len(fake.work) != 1 || fake.work[0] != (workCall{role: "builder", userID: userID}) {
			t.Fatalf("%+v", fake.work)
		}
		res := callToolOK(t, cs, "list_work", map[string]any{"role": "human"})
		if !res.IsError || !strings.Contains(toolText(res), "role") {
			t.Fatalf("list_work invalid role: %q", toolText(res))
		}
	})
	t.Run("runtime/claim_work", func(t *testing.T) {
		fake := &fakeBoard{}
		cs := connectBoard(t, fake, user)
		body := structured(t, callTool(t, cs, "claim_work", map[string]any{"itemId": itemAtStation, "role": "builder"}))
		claim, _ := body["claim"].(map[string]any)
		if claim["by"] != "Ada" || claim["role"] != "builder" || claim["agent"] != nil {
			t.Fatalf("%s", mustJSON(body))
		}
		if len(fake.claims) != 1 || fake.claims[0] != (claimCall{itemID: itemAtStation, role: "builder", userID: userID}) {
			t.Fatalf("%+v", fake.claims)
		}
		assertToolText(t, callToolOK(t, cs, "claim_work", map[string]any{"itemId": " ", "role": "builder"}), "invalid_request: itemId is required")
	})
	t.Run("runtime/submit_artifact", func(t *testing.T) {
		fake := &fakeBoard{}
		cs := connectBoard(t, fake, user)
		content := "The rate limit is 100 requests a minute."
		raw := mustJSON(structured(t, callTool(t, cs, "submit_artifact", map[string]any{"itemId": itemAtStation, "content": content})))
		if !strings.Contains(raw, `"content":"`+content+`"`) || !strings.Contains(raw, `"inspections":[]`) {
			t.Fatal(raw)
		}
		if len(fake.submits) != 1 || fake.submits[0].itemID != itemAtStation || fake.submits[0].in.Content != content {
			t.Fatalf("%+v", fake.submits)
		}
		assertToolText(t, callToolOK(t, cs, "submit_artifact", map[string]any{"itemId": itemAtStation, "content": "hello", "type": "link"}), "invalid_request: type must be text")
	})
	t.Run("runtime/create_item", func(t *testing.T) {
		fake := &fakeBoard{}
		cs := connectBoard(t, fake, User{ID: userID, Email: "ada@example.com", DisplayName: "Ada Lovelace"})
		raw := mustJSON(structured(t, callTool(t, cs, "create_item", map[string]any{"title": "Add search"})))
		if !strings.Contains(raw, `"title":"Add search"`) || !strings.Contains(raw, `"stationId":null`) || !strings.Contains(raw, `"status":"in_progress"`) {
			t.Fatal(raw)
		}
		if len(fake.creates) != 1 || fake.creates[0].in.Title != "Add search" || fake.creates[0].in.StationID != nil {
			t.Fatalf("%+v", fake.creates)
		}
		assertToolText(t, callToolOK(t, cs, "create_item", map[string]any{"title": " "}), "invalid_request: title is required")
	})
}

func keys(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func keysOf(m map[string][]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
