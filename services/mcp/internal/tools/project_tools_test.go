package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Izmno/assemble/services/mcp/internal/board" // pragma: allowlist secret
)

func projectUser() User {
	return User{ID: userID, Email: "ada@example.com", DisplayName: "Ada Lovelace"}
}

func projectAnswerOf(t *testing.T, res *mcp.CallToolResult) map[string]any {
	t.Helper()
	body := structured(t, res)
	project, _ := body["project"].(map[string]any)
	if project == nil {
		t.Fatalf("missing project in %s", mustJSON(body))
	}
	return project
}

func listedProjects(t *testing.T, cs *mcp.ClientSession) []any {
	t.Helper()
	body := structured(t, callTool(t, cs, "list_projects", map[string]any{}))
	projects, _ := body["projects"].([]any)
	return projects
}

// TestMCP_PRJ_01 covers create with a valid name and description.
func TestMCP_PRJ_01(t *testing.T) {
	fake := &fakeBoard{}
	cs := connectBoard(t, fake, projectUser())
	res := callTool(t, cs, "create_project", map[string]any{"name": " Groundwork ", "description": "Go building blocks"})
	project := projectAnswerOf(t, res)
	if project["name"] != "Groundwork" || project["description"] != "Go building blocks" || project["id"] == "" {
		t.Fatalf("%s", mustJSON(project))
	}
	if len(fake.projectCreates) != 1 || fake.projectCreates[0].in.Name != "Groundwork" || fake.projectCreates[0].in.Description == nil || *fake.projectCreates[0].in.Description != "Go building blocks" {
		t.Fatalf("%+v", fake.projectCreates)
	}
	listed := listedProjects(t, cs)
	if len(listed) != 1 || listed[0].(map[string]any)["id"] != project["id"] || listed[0].(map[string]any)["name"] != "Groundwork" {
		t.Fatalf("%s", mustJSON(listed))
	}

	one := strings.Repeat("a", 1)
	sixtyFour := strings.Repeat("b", 64)
	padded := "  " + strings.Repeat("c", 64) + "  "
	for _, name := range []string{one, sixtyFour, padded} {
		got := projectAnswerOf(t, callTool(t, cs, "create_project", map[string]any{"name": name}))
		if got["name"] != strings.TrimSpace(name) {
			t.Fatalf("%q -> %s", name, mustJSON(got))
		}
	}
	desc500 := strings.Repeat("d", 500)
	got := projectAnswerOf(t, callTool(t, cs, "create_project", map[string]any{"name": "Desc500", "description": desc500}))
	if got["description"] != desc500 {
		t.Fatalf("%s", mustJSON(got))
	}
}

// TestMCP_PRJ_02 covers create with no description, null, or empty.
func TestMCP_PRJ_02(t *testing.T) {
	fake := &fakeBoard{}
	cs := connectBoard(t, fake, projectUser())
	for _, args := range []map[string]any{
		{"name": "G"},
		{"name": "H", "description": nil},
		{"name": "I", "description": ""},
	} {
		project := projectAnswerOf(t, callTool(t, cs, "create_project", args))
		if project["name"] != args["name"] || project["description"] != nil {
			t.Fatalf("%#v %s", args, mustJSON(project))
		}
	}
}

// TestMCP_PRJ_03 covers the published create_project description.
func TestMCP_PRJ_03(t *testing.T) {
	desc := publishedTool(t, "create_project").Description
	if !strings.Contains(desc, "list_projects") || !strings.Contains(strings.ToLower(desc), "only when the user asks") {
		t.Fatalf("%s", desc)
	}
}

