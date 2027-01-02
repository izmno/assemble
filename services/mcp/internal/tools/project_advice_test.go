package tools

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Izmno/assemble/services/mcp/internal/board" // pragma: allowlist secret
)

const (
	projectAdvice      = "A new item should belong to a project. Without one, agents that pick it up get no project rules, and the item is missing when the board shows one project. Before you create an item, call list_projects and pass the id of the project that the work is for as projectId. If none fits, or more than one could, ask the user. Omit projectId only when the user wants no project, or when there are no projects. Use `set_item_project` to correct it later."
	listProjectsAdvice = "Before create_item, call this to find the project id and pass it as projectId, asking the user if no project fits or more than one could, and omitting projectId only when the user wants no project or there are no projects."
	oldProjectAdvice   = "Omit projectId rather than guess"
	leftOutNote        = "This example leaves projectId out on purpose."
	projectExampleNote = "Call list_projects first to find the project id."
	stationExampleNote = "Omit stationId to leave the item in the Inbox. A station that is not a station of any line is invalid_request. Calling this again creates another item."
	projectIDFieldDoc  = "Project id from list_projects. Set it unless the user wants no project."
)

func signedInUser() User {
	return User{ID: userID, Email: "ada@example.com", DisplayName: "Ada Lovelace"}
}

