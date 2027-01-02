package tools

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Izmno/assemble/services/mcp/internal/board" // pragma: allowlist secret
)

const moveItemID = "c1d2aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"

func moveBoard(project *board.ProjectRef) *fakeBoard {
	desc := "D"
	station := stationID
	item := board.Item{
		ID: moveItemID, Title: "Pan the map", Description: &desc, CreatedBy: "Ada", CreatedAt: when,
		StationID: &station, Status: "in_progress", StatusChangedAt: when,
	}
	fake := &fakeBoard{
		items:         map[string]board.Item{moveItemID: item},
		itemProjects:  map[string]*board.ProjectRef{},
		itemRevisions: map[string]int{moveItemID: 1},
		projectRules:  map[string]string{},
		artifacts:     map[string][]board.ArtifactSummary{moveItemID: {}},
		messages:      map[string][]board.Message{moveItemID: {}},
		projects: []board.Project{
			{ID: projectGoblinery, Name: "Goblinery"},
			{ID: projectOther, Name: "Other"},
		},
	}
	if project != nil {
		fake.itemProjects[moveItemID] = project
		fake.projectRules[project.ID] = "Keep maps printable."
	}
	return fake
}

func moveAnswer(t *testing.T, res *mcp.CallToolResult) map[string]any {
	t.Helper()
	body := structured(t, res)
	item, _ := body["item"].(map[string]any)
	if item == nil {
		t.Fatalf("%s", mustJSON(body))
	}
	return item
}

func projectNamed(t *testing.T, value any, id, name string) {
	t.Helper()
	project, _ := value.(map[string]any)
	if project["id"] != id || project["name"] != name {
		t.Fatalf("project %#v, want %s %s", value, id, name)
	}
}

// TestMCP_MOVE_01 covers moving an item to a stored project.
func TestMCP_MOVE_01(t *testing.T) {
	fake := moveBoard(nil)
	cs := connectBoard(t, fake, signedInUser())
	item := moveAnswer(t, callTool(t, cs, "set_item_project", map[string]any{"itemId": moveItemID, "projectId": projectGoblinery}))
	if item["id"] != moveItemID || item["title"] != "Pan the map" || item["previousProject"] != nil {
		t.Fatalf("%s", mustJSON(item))
	}
	projectNamed(t, item["project"], projectGoblinery, "Goblinery")
	if len(fake.itemPatches) != 1 || fake.itemPatches[0].in.UserID != userID || fake.itemPatches[0].in.Revision != 1 || fake.itemPatches[0].in.ProjectID == nil || *fake.itemPatches[0].in.ProjectID != projectGoblinery {
		t.Fatalf("%+v", fake.itemPatches)
	}

	fake = moveBoard(&board.ProjectRef{ID: projectOther, Name: "Other"})
	cs = connectBoard(t, fake, signedInUser())
	item = moveAnswer(t, callTool(t, cs, "set_item_project", map[string]any{"itemId": moveItemID, "projectId": projectGoblinery}))
	projectNamed(t, item["project"], projectGoblinery, "Goblinery")
	projectNamed(t, item["previousProject"], projectOther, "Other")

	fake = moveBoard(&board.ProjectRef{ID: projectOther, Name: "Other"})
	fake.beforePatch = func() {
		fake.itemProjects[moveItemID] = &board.ProjectRef{ID: projectGoblinery, Name: "Goblinery"}
	}
	cs = connectBoard(t, fake, signedInUser())
	item = moveAnswer(t, callTool(t, cs, "set_item_project", map[string]any{"itemId": moveItemID, "projectId": projectOther}))
	projectNamed(t, item["project"], projectOther, "Other")
	projectNamed(t, item["previousProject"], projectOther, "Other")
}

// TestMCP_MOVE_02 covers taking an item out of its project.
func TestMCP_MOVE_02(t *testing.T) {
	fake := moveBoard(&board.ProjectRef{ID: projectGoblinery, Name: "Goblinery"})
	cs := connectBoard(t, fake, signedInUser())
	item := moveAnswer(t, callTool(t, cs, "set_item_project", map[string]any{"itemId": moveItemID, "projectId": nil}))
	if item["project"] != nil {
		t.Fatalf("%s", mustJSON(item))
	}
	projectNamed(t, item["previousProject"], projectGoblinery, "Goblinery")
	if fake.itemProjects[moveItemID] != nil {
		t.Fatalf("project stayed %+v", fake.itemProjects[moveItemID])
	}
	if len(fake.itemPatches) != 1 || fake.itemPatches[0].in.ProjectID != nil {
		t.Fatalf("%+v", fake.itemPatches)
	}
}