// TestMCP_PRJ_04 covers update of supplied fields only.
func TestMCP_PRJ_04(t *testing.T) {
	desc := "Go building blocks"
	id := "b2c4aaaa-aaaa-4aaa-8aaa-000000000001"
	fake := &fakeBoard{projects: []board.Project{{ID: id, Name: "Groundwork", Description: &desc}}}
	cs := connectBoard(t, fake, projectUser())
	project := projectAnswerOf(t, callTool(t, cs, "update_project", map[string]any{"projectId": id, "description": "Go libraries"}))
	if project["id"] != id || project["name"] != "Groundwork" || project["description"] != "Go libraries" {
		t.Fatalf("%s", mustJSON(project))
	}
	if len(fake.projectUpdates) != 1 || fake.projectUpdates[0].in.Name != nil || !fake.projectUpdates[0].in.SetDescription {
		t.Fatalf("%+v", fake.projectUpdates)
	}

	project = projectAnswerOf(t, callTool(t, cs, "update_project", map[string]any{"projectId": id, "name": "Other", "description": "Go libraries"}))
	if project["name"] != "Other" || project["description"] != "Go libraries" {
		t.Fatalf("%s", mustJSON(project))
	}

	project = projectAnswerOf(t, callTool(t, cs, "update_project", map[string]any{"projectId": id, "name": "Other", "description": "Go libraries"}))
	if project["name"] != "Other" || project["description"] != "Go libraries" {
		t.Fatalf("repeat %s", mustJSON(project))
	}

	project = projectAnswerOf(t, callTool(t, cs, "update_project", map[string]any{"projectId": id, "name": "OTHER"}))
	if project["name"] != "OTHER" || project["description"] != "Go libraries" {
		t.Fatalf("case %s", mustJSON(project))
	}

	full := make([]board.Project, 100)
	for i := range full {
		full[i] = board.Project{ID: fmt.Sprintf("aaaaaaaa-aaaa-4aaa-8aaa-%012d", i+1), Name: fmt.Sprintf("P%03d", i)}
	}
	full[0] = board.Project{ID: id, Name: "OTHER", Description: strPtr("Go libraries")}
	fake.projects = full
	project = projectAnswerOf(t, callTool(t, cs, "update_project", map[string]any{"projectId": id, "name": "Kept"}))
	if project["name"] != "Kept" {
		t.Fatalf("update at 100 %s", mustJSON(project))
	}
}

// TestMCP_PRJ_05 covers clearing a description.
func TestMCP_PRJ_05(t *testing.T) {
	desc := "Go libraries"
	id := "b2c4aaaa-aaaa-4aaa-8aaa-000000000001"
	fake := &fakeBoard{projects: []board.Project{{ID: id, Name: "Groundwork", Description: &desc}}}
	cs := connectBoard(t, fake, projectUser())
	project := projectAnswerOf(t, callTool(t, cs, "update_project", map[string]any{"projectId": id, "description": ""}))
	if project["description"] != nil || project["name"] != "Groundwork" {
		t.Fatalf("%s", mustJSON(project))
	}
	fake.projects[0].Description = &desc
	project = projectAnswerOf(t, callTool(t, cs, "update_project", map[string]any{"projectId": id, "description": nil}))
	if project["description"] != nil || project["name"] != "Groundwork" {
		t.Fatalf("null %s", mustJSON(project))
	}
}

// TestMCP_PRJ_06 covers an update with no fields.
func TestMCP_PRJ_06(t *testing.T) {
	id := "b2c4aaaa-aaaa-4aaa-8aaa-000000000001"
	fake := &fakeBoard{projects: []board.Project{{ID: id, Name: "Groundwork"}}}
	cs := connectBoard(t, fake, projectUser())
	res := callToolOK(t, cs, "update_project", map[string]any{"projectId": id})
	text := toolText(res)
	if !res.IsError || !strings.HasPrefix(text, "invalid_request") || !strings.Contains(text, "name") || !strings.Contains(text, "description") {
		t.Fatalf("%q", text)
	}
	if len(fake.projectUpdates) != 0 || fake.projects[0].Name != "Groundwork" {
		t.Fatalf("stored %+v updates %+v", fake.projects, fake.projectUpdates)
	}
}

// TestMCP_PRJ_07 covers name limits.
func TestMCP_PRJ_07(t *testing.T) {
	fake := &fakeBoard{}
	cs := connectBoard(t, fake, projectUser())
	tooLong := strings.Repeat("a", 65)
	for _, args := range []any{
		map[string]any{"name": tooLong},
		map[string]any{"name": ""},
		map[string]any{"name": "   "},
		map[string]any{"name": nil},
		map[string]any{"name": 1},
		map[string]any{},
	} {
		res := callToolOK(t, cs, "create_project", args)
		text := toolText(res)
		if !res.IsError || !strings.HasPrefix(text, "invalid_request") || !strings.Contains(text, "name") || !strings.Contains(text, "1 to 64") {
			t.Fatalf("%#v %q", args, text)
		}
	}
	if len(fake.projects) != 0 || len(fake.projectCreates) != 0 {
		t.Fatalf("stored %+v", fake.projects)
	}

	id := "b2c4aaaa-aaaa-4aaa-8aaa-000000000001"
	fake.projects = []board.Project{{ID: id, Name: "Groundwork"}}
	res := callToolOK(t, cs, "update_project", map[string]any{"projectId": id, "name": tooLong})
	text := toolText(res)
	if !res.IsError || !strings.Contains(text, "name") || !strings.Contains(text, "1 to 64") || fake.projects[0].Name != "Groundwork" {
		t.Fatalf("%q %+v", text, fake.projects)
	}
	if utf8.RuneCountInString(strings.Repeat("é", 64)) != 64 {
		t.Fatal("rune count")
	}
	project := projectAnswerOf(t, callTool(t, cs, "create_project", map[string]any{"name": strings.Repeat("é", 64)}))
	if project["name"] != strings.Repeat("é", 64) {
		t.Fatalf("%s", mustJSON(project))
	}
}