func publishedJSON(t *testing.T, tool *mcp.Tool) string {
	t.Helper()
	raw, err := json.Marshal(tool)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func exampleBlock(t *testing.T, description, title string) string {
	t.Helper()
	marker := "\n" + title + ":\n"
	_, rest, ok := strings.Cut(description, marker)
	if !ok {
		t.Fatalf("missing example %q in %q", title, description)
	}
	for _, other := range []string{"\nAdd an item to the Inbox:", "\nStart an item at a station:", "\nAdd an item to a project:"} {
		if other == "\n"+title+":" {
			continue
		}
		if i := strings.Index(rest, other); i >= 0 {
			rest = rest[:i]
		}
	}
	return rest
}

// TestMCP_PROJADV_01 covers the project advice in the published create_item description.
func TestMCP_PROJADV_01(t *testing.T) {
	desc := publishedTool(t, "create_item").Description
	if strings.Count(desc, projectAdvice) != 1 {
		t.Fatalf("project advice count %d in %q", strings.Count(desc, projectAdvice), desc)
	}
	if !strings.Contains(desc, "\n\n"+projectAdvice+"\n\n") {
		t.Fatalf("project advice is not a separate paragraph: %q", desc)
	}
	if strings.Contains(desc, "Call list_projects first to find the project id. Pass that id as projectId.") {
		t.Fatalf("baseline project paragraph remains: %q", desc)
	}
	if strings.Count(desc, "Use `set_item_project` to correct it later.") != 1 {
		t.Fatalf("closing sentence count %d", strings.Count(desc, "Use `set_item_project` to correct it later."))
	}
	if strings.Contains(desc, "No tool can set it later.") {
		t.Fatalf("old closing sentence remains: %q", desc)
	}
	if !strings.HasSuffix(projectAdvice, "Use `set_item_project` to correct it later.") {
		t.Fatal(projectAdvice)
	}
}

// TestMCP_PROJADV_02 covers the published projectId field description.
func TestMCP_PROJADV_02(t *testing.T) {
	tool := publishedTool(t, "create_item")
	schema := inputSchema(t, tool)
	props, _ := schema["properties"].(map[string]any)
	project, _ := props["projectId"].(map[string]any)
	if project["description"] != projectIDFieldDoc {
		t.Fatalf("projectId description %#v", project["description"])
	}
	required, _ := schema["required"].([]any)
	if len(required) != 1 || required[0] != "title" {
		t.Fatalf("required %#v", required)
	}
	for _, name := range required {
		if name == "projectId" {
			t.Fatal("projectId is required")
		}
	}
}

// TestMCP_PROJADV_03 covers the list_projects advice sentence.
func TestMCP_PROJADV_03(t *testing.T) {
	desc := publishedTool(t, "list_projects").Description
	if strings.Count(desc, listProjectsAdvice) != 1 {
		t.Fatalf("list_projects advice count %d in %q", strings.Count(desc, listProjectsAdvice), desc)
	}
	if strings.Contains(desc, oldProjectAdvice) {
		t.Fatalf("old advice remains: %q", desc)
	}
	if strings.Contains(desc, "Call this before create_item when the item should belong to a project.") {
		t.Fatalf("baseline paragraph remains: %q", desc)
	}
}

// TestMCP_PROJADV_04 covers notes on examples that leave projectId out.
func TestMCP_PROJADV_04(t *testing.T) {
	desc := publishedTool(t, "create_item").Description
	inbox := exampleBlock(t, desc, "Add an item to the Inbox")
	if !strings.Contains(inbox, `{"title":"Add search","description":"Search items by title.","source":"https://example.com/notes/search"}`) {
		t.Fatalf("inbox input changed: %q", inbox)
	}
	if !strings.Contains(inbox, leftOutNote) {
		t.Fatalf("inbox note missing: %q", inbox)
	}
	station := exampleBlock(t, desc, "Start an item at a station")
	if !strings.Contains(station, `{"title":"Spec for search","stationId":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"}`) {
		t.Fatalf("station input changed: %q", station)
	}
	wantStation := leftOutNote + " " + stationExampleNote
	if !strings.Contains(station, wantStation) {
		t.Fatalf("station note %q", station)
	}
}

// TestMCP_PROJADV_05 covers removal of the old advice from every published tool.
func TestMCP_PROJADV_05(t *testing.T) {
	tools := publishedTools(t)
	for name, tool := range tools {
		raw := publishedJSON(t, tool)
		if strings.Contains(raw, oldProjectAdvice) {
			t.Fatalf("%s still publishes the old advice", name)
		}
	}
	desc := tools["create_item"].Description
	project := exampleBlock(t, desc, "Add an item to a project")
	if !strings.Contains(project, `{"title":"Pan the map","projectId":"7a31aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"}`) {
		t.Fatalf("project example input changed: %q", project)
	}
	if !strings.Contains(project, projectExampleNote) {
		t.Fatalf("project example note %q", project)
	}
	if strings.Contains(project, oldProjectAdvice) {
		t.Fatalf("project example still has old advice: %q", project)
	}
}

func fixtureWithPublishedLength(t *testing.T, name string, n int) Tool {
	t.Helper()
	d := echoDef()
	d.name = name
	tool := d.tool()
	tool.description = "X"
	def, err := tool.definition()
	if err != nil {
		t.Fatal(err)
	}
	overhead := utf8.RuneCountInString(def.Description) - 1
	if n < overhead {
		t.Fatalf("published length %d shorter than examples overhead %d", n, overhead)
	}
	tool.description = strings.Repeat("x", n-overhead)
	def, err = tool.definition()
	if err != nil {
		t.Fatal(err)
	}
	if got := utf8.RuneCountInString(def.Description); got != n {
		t.Fatalf("%s published length %d, want %d", name, got, n)
	}
	return tool
}

// TestMCP_PROJADV_06 covers the documentation length check.
func TestMCP_PROJADV_06(t *testing.T) {
	desc := publishedTool(t, "create_item").Description
	if n := utf8.RuneCountInString(desc); n != 2201 {
		t.Fatalf("create_item description is %d characters, want 2201", n)
	}
	if err := conformance(all(Deps{}), os.DirFS(".")); err != nil {
		t.Fatal(err)
	}

	accept := fixtureWithPublishedLength(t, "create_item", 2500)
	if err := conformance([]Tool{accept}, files(accept)); err != nil {
		t.Fatalf("2500 characters: %v", err)
	}

	reject := fixtureWithPublishedLength(t, "create_item", 2501)
	err := conformance([]Tool{reject}, files(reject))
	if err == nil || !strings.Contains(err.Error(), "create_item") || !strings.Contains(err.Error(), "2500") {
		t.Fatalf("2501 characters: %v", err)
	}

	other := fixtureWithPublishedLength(t, "echo_text", 2001)
	err = conformance([]Tool{other}, files(other))
	if err == nil || !strings.Contains(err.Error(), "echo_text") || !strings.Contains(err.Error(), "2000") {
		t.Fatalf("2001 characters: %v", err)
	}

	keep := fixtureWithPublishedLength(t, "echo_text", 2000)
	if err := conformance([]Tool{keep}, files(keep)); err != nil {
		t.Fatalf("2000 characters: %v", err)
	}
}

// TestMCP_PROJADV_07 covers creating an item without a project.
func TestMCP_PROJADV_07(t *testing.T) {
	fake := &fakeBoard{}
	cs := connectBoard(t, fake, signedInUser())
	body := structured(t, callTool(t, cs, "create_item", map[string]any{"title": "Pan the map"}))
	item, _ := body["item"].(map[string]any)
	if item["title"] != "Pan the map" || item["project"] != nil {
		t.Fatalf("%s", mustJSON(body))
	}
	if len(fake.creates) != 1 || fake.creates[0].in.ProjectID != nil {
		t.Fatalf("%+v", fake.creates)
	}

	body = structured(t, callTool(t, cs, "create_item", map[string]any{"title": "Pan the map", "projectId": nil}))
	item, _ = body["item"].(map[string]any)
	if item["project"] != nil {
		t.Fatalf("null projectId %s", mustJSON(body))
	}
	if len(fake.creates) != 2 || fake.creates[1].in.ProjectID != nil {
		t.Fatalf("%+v", fake.creates)
	}

	callTool(t, cs, "create_item", map[string]any{"title": "Pan the map"})
	if len(fake.creates) != 3 {
		t.Fatalf("repeat created %d", len(fake.creates))
	}
}

// TestMCP_PROJADV_08 covers creating an item in a stored project.
func TestMCP_PROJADV_08(t *testing.T) {
	fake := &fakeBoard{projects: []board.Project{{ID: projectGoblinery, Name: "Goblinery"}}}
	cs := connectBoard(t, fake, signedInUser())
	body := structured(t, callTool(t, cs, "create_item", map[string]any{"title": "Pan the map", "projectId": projectGoblinery}))
	item, _ := body["item"].(map[string]any)
	project, _ := item["project"].(map[string]any)
	if item["title"] != "Pan the map" || project["id"] != projectGoblinery || project["name"] != "Goblinery" {
		t.Fatalf("%s", mustJSON(body))
	}
	if len(fake.creates) != 1 || fake.creates[0].in.ProjectID == nil || *fake.creates[0].in.ProjectID != projectGoblinery {
		t.Fatalf("%+v", fake.creates)
	}
	callTool(t, cs, "create_item", map[string]any{"title": "Pan the map", "projectId": projectGoblinery})
	if len(fake.creates) != 2 {
		t.Fatalf("repeat created %d", len(fake.creates))
	}
}

// TestMCP_PROJADV_09 covers baseline errors and unsigned callers.
func TestMCP_PROJADV_09(t *testing.T) {
	user := signedInUser()
	fake := &fakeBoard{projects: []board.Project{{ID: projectGoblinery, Name: "Goblinery"}}}
	cs := connectBoard(t, fake, user)

	assertToolText(t, callToolOK(t, cs, "create_item", map[string]any{"title": "Pan the map", "projectId": "abc"}), "invalid_request: projectId must name a stored project")
	if len(fake.creates) != 0 {
		t.Fatalf("malformed projectId created %+v", fake.creates)
	}
	for _, id := range []string{"", "bad", unknownProject} {
		assertToolText(t, callToolOK(t, cs, "create_item", map[string]any{"title": "Pan the map", "projectId": id}), "invalid_request: projectId must name a stored project")
	}
	if len(fake.creates) != 1 || fake.creates[0].in.ProjectID == nil || *fake.creates[0].in.ProjectID != unknownProject {
		t.Fatalf("unknown project calls %+v", fake.creates)
	}

	assertToolText(t, callToolOK(t, cs, "create_item", map[string]any{"title": " "}), "invalid_request: title is required")
	assertToolText(t, callToolOK(t, cs, "create_item", map[string]any{"title": strings.Repeat("a", 201)}), "invalid_request: title must be at most 200 characters")
	before := len(fake.creates)
	fake.err = &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "stationId must be a station on the line"}
	assertToolText(t, callToolOK(t, cs, "create_item", map[string]any{"title": "A", "stationId": unknownStation}), "invalid_request: stationId must be a station on the line")
	fake.err = &board.APIError{Status: http.StatusInternalServerError, Code: "internal", Message: "board request failed"}
	assertToolText(t, callToolOK(t, cs, "create_item", map[string]any{"title": "A"}), "unavailable: board request failed")
	if len(fake.creates) != before+2 {
		t.Fatalf("board calls %d", len(fake.creates))
	}

	cs = connectBoard(t, nil, user)
	assertToolText(t, callToolOK(t, cs, "create_item", map[string]any{"title": "A"}), "unavailable: board is not configured")
	assertToolText(t, callToolOK(t, cs, "list_projects", map[string]any{}), "unavailable: board is not configured")

	fake.err = nil
	cs = connectBoard(t, fake, User{})
	beforeCreates, beforeLists := len(fake.creates), fake.projectGets
	assertToolText(t, callToolOK(t, cs, "create_item", map[string]any{"title": "Pan the map"}), "unavailable: no signed-in user")
	assertToolText(t, callToolOK(t, cs, "list_projects", map[string]any{}), "unavailable: no signed-in user")
	if len(fake.creates) != beforeCreates || fake.projectGets != beforeLists {
		t.Fatalf("unsigned calls creates %d lists %d", len(fake.creates), fake.projectGets)
	}

	down := &fakeBoard{err: errors.New("connection refused")}
	cs = connectBoard(t, down, user)
	assertToolText(t, callToolOK(t, cs, "list_projects", map[string]any{}), "unavailable: connection refused")
}