// TestMCP_MOVE_03 covers a missing projectId.
func TestMCP_MOVE_03(t *testing.T) {
	fake := moveBoard(&board.ProjectRef{ID: projectGoblinery, Name: "Goblinery"})
	cs := connectBoard(t, fake, signedInUser())
	assertToolText(t, callToolOK(t, cs, "set_item_project", map[string]any{"itemId": moveItemID}), "invalid_request: projectId is required; null means no project")
	if fake.itemProjects[moveItemID] == nil || fake.itemProjects[moveItemID].Name != "Goblinery" || len(fake.itemPatches) != 0 || fake.itemEditGets != 0 {
		t.Fatalf("changed %+v patches %+v gets %d", fake.itemProjects[moveItemID], fake.itemPatches, fake.itemEditGets)
	}
}

// TestMCP_MOVE_04 covers malformed arguments.
func TestMCP_MOVE_04(t *testing.T) {
	fake := moveBoard(&board.ProjectRef{ID: projectGoblinery, Name: "Goblinery"})
	cs := connectBoard(t, fake, signedInUser())
	for _, args := range []any{
		[]any{},
		"nope",
		nil,
		map[string]any{"itemId": moveItemID, "projectId": 7},
		map[string]any{"itemId": moveItemID, "projectId": true},
		map[string]any{"projectId": projectGoblinery},
		map[string]any{"itemId": 1, "projectId": projectGoblinery},
		map[string]any{"itemId": moveItemID, "projectId": projectGoblinery, "title": "Nope"},
	} {
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "set_item_project", Arguments: args})
		if err != nil || res == nil || !res.IsError || !strings.HasPrefix(toolText(res), "invalid_request") {
			t.Fatalf("%v %+v %v", args, res, err)
		}
	}
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "set_item_project", Arguments: json.RawMessage(`null`)})
	if err != nil || res == nil || !res.IsError || !strings.HasPrefix(toolText(res), "invalid_request") {
		t.Fatalf("null args %+v %v", res, err)
	}
	if fake.itemProjects[moveItemID] == nil || fake.itemProjects[moveItemID].Name != "Goblinery" || len(fake.itemPatches) != 0 {
		t.Fatalf("changed %+v patches %+v", fake.itemProjects[moveItemID], fake.itemPatches)
	}
}

// TestMCP_MOVE_05 covers an unknown project or item.
func TestMCP_MOVE_05(t *testing.T) {
	fake := moveBoard(nil)
	cs := connectBoard(t, fake, signedInUser())
	for _, id := range []string{"", "abc"} {
		assertToolText(t, callToolOK(t, cs, "set_item_project", map[string]any{"itemId": moveItemID, "projectId": id}), "invalid_request: projectId must name a stored project")
	}
	if fake.itemProjects[moveItemID] != nil || len(fake.itemPatches) != 0 {
		t.Fatalf("malformed project changed %+v", fake.itemPatches)
	}
	assertToolText(t, callToolOK(t, cs, "set_item_project", map[string]any{"itemId": moveItemID, "projectId": "00000000-0000-4000-8000-000000000000"}), "invalid_request: projectId must name a stored project")
	if fake.itemProjects[moveItemID] != nil {
		t.Fatalf("unknown project stored %+v", fake.itemProjects[moveItemID])
	}
	for _, id := range []string{"55555555-5555-4555-8555-555555555555", "not-a-uuid", ""} {
		assertToolText(t, callToolOK(t, cs, "set_item_project", map[string]any{"itemId": id, "projectId": projectGoblinery}), "not_found: item not found")
	}
	fake.err = &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "item number must be a positive integer without leading zeros"}
	fake.errOn = "itemEdit"
	assertToolText(t, callToolOK(t, cs, "set_item_project", map[string]any{"itemId": "0", "projectId": projectGoblinery}), "not_found: item number must be a positive integer without leading zeros")
}