// TestMCP_PRJ_08 covers description limits.
func TestMCP_PRJ_08(t *testing.T) {
	id := "b2c4aaaa-aaaa-4aaa-8aaa-000000000001"
	fake := &fakeBoard{projects: []board.Project{{ID: id, Name: "Groundwork"}}}
	cs := connectBoard(t, fake, projectUser())
	res := callToolOK(t, cs, "update_project", map[string]any{"projectId": id, "name": "Other", "description": strings.Repeat("x", 501)})
	text := toolText(res)
	if !res.IsError || !strings.HasPrefix(text, "invalid_request") || !strings.Contains(text, "description") || !strings.Contains(text, "500") {
		t.Fatalf("%q", text)
	}
	if fake.projects[0].Name != "Groundwork" || len(fake.projectUpdates) != 0 {
		t.Fatalf("%+v %+v", fake.projects, fake.projectUpdates)
	}
	res = callToolOK(t, cs, "create_project", map[string]any{"name": "G", "description": 1})
	text = toolText(res)
	if !res.IsError || !strings.Contains(text, "description") || !strings.Contains(text, "500") || len(fake.projects) != 1 {
		t.Fatalf("%q %+v", text, fake.projects)
	}
}

// TestMCP_PRJ_09 covers unique names ignoring case.
func TestMCP_PRJ_09(t *testing.T) {
	fake := &fakeBoard{projects: []board.Project{{ID: "b2c4aaaa-aaaa-4aaa-8aaa-000000000001", Name: "Groundwork"}}}
	cs := connectBoard(t, fake, projectUser())
	res := callToolOK(t, cs, "create_project", map[string]any{"name": "groundwork"})
	if !res.IsError || !strings.HasPrefix(toolText(res), "name_taken") || len(fake.projects) != 1 {
		t.Fatalf("%q %+v", toolText(res), fake.projects)
	}
	res = callToolOK(t, cs, "create_project", map[string]any{"name": "Groundwork"})
	if !res.IsError || !strings.HasPrefix(toolText(res), "name_taken") || len(fake.projects) != 1 {
		t.Fatalf("repeat %q %+v", toolText(res), fake.projects)
	}

	fake.projects = append(fake.projects, board.Project{ID: "b2c4aaaa-aaaa-4aaa-8aaa-000000000002", Name: "Other"})
	res = callToolOK(t, cs, "update_project", map[string]any{"projectId": "b2c4aaaa-aaaa-4aaa-8aaa-000000000002", "name": "GROUNDWORK"})
	if !res.IsError || !strings.HasPrefix(toolText(res), "name_taken") || fake.projects[1].Name != "Other" {
		t.Fatalf("update %q %+v", toolText(res), fake.projects)
	}

	full := make([]board.Project, 100)
	for i := range full {
		full[i] = board.Project{ID: fmt.Sprintf("aaaaaaaa-aaaa-4aaa-8aaa-%012d", i+1), Name: fmt.Sprintf("P%03d", i)}
	}
	full[0].Name = "Groundwork"
	fake.projects = full
	res = callToolOK(t, cs, "create_project", map[string]any{"name": "groundwork"})
	if !res.IsError || !strings.Contains(toolText(res), "100") || strings.HasPrefix(toolText(res), "name_taken") {
		t.Fatalf("limit before taken %q", toolText(res))
	}
}

// TestMCP_PRJ_10 covers the 100-project limit.
func TestMCP_PRJ_10(t *testing.T) {
	projects := make([]board.Project, 99)
	for i := range projects {
		projects[i] = board.Project{ID: fmt.Sprintf("aaaaaaaa-aaaa-4aaa-8aaa-%012d", i+1), Name: fmt.Sprintf("P%03d", i)}
	}
	fake := &fakeBoard{projects: projects}
	cs := connectBoard(t, fake, projectUser())
	project := projectAnswerOf(t, callTool(t, cs, "create_project", map[string]any{"name": "Groundwork"}))
	if project["name"] != "Groundwork" || len(fake.projects) != 100 {
		t.Fatalf("%s len %d", mustJSON(project), len(fake.projects))
	}
	res := callToolOK(t, cs, "create_project", map[string]any{"name": "Extra"})
	if !res.IsError || !strings.HasPrefix(toolText(res), "invalid_request") || !strings.Contains(toolText(res), "100") || len(fake.projects) != 100 {
		t.Fatalf("%q len %d", toolText(res), len(fake.projects))
	}
}

