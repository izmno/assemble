package tools

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Izmno/assemble/services/mcp/internal/board"    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/mcp/internal/stations" // pragma: allowlist secret
)

const (
	lineMain     = "1b7eaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	lineResearch = "90aaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
)

type fakeStations struct {
	lines []stations.Line
	err   error
	calls int
}

func (f *fakeStations) ListLines(context.Context) ([]stations.Line, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	if f.lines == nil {
		return []stations.Line{}, nil
	}
	return append([]stations.Line(nil), f.lines...), nil
}

func twoLines() []stations.Line {
	return []stations.Line{
		{ID: lineMain, Name: "Main line", CreatedAt: when},
		{ID: lineResearch, Name: "Research", CreatedAt: when},
	}
}

func lineUser() User {
	return User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"}
}

func connectLines(t *testing.T, s Stations, user User) *mcp.ClientSession {
	t.Helper()
	return connectDeps(t, Deps{Stations: s}, user)
}

func connectDeps(t *testing.T, d Deps, user User) *mcp.ClientSession {
	t.Helper()
	ctx := WithUser(context.Background(), user)
	srv, err := newServer(all(d), "test", nil, true)
	if err != nil {
		t.Fatal(err)
	}
	st, ct := mcp.NewInMemoryTransports()
	ss, err := srv.Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "v0"}, nil).Connect(context.Background(), ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cs.Close()
		_ = ss.Wait()
	})
	return cs
}

func listedLines(t *testing.T, body map[string]any) []map[string]any {
	t.Helper()
	raw, _ := body["lines"].([]any)
	out := make([]map[string]any, 0, len(raw))
	for _, item := range raw {
		row, _ := item.(map[string]any)
		out = append(out, row)
	}
	return out
}

// TestMCP_LINES_01 covers listing every line in stations order with id and name.
func TestMCP_LINES_01(t *testing.T) {
	fake := &fakeStations{lines: twoLines()}
	cs := connectLines(t, fake, lineUser())
	for _, args := range []any{map[string]any{}, nil} {
		body := structured(t, callTool(t, cs, "list_lines", args))
		lines := listedLines(t, body)
		if len(lines) != 2 {
			t.Fatalf("%s", mustJSON(body))
		}
		if lines[0]["id"] != lineMain || lines[0]["name"] != "Main line" || lines[1]["id"] != lineResearch || lines[1]["name"] != "Research" {
			t.Fatalf("%s", mustJSON(body))
		}
		raw := mustJSON(body)
		if strings.Contains(raw, `"createdAt"`) || strings.Contains(raw, `"lines":null`) {
			t.Fatal(raw)
		}
	}
	if fake.calls != 2 {
		t.Fatalf("calls %d", fake.calls)
	}

	fake.lines = []stations.Line{{ID: lineMain, Name: "Main line", CreatedAt: when}}
	body := structured(t, callTool(t, cs, "list_lines", map[string]any{}))
	lines := listedLines(t, body)
	if len(lines) != 1 || lines[0]["isFirst"] != true {
		t.Fatalf("%s", mustJSON(body))
	}

	fake.lines = []stations.Line{
		{ID: lineMain, Name: "Main line", CreatedAt: when},
		{ID: lineResearch, Name: "Lab", CreatedAt: when},
	}
	body = structured(t, callTool(t, cs, "list_lines", map[string]any{}))
	lines = listedLines(t, body)
	if len(lines) != 2 || lines[0]["name"] != "Main line" || lines[1]["name"] != "Lab" || lines[1]["isFirst"] != false {
		t.Fatalf("later rename %s", mustJSON(body))
	}
}

// TestMCP_LINES_02 covers isFirst on the first entry, including after a rename.
func TestMCP_LINES_02(t *testing.T) {
	fake := &fakeStations{lines: twoLines()}
	cs := connectLines(t, fake, lineUser())
	body := structured(t, callTool(t, cs, "list_lines", map[string]any{}))
	lines := listedLines(t, body)
	if len(lines) != 2 || lines[0]["isFirst"] != true || lines[1]["isFirst"] != false {
		t.Fatalf("%s", mustJSON(body))
	}

	fake.lines = []stations.Line{
		{ID: lineMain, Name: "Primary", CreatedAt: when},
		{ID: lineResearch, Name: "Research", CreatedAt: when},
	}
	body = structured(t, callTool(t, cs, "list_lines", map[string]any{}))
	lines = listedLines(t, body)
	if len(lines) != 2 || lines[0]["name"] != "Primary" || lines[0]["isFirst"] != true || lines[1]["isFirst"] != false {
		t.Fatalf("renamed first %s", mustJSON(body))
	}
}