// TestMCP_MOVE_06 covers that title, description, source, station, and status stay.
func TestMCP_MOVE_06(t *testing.T) {
	fake := moveBoard(nil)
	cs := connectBoard(t, fake, signedInUser())
	callTool(t, cs, "set_item_project", map[string]any{"itemId": moveItemID, "projectId": projectGoblinery})
	body := structured(t, callTool(t, cs, "get_item", map[string]any{"itemId": moveItemID}))
	item, _ := body["item"].(map[string]any)
	if item["title"] != "Pan the map" || item["description"] != "D" || item["status"] != "in_progress" || item["stationId"] != stationID {
		t.Fatalf("%s", mustJSON(body))
	}
	if item["source"] != nil {
		t.Fatalf("source changed %s", mustJSON(body))
	}

	inbox := board.Item{
		ID: itemInbox, Title: "Inbox item", Description: strPtr("D"), CreatedBy: "Ada", CreatedAt: when,
		Status: "in_progress", StatusChangedAt: when,
	}
	fake = moveBoard(nil)
	fake.items[itemInbox] = inbox
	fake.itemProjects[itemInbox] = nil
	fake.itemRevisions[itemInbox] = 1
	fake.artifacts[itemInbox] = []board.ArtifactSummary{}
	fake.messages[itemInbox] = []board.Message{}
	cs = connectBoard(t, fake, signedInUser())
	callTool(t, cs, "set_item_project", map[string]any{"itemId": itemInbox, "projectId": projectGoblinery})
	body = structured(t, callTool(t, cs, "get_item", map[string]any{"itemId": itemInbox}))
	item, _ = body["item"].(map[string]any)
	if item["stationId"] != nil || item["status"] != "in_progress" || item["description"] != "D" {
		t.Fatalf("inbox %s", mustJSON(body))
	}
}

// TestMCP_MOVE_07 covers setting the project the item already has.
func TestMCP_MOVE_07(t *testing.T) {
	fake := moveBoard(&board.ProjectRef{ID: projectGoblinery, Name: "Goblinery"})
	cs := connectBoard(t, fake, signedInUser())
	item := moveAnswer(t, callTool(t, cs, "set_item_project", map[string]any{"itemId": moveItemID, "projectId": projectGoblinery}))
	projectNamed(t, item["project"], projectGoblinery, "Goblinery")
	projectNamed(t, item["previousProject"], projectGoblinery, "Goblinery")

	fake = moveBoard(nil)
	cs = connectBoard(t, fake, signedInUser())
	item = moveAnswer(t, callTool(t, cs, "set_item_project", map[string]any{"itemId": moveItemID, "projectId": nil}))
	if item["project"] != nil || item["previousProject"] != nil {
		t.Fatalf("%s", mustJSON(item))
	}
}

// TestMCP_MOVE_08 covers one retry after a concurrent text edit, then stale_revision.
func TestMCP_MOVE_08(t *testing.T) {
	fake := moveBoard(nil)
	bumps := 0
	fake.beforePatch = func() {
		if bumps == 0 {
			bumps++
			item := fake.items[moveItemID]
			item.Title = "Pan the map again"
			fake.items[moveItemID] = item
			fake.itemRevisions[moveItemID] = 2
		}
	}
	cs := connectBoard(t, fake, signedInUser())
	item := moveAnswer(t, callTool(t, cs, "set_item_project", map[string]any{"itemId": moveItemID, "projectId": projectGoblinery}))
	if item["title"] != "Pan the map again" {
		t.Fatalf("%s", mustJSON(item))
	}
	projectNamed(t, item["project"], projectGoblinery, "Goblinery")
	if fake.itemEditGets != 2 || len(fake.itemPatches) != 2 || fake.itemPatches[1].in.Revision != 2 {
		t.Fatalf("gets %d patches %+v", fake.itemEditGets, fake.itemPatches)
	}

	fake = moveBoard(&board.ProjectRef{ID: projectOther, Name: "Other"})
	fake.beforePatch = func() {
		fake.itemRevisions[moveItemID]++
	}
	cs = connectBoard(t, fake, signedInUser())
	assertToolText(t, callToolOK(t, cs, "set_item_project", map[string]any{"itemId": moveItemID, "projectId": projectGoblinery}), "stale_revision: item was changed by someone else")
	if fake.itemProjects[moveItemID] == nil || fake.itemProjects[moveItemID].ID != projectOther {
		t.Fatalf("project %+v", fake.itemProjects[moveItemID])
	}
	if fake.itemEditGets != 2 || len(fake.itemPatches) != 2 {
		t.Fatalf("gets %d patches %d", fake.itemEditGets, len(fake.itemPatches))
	}
}