// TestMCP_PRJ_11 covers unknown or malformed project ids.
func TestMCP_PRJ_11(t *testing.T) {
	id := "b2c4aaaa-aaaa-4aaa-8aaa-000000000001"
	fake := &fakeBoard{projects: []board.Project{{ID: id, Name: "Groundwork"}}}
	cs := connectBoard(t, fake, projectUser())
	res := callToolOK(t, cs, "update_project", map[string]any{"projectId": "abc", "name": "Other"})
	if !res.IsError || !strings.HasPrefix(toolText(res), "not_found") || fake.projects[0].Name != "Groundwork" {
		t.Fatalf("%q %+v", toolText(res), fake.projects)
	}
	res = callToolOK(t, cs, "update_project", map[string]any{"projectId": unknownProject, "name": "Other"})
	if !res.IsError || !strings.HasPrefix(toolText(res), "not_found") || fake.projects[0].Name != "Groundwork" {
		t.Fatalf("unknown %q", toolText(res))
	}
}

// TestMCP_PRJ_12 covers malformed arguments.
func TestMCP_PRJ_12(t *testing.T) {
	fake := &fakeBoard{}
	cs := connectBoard(t, fake, projectUser())
	res := callToolOK(t, cs, "create_project", map[string]any{"name": "Groundwork", "rules": "Go only."})
	if !res.IsError || !strings.HasPrefix(toolText(res), "invalid_request") || len(fake.projects) != 0 {
		t.Fatalf("%q %+v", toolText(res), fake.projects)
	}
	for _, args := range []any{[]any{"Groundwork"}, "Groundwork", 1} {
		res = callToolOK(t, cs, "create_project", args)
		if !res.IsError || !strings.HasPrefix(toolText(res), "invalid_request") {
			t.Fatalf("%#v %q", args, toolText(res))
		}
	}
	id := "b2c4aaaa-aaaa-4aaa-8aaa-000000000001"
	fake.projects = []board.Project{{ID: id, Name: "Groundwork"}}
	for _, args := range []any{
		map[string]any{"name": "Other"},
		map[string]any{"projectId": 1, "name": "Other"},
		map[string]any{"projectId": id, "name": "Other", "lineId": "x"},
	} {
		res = callToolOK(t, cs, "update_project", args)
		if !res.IsError || !strings.HasPrefix(toolText(res), "invalid_request") || fake.projects[0].Name != "Groundwork" {
			t.Fatalf("%#v %q", args, toolText(res))
		}
	}
}

// TestMCP_PRJ_13 covers signed-in callers.
func TestMCP_PRJ_13(t *testing.T) {
	fake := &fakeBoard{}
	cs := connectBoard(t, fake, User{ID: userID, Email: "ada@example.com", DisplayName: "Ada Lovelace"})
	created := projectAnswerOf(t, callTool(t, cs, "create_project", map[string]any{"name": "Groundwork"}))
	renamed := projectAnswerOf(t, callTool(t, cs, "update_project", map[string]any{"projectId": created["id"], "name": "Groundwork 2"}))
	if renamed["name"] != "Groundwork 2" {
		t.Fatalf("%s", mustJSON(renamed))
	}

	cs = connectBoard(t, fake, User{})
	before := len(fake.projectCreates)
	assertToolText(t, callToolOK(t, cs, "create_project", map[string]any{"name": "Nope"}), "unavailable: no signed-in user")
	assertToolText(t, callToolOK(t, cs, "update_project", map[string]any{"projectId": created["id"], "name": "Nope"}), "unavailable: no signed-in user")
	if len(fake.projectCreates) != before {
		t.Fatalf("unsigned stored %+v", fake.projectCreates)
	}
}