// TestMCP_LINES_03 covers malformed arguments.
func TestMCP_LINES_03(t *testing.T) {
	fake := &fakeStations{lines: twoLines()}
	cs := connectLines(t, fake, lineUser())
	for _, args := range []any{
		map[string]any{"lineId": lineMain},
		[]any{},
		"lines",
		nil,
	} {
		if args == nil {
			res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "list_lines", Arguments: json.RawMessage(`null`)})
			if err != nil || res == nil || !res.IsError || !strings.HasPrefix(toolText(res), "invalid_request") {
				t.Fatalf("null args %v %q", err, toolText(res))
			}
			continue
		}
		res := callToolOK(t, cs, "list_lines", args)
		if !res.IsError || !strings.HasPrefix(toolText(res), "invalid_request") {
			t.Fatalf("%v -> %q", args, toolText(res))
		}
	}
	if fake.calls != 0 {
		t.Fatalf("stations calls %d", fake.calls)
	}
}

// TestMCP_LINES_04 covers a signed-in caller with no special role, and a missing user.
func TestMCP_LINES_04(t *testing.T) {
	fake := &fakeStations{lines: twoLines()}
	cs := connectLines(t, fake, User{ID: userID, Email: "grace@example.com", DisplayName: "Grace Hopper"})
	body := structured(t, callTool(t, cs, "list_lines", map[string]any{}))
	if len(listedLines(t, body)) != 2 {
		t.Fatalf("%s", mustJSON(body))
	}

	cs = connectLines(t, fake, User{})
	before := fake.calls
	assertToolText(t, callToolOK(t, cs, "list_lines", map[string]any{}), "unavailable: no signed-in user")
	if fake.calls != before {
		t.Fatalf("stations calls %d", fake.calls)
	}
}

// TestMCP_LINES_06 covers an unconfigured stations source and stations errors.
func TestMCP_LINES_06(t *testing.T) {
	user := lineUser()
	cs := connectLines(t, nil, user)
	assertToolText(t, callToolOK(t, cs, "list_lines", map[string]any{}), "unavailable: stations is not configured")

	fake := &fakeStations{lines: twoLines()}
	cs = connectLines(t, fake, user)
	for _, tc := range []struct {
		err  error
		want string
	}{
		{&stations.APIError{Status: http.StatusInternalServerError, Code: "internal", Message: "stations request failed"}, "unavailable: stations request failed"},
		{&stations.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "invalid request"}, "unavailable: invalid request"},
		{errors.New("connection refused"), "unavailable: connection refused"},
		{context.DeadlineExceeded, "unavailable: stations request timed out"},
	} {
		fake.err = tc.err
		assertToolText(t, callToolOK(t, cs, "list_lines", map[string]any{}), tc.want)
	}
}

// TestMCP_LINES_07 covers list_projects while list_lines is unavailable.
func TestMCP_LINES_07(t *testing.T) {
	fake := &fakeBoard{projects: []board.Project{{ID: projectGoblinery, Name: "Goblinery"}}}
	cs := connectDeps(t, Deps{Board: fake}, lineUser())
	assertToolText(t, callToolOK(t, cs, "list_lines", map[string]any{}), "unavailable: stations is not configured")
	body := structured(t, callTool(t, cs, "list_projects", map[string]any{}))
	projects, _ := body["projects"].([]any)
	if len(projects) != 1 {
		t.Fatalf("%s", mustJSON(body))
	}
}

// TestMCP_LINES_09 covers the published list_lines description.
func TestMCP_LINES_09(t *testing.T) {
	desc := publishedTool(t, "list_lines").Description
	assertContainsAll(t, desc,
		"lists every line with its id and name",
		"isFirst marks the line used by items without a project and by projects for which nobody chose a line",
		"The id is used to choose the line of a project",
	)
	tool := publishedTool(t, "list_lines")
	if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint || tool.Annotations.DestructiveHint == nil || *tool.Annotations.DestructiveHint || !tool.Annotations.IdempotentHint || tool.Annotations.OpenWorldHint == nil || *tool.Annotations.OpenWorldHint {
		t.Fatalf("annotations %+v", tool.Annotations)
	}
	schema := inputSchema(t, tool)
	props, _ := schema["properties"].(map[string]any)
	if len(props) != 0 {
		t.Fatalf("input %v", props)
	}
}

// TestMCP_LINES_10 covers that the published tool list gained only list_lines.
func TestMCP_LINES_10(t *testing.T) {
	tools := publishedTools(t)
	want := []string{
		"claim_work", "create_item", "create_project", "get_artifact", "get_item", "get_project",
		"list_items", "list_lines", "list_projects", "list_work", "post_message",
		"release_work", "review_item", "set_item_project", "submit_artifact", "submit_inspection",
		"update_project", "whoami",
	}
	if len(tools) != len(want) {
		t.Fatalf("tool count %d, want %d", len(tools), len(want))
	}
	for _, name := range want {
		if tools[name] == nil {
			t.Fatalf("missing tool %s", name)
		}
	}
}