// TestMCP_PROJADV_10 covers unchanged published contracts and later main text.
func TestMCP_PROJADV_10(t *testing.T) {
	tools := publishedTools(t)
	create := tools["create_item"]
	if create == nil {
		t.Fatal("create_item missing")
	}
	if !strings.Contains(create.Description, "Add an item to the Inbox, or start it at a station of any line.") {
		t.Fatalf("station line text missing: %q", create.Description)
	}
	if !strings.Contains(create.Description, "The station may be a station of any line.") {
		t.Fatalf("station paragraph missing: %q", create.Description)
	}
	schema := inputSchema(t, create)
	props, _ := schema["properties"].(map[string]any)
	for _, name := range []string{"title", "description", "source", "stationId", "projectId"} {
		if props[name] == nil {
			t.Fatalf("missing input %s", name)
		}
	}
	required, _ := schema["required"].([]any)
	if len(required) != 1 || required[0] != "title" {
		t.Fatalf("required %#v", required)
	}
	if a := create.Annotations; a == nil || a.ReadOnlyHint || a.DestructiveHint == nil || *a.DestructiveHint || a.IdempotentHint || a.OpenWorldHint == nil || *a.OpenWorldHint {
		t.Fatalf("create_item annotations %+v", create.Annotations)
	}
	list := tools["list_projects"]
	if a := list.Annotations; a == nil || !a.ReadOnlyHint || a.DestructiveHint == nil || *a.DestructiveHint || !a.IdempotentHint || a.OpenWorldHint == nil || *a.OpenWorldHint {
		t.Fatalf("list_projects annotations %+v", list.Annotations)
	}
	if tools["list_lines"] == nil || strings.TrimSpace(tools["list_lines"].Description) == "" {
		t.Fatal("list_lines from later main is missing")
	}

	fake := &fakeBoard{projects: []board.Project{
		{ID: projectGoblinery, Name: "Goblinery"},
	}}
	cs := connectBoard(t, fake, signedInUser())
	empty := structured(t, callTool(t, connectBoard(t, &fakeBoard{}, signedInUser()), "list_projects", map[string]any{}))
	projects, ok := empty["projects"].([]any)
	if !ok || len(projects) != 0 {
		t.Fatalf("%s", mustJSON(empty))
	}
	listed := structured(t, callTool(t, cs, "list_projects", map[string]any{}))
	projects, _ = listed["projects"].([]any)
	if len(projects) != 1 || projects[0].(map[string]any)["name"] != "Goblinery" {
		t.Fatalf("%s", mustJSON(listed))
	}

	sessions := make([]*mcp.ClientSession, 4)
	for i := range sessions {
		sessions[i] = connectBoard(t, &fakeBoard{}, signedInUser())
	}
	var wg sync.WaitGroup
	got := make([]string, len(sessions))
	errs := make([]error, len(sessions))
	for i, session := range sessions {
		wg.Add(1)
		go func(i int, session *mcp.ClientSession) {
			defer wg.Done()
			res, err := session.ListTools(context.Background(), nil)
			if err != nil {
				errs[i] = err
				return
			}
			var b strings.Builder
			for _, tool := range res.Tools {
				if tool.Name == "create_item" || tool.Name == "list_projects" {
					b.WriteString(tool.Name)
					b.WriteByte('\n')
					b.WriteString(tool.Description)
					b.WriteByte('\n')
					raw, err := json.Marshal(tool.InputSchema)
					if err != nil {
						errs[i] = err
						return
					}
					b.Write(raw)
				}
			}
			got[i] = b.String()
		}(i, session)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("caller %d: %v", i, err)
		}
	}
	for i := 1; i < len(got); i++ {
		if got[i] != got[0] {
			t.Fatalf("caller %d published different texts", i)
		}
	}
}