// TestMCP_PRJ_14 covers board failure without retrying the write.
func TestMCP_PRJ_14(t *testing.T) {
	id := "b2c4aaaa-aaaa-4aaa-8aaa-000000000001"
	user := projectUser()
	fake := &fakeBoard{projects: []board.Project{{ID: id, Name: "Groundwork"}}, err: errors.New("connection refused")}
	cs := connectBoard(t, fake, user)
	assertToolText(t, callToolOK(t, cs, "update_project", map[string]any{"projectId": id, "name": "Other"}), "unavailable: connection refused")
	if len(fake.projectUpdates) != 1 {
		t.Fatalf("retries %d", len(fake.projectUpdates))
	}

	fake.err = context.DeadlineExceeded
	assertToolText(t, callToolOK(t, cs, "create_project", map[string]any{"name": "Other"}), "unavailable: board request timed out")
	if len(fake.projectCreates) != 1 {
		t.Fatalf("create retries %d", len(fake.projectCreates))
	}

	fake.err = &board.APIError{Status: http.StatusInternalServerError, Code: "internal", Message: "board request failed"}
	assertToolText(t, callToolOK(t, cs, "update_project", map[string]any{"projectId": id, "name": "Other"}), "unavailable: board request failed")

	cs = connectBoard(t, nil, user)
	assertToolText(t, callToolOK(t, cs, "create_project", map[string]any{"name": "Other"}), "unavailable: board is not configured")
	assertToolText(t, callToolOK(t, cs, "update_project", map[string]any{"projectId": id, "name": "Other"}), "unavailable: board is not configured")
}

// TestMCP_PRJ_15 covers concurrent updates of different fields.
func TestMCP_PRJ_15(t *testing.T) {
	desc := "A"
	id := "b2c4aaaa-aaaa-4aaa-8aaa-000000000001"
	fake := &fakeBoard{projects: []board.Project{{ID: id, Name: "Groundwork", Description: &desc}}}
	cs := connectBoard(t, fake, projectUser())
	var wg sync.WaitGroup
	wg.Add(2)
	errs := make(chan error, 2)
	go func() {
		defer wg.Done()
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "update_project", Arguments: map[string]any{"projectId": id, "name": "Other"}})
		if err != nil {
			errs <- err
			return
		}
		if res == nil || res.IsError {
			errs <- errors.New(toolText(res))
		}
	}()
	go func() {
		defer wg.Done()
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "update_project", Arguments: map[string]any{"projectId": id, "description": "B"}})
		if err != nil {
			errs <- err
			return
		}
		if res == nil || res.IsError {
			errs <- errors.New(toolText(res))
		}
	}()
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	if fake.projects[0].Name != "Other" || fake.projects[0].Description == nil || *fake.projects[0].Description != "B" {
		t.Fatalf("%+v", fake.projects[0])
	}
}

// TestMCP_PRJ_16 covers preserved item assignment and list_projects.
func TestMCP_PRJ_16(t *testing.T) {
	id := "b2c4aaaa-aaaa-4aaa-8aaa-000000000001"
	itemID := "c1d2aaaa-aaaa-4aaa-8aaa-000000000001"
	fake := &fakeBoard{
		projects: []board.Project{{ID: id, Name: "Groundwork"}},
		items: map[string]board.Item{
			itemID: {ID: itemID, Title: "Spec", CreatedBy: "Ada", CreatedAt: when, Status: "in_progress", StatusChangedAt: when},
		},
		itemProjects: map[string]*board.ProjectRef{
			itemID: {ID: id, Name: "Groundwork"},
		},
		artifacts: map[string][]board.ArtifactSummary{itemID: {}},
		messages:  map[string][]board.Message{itemID: {}},
	}
	cs := connectBoard(t, fake, projectUser())
	callTool(t, cs, "update_project", map[string]any{"projectId": id, "name": "Other"})
	raw := mustJSON(structured(t, callTool(t, cs, "get_item", map[string]any{"itemId": itemID})))
	if !strings.Contains(raw, `"id":"`+id+`"`) {
		t.Fatal(raw)
	}
	tool := publishedTool(t, "list_projects")
	schema := inputSchema(t, tool)
	props, _ := schema["properties"].(map[string]any)
	if len(props) != 0 {
		t.Fatalf("list_projects input %v", props)
	}
	listed := listedProjects(t, cs)
	if len(listed) != 1 || listed[0].(map[string]any)["name"] != "Other" || listed[0].(map[string]any)["id"] != id {
		t.Fatalf("%s", mustJSON(listed))
	}
	out, err := json.Marshal(tool.OutputSchema)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{`"id"`, `"name"`, `"description"`, `"projects"`} {
		if !strings.Contains(string(out), field) {
			t.Fatalf("missing %s in %s", field, out)
		}
	}
}

func strPtr(s string) *string { return &s }