// TestMCP_MOVE_09 covers every signed-in caller and a missing signed-in user.
func TestMCP_MOVE_09(t *testing.T) {
	fake := moveBoard(nil)
	cs := connectBoard(t, fake, User{ID: userID, Email: "pat@example.com", DisplayName: "Pat"})
	item := moveAnswer(t, callTool(t, cs, "set_item_project", map[string]any{"itemId": moveItemID, "projectId": projectGoblinery}))
	projectNamed(t, item["project"], projectGoblinery, "Goblinery")
	if len(fake.itemPatches) != 1 || fake.itemPatches[0].in.UserID != userID {
		t.Fatalf("%+v", fake.itemPatches)
	}

	fake = moveBoard(&board.ProjectRef{ID: projectGoblinery, Name: "Goblinery"})
	cs = connectBoard(t, fake, User{})
	assertToolText(t, callToolOK(t, cs, "set_item_project", map[string]any{"itemId": moveItemID, "projectId": nil}), "unavailable: no signed-in user")
	if fake.itemProjects[moveItemID] == nil || len(fake.itemPatches) != 0 || fake.itemEditGets != 0 {
		t.Fatalf("unsigned changed %+v", fake.itemPatches)
	}
}

// TestMCP_MOVE_10 covers board failures.
func TestMCP_MOVE_10(t *testing.T) {
	user := signedInUser()
	cs := connectBoard(t, nil, user)
	assertToolText(t, callToolOK(t, cs, "set_item_project", map[string]any{"itemId": moveItemID, "projectId": projectGoblinery}), "unavailable: board is not configured")

	fake := moveBoard(nil)
	cs = connectBoard(t, fake, user)
	for _, tc := range []struct {
		err  error
		want string
	}{
		{errors.New("connection refused"), "unavailable: connection refused"},
		{context.DeadlineExceeded, "unavailable: board request timed out"},
		{&board.APIError{Status: http.StatusInternalServerError, Code: "internal", Message: "board request failed"}, "unavailable: board request failed"},
		{&board.APIError{Status: http.StatusServiceUnavailable, Code: "unavailable", Message: "board request failed"}, "unavailable: board request failed"},
	} {
		fake.err = tc.err
		fake.errOn = ""
		assertToolText(t, callToolOK(t, cs, "set_item_project", map[string]any{"itemId": moveItemID, "projectId": projectGoblinery}), tc.want)
	}
}

// TestMCP_MOVE_11 covers the published descriptions.
func TestMCP_MOVE_11(t *testing.T) {
	desc := publishedTool(t, "set_item_project").Description
	for _, want := range []string{
		"An item at a station stays there and finishes on its line.",
		"An item in the Inbox starts on the line of its new project.",
		"Agents get the rules of the new project from then on.",
		"An agent already working on the item has read the old ones.",
		"Check claim in get_item first.",
		"The answer gives the previous project because Assemble keeps no history of an item's project.",
	} {
		if !strings.Contains(desc, want) {
			t.Fatalf("missing %q in %q", want, desc)
		}
	}
	create := publishedTool(t, "create_item").Description
	if !strings.Contains(create, "Use `set_item_project` to correct it later.") {
		t.Fatalf("create_item %q", create)
	}
	if strings.Contains(create, "No tool can set it later") {
		t.Fatalf("old sentence remains: %q", create)
	}
	tool := publishedTool(t, "set_item_project")
	if a := tool.Annotations; a == nil || a.ReadOnlyHint || a.DestructiveHint == nil || !*a.DestructiveHint || !a.IdempotentHint || a.OpenWorldHint == nil || *a.OpenWorldHint {
		t.Fatalf("annotations %+v", tool.Annotations)
	}
}

// TestMCP_MOVE_12 covers that other tools keep their published contracts.
func TestMCP_MOVE_12(t *testing.T) {
	tools := publishedTools(t)
	if tools["set_item_project"] == nil {
		t.Fatal("set_item_project missing")
	}
	create := tools["create_item"]
	if create == nil || !strings.Contains(create.Description, "Use `set_item_project` to correct it later.") {
		t.Fatal("create_item description")
	}
	schema := inputSchema(t, create)
	required, _ := schema["required"].([]any)
	if len(required) != 1 || required[0] != "title" {
		t.Fatalf("create_item required %#v", required)
	}
	get := tools["get_item"]
	if get == nil || !strings.Contains(get.Description, "Read one item together with its artifact summaries") {
		t.Fatal("get_item description changed")
	}
	if tools["list_projects"] == nil || tools["list_lines"] == nil || tools["whoami"] == nil {
		t.Fatal("existing tools missing")
	}
	if a := get.Annotations; a == nil || !a.ReadOnlyHint {
		t.Fatalf("get_item annotations %+v", get.Annotations)
	}
}
