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

func TestGetItemProjectRules(t *testing.T) {
	user := User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"}
	station := stationID
	project := &board.ProjectRef{ID: projectGoblinery, Name: "Goblinery"}
	itemID := "c1d2aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"

	t.Run("project with rules", func(t *testing.T) {
		fake := projectItemBoard(itemID, station, "in_progress", project, "Keep maps printable.")
		cs := connectBoard(t, fake, user)
		body := structured(t, callTool(t, cs, "get_item", map[string]any{"itemId": itemID}))
		assertItemProject(t, body, projectGoblinery, "Goblinery")
		if body["rules"] != "Keep maps printable." {
			t.Fatalf("%s", mustJSON(body))
		}
		if len(fake.rulesGets) != 1 || fake.rulesGets[0] != projectGoblinery {
			t.Fatalf("rulesGets %v", fake.rulesGets)
		}
		assertGetItemKeys(t, body)

		long := strings.Repeat("m", 10000)
		fake.projectRules[projectGoblinery] = long
		body = structured(t, callTool(t, cs, "get_item", map[string]any{"itemId": itemID}))
		if body["rules"] != long {
			t.Fatalf("long rules length %d", len(body["rules"].(string)))
		}
	})

	t.Run("project with no rules", func(t *testing.T) {
		fake := projectItemBoard(itemID, station, "in_progress", project, "")
		cs := connectBoard(t, fake, user)
		body := structured(t, callTool(t, cs, "get_item", map[string]any{"itemId": itemID}))
		assertItemProject(t, body, projectGoblinery, "Goblinery")
		if body["rules"] != "" {
			t.Fatalf("%s", mustJSON(body))
		}
		if len(fake.rulesGets) != 1 || fake.rulesGets[0] != projectGoblinery {
			t.Fatalf("rulesGets %v", fake.rulesGets)
		}
	})

	t.Run("item without a project", func(t *testing.T) {
		fake := projectItemBoard(itemID, station, "in_progress", nil, "should not be read")
		cs := connectBoard(t, fake, user)
		body := structured(t, callTool(t, cs, "get_item", map[string]any{"itemId": itemID}))
		item, _ := body["item"].(map[string]any)
		if item["project"] != nil {
			t.Fatalf("%s", mustJSON(body))
		}
		if _, ok := item["project"]; !ok {
			t.Fatalf("missing project %s", mustJSON(body))
		}
		if body["rules"] != "" {
			t.Fatalf("%s", mustJSON(body))
		}
		if len(fake.rulesGets) != 0 {
			t.Fatalf("fetched rules for an item with no project: %v", fake.rulesGets)
		}
		if strings.Join(fake.order, ",") != "item,artifacts,messages" {
			t.Fatalf("order %v", fake.order)
		}
	})
}

func TestGetItemProjectEveryStationAndStatus(t *testing.T) {
	user := User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"}
	project := &board.ProjectRef{ID: projectGoblinery, Name: "Goblinery"}
	station := stationID
	cases := []struct {
		name, id, status string
		stationID        *string
	}{
		{name: "inbox", id: itemInbox, status: "in_progress"},
		{name: "in_progress", id: "c1d2aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1", status: "in_progress", stationID: &station},
		{name: "inspecting", id: "c1d2aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa2", status: "inspecting", stationID: &station},
		{name: "awaiting_review", id: "c1d2aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa3", status: "awaiting_review", stationID: &station},
		{name: "changes_requested", id: "c1d2aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa4", status: "changes_requested", stationID: &station},
		{name: "done", id: "c1d2aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa5", status: "done", stationID: &station},
		{name: "rejected", id: "c1d2aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa6", status: "rejected", stationID: &station},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := projectItemBoard(tc.id, "", tc.status, project, "Keep maps printable.")
			item := fake.items[tc.id]
			item.StationID = tc.stationID
			fake.items[tc.id] = item
			cs := connectBoard(t, fake, user)
			body := structured(t, callTool(t, cs, "get_item", map[string]any{"itemId": tc.id}))
			assertItemProject(t, body, projectGoblinery, "Goblinery")
			if body["rules"] != "Keep maps printable." {
				t.Fatalf("%s", mustJSON(body))
			}
			got, _ := body["item"].(map[string]any)
			if got["status"] != tc.status {
				t.Fatalf("%s", mustJSON(body))
			}
			if tc.stationID == nil && got["stationId"] != nil {
				t.Fatalf("%s", mustJSON(body))
			}
		})
	}
}

func TestGetItemRulesUnavailable(t *testing.T) {
	user := User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"}
	project := &board.ProjectRef{ID: projectGoblinery, Name: "Goblinery"}
	itemID := "c1d2aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	cases := []struct {
		name string
		err  error
		want string
	}{
		{name: "503", err: &board.APIError{Status: http.StatusServiceUnavailable, Code: "unavailable", Message: "board request failed"}, want: "unavailable: board request failed"},
		{name: "network", err: errors.New("connection refused"), want: "unavailable: connection refused"},
		{name: "timeout", err: context.DeadlineExceeded, want: "unavailable: board request timed out"},
		{name: "not found rules", err: &board.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "project not found"}, want: "unavailable: project not found"},
		{name: "bad request", err: &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "invalid request"}, want: "unavailable: invalid request"},
		{name: "decode", err: errors.New("decode board response: bad json"), want: "unavailable: decode board response: bad json"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := projectItemBoard(itemID, stationID, "in_progress", project, "Keep maps printable.")
			fake.err = tc.err
			fake.errOn = "rules"
			cs := connectBoard(t, fake, user)
			res := callToolOK(t, cs, "get_item", map[string]any{"itemId": itemID})
			assertToolText(t, res, tc.want)
			if res.StructuredContent != nil {
				raw, _ := json.Marshal(res.StructuredContent)
				if strings.Contains(string(raw), `"item"`) || strings.Contains(string(raw), `"rules"`) {
					t.Fatalf("partial payload %s", raw)
				}
			}
			if strings.Join(fake.order, ",") != "item,rules" {
				t.Fatalf("order %v", fake.order)
			}
		})
	}
}

func TestGetItemDescriptionAndSchema(t *testing.T) {
	cs := connectBoard(t, &fakeBoard{}, User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"})
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var tool *mcp.Tool
	for _, listed := range res.Tools {
		if listed.Name == "get_item" {
			tool = listed
			break
		}
	}
	if tool == nil {
		t.Fatal("get_item missing")
	}
	desc := tool.Description
	for _, want := range []string{
		"Follow the returned project rules alongside the station's guidelines.",
		"Where the two differ, the project's rules win.",
	} {
		if !strings.Contains(desc, want) {
			t.Fatalf("description missing %q: %s", want, desc)
		}
	}
	raw, err := json.Marshal(tool.OutputSchema)
	if err != nil {
		t.Fatal(err)
	}
	var schema map[string]any
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	props, _ := schema["properties"].(map[string]any)
	if _, ok := props["rules"]; !ok {
		t.Fatalf("schema missing rules: %s", raw)
	}
	item, _ := props["item"].(map[string]any)
	itemProps, _ := item["properties"].(map[string]any)
	if _, ok := itemProps["project"]; !ok {
		t.Fatalf("schema missing item.project: %s", raw)
	}
	required, _ := schema["required"].([]any)
	if len(required) != 4 || required[0] != "item" || required[1] != "rules" || required[2] != "artifacts" || required[3] != "messages" {
		t.Fatalf("required %v", required)
	}
	itemRequired, _ := item["required"].([]any)
	if len(itemRequired) == 0 || itemRequired[len(itemRequired)-1] != "project" {
		t.Fatalf("item required %v", itemRequired)
	}
	wantItem := []string{"id", "title", "description", "source", "createdBy", "createdAt", "stationId", "status", "statusChangedAt", "claim", "project"}
	if len(itemRequired) != len(wantItem) {
		t.Fatalf("item required %v", itemRequired)
	}
	for i, name := range wantItem {
		if itemRequired[i] != name {
			t.Fatalf("item required %v", itemRequired)
		}
	}
	inRaw, err := json.Marshal(tool.InputSchema)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(inRaw), `"itemId"`) {
		t.Fatalf("input %s", inRaw)
	}
}

func TestGetItemPreservedErrorsAndShape(t *testing.T) {
	user := User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"}
	cs := connectBoard(t, &fakeBoard{}, user)
	assertToolText(t, callToolOK(t, cs, "get_item", map[string]any{"itemId": " "}), "invalid_request: itemId is required")
	assertToolText(t, callToolOK(t, cs, "get_item", map[string]any{"itemId": "55555555-5555-4555-8555-555555555555"}), "not_found: item not found")

	station := stationID
	note := "keep"
	fake := &fakeBoard{items: map[string]board.Item{
		itemAtStation: {
			ID: itemAtStation, Title: "Rate limit", CreatedBy: "Ada", CreatedAt: when,
			StationID: &station, Status: "in_progress", StatusChangedAt: when,
		},
	}, artifacts: map[string][]board.ArtifactSummary{
		itemAtStation: {
			{Version: 2, StationID: unknownStation, Type: "text", Status: "current", CreatedBy: "Ada", CreatedAt: "2026-12-13T12:02:00Z"},
			{Version: 1, StationID: stationID, Type: "text", Status: "superseded", Note: &note, CreatedBy: "Grace", CreatedAt: when},
		},
	}, messages: map[string][]board.Message{
		itemAtStation: {{
			ID: "66666666-6666-4666-8666-666666666666", StationID: &station, Kind: "comment", Role: "human",
			Author: "Ada", Body: "hello", CreatedAt: when,
		}},
	}}
	cs = connectBoard(t, fake, user)
	res := callTool(t, cs, "get_item", map[string]any{"itemId": itemAtStation})
	body := structured(t, res)
	arts, _ := body["artifacts"].([]any)
	msgs, _ := body["messages"].([]any)
	if len(arts) != 2 || arts[0].(map[string]any)["version"] != float64(2) || arts[1].(map[string]any)["note"] != "keep" {
		t.Fatalf("%s", mustJSON(body))
	}
	if _, ok := arts[0].(map[string]any)["content"]; ok {
		t.Fatalf("artifact content leaked %s", mustJSON(body))
	}
	if len(msgs) != 1 || msgs[0].(map[string]any)["body"] != "hello" {
		t.Fatalf("%s", mustJSON(body))
	}
	item, _ := body["item"].(map[string]any)
	for _, field := range []string{"id", "title", "description", "source", "createdBy", "createdAt", "stationId", "status", "statusChangedAt", "claim", "project"} {
		if _, ok := item[field]; !ok {
			t.Fatalf("missing %s in %s", field, mustJSON(body))
		}
	}
	assertGetItemKeys(t, body)

	listed, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range listed.Tools {
		if tool.Name == "review_item" {
			raw, _ := json.Marshal(tool.OutputSchema)
			if strings.Contains(string(raw), `"project"`) {
				t.Fatalf("review_item gained project: %s", raw)
			}
		}
		if tool.Name == "list_work" && !strings.Contains(tool.Description, "Where the two differ, the project's rules win.") {
			t.Fatalf("list_work description changed: %s", tool.Description)
		}
	}
}

func projectItemBoard(itemID, station, status string, project *board.ProjectRef, rules string) *fakeBoard {
	item := board.Item{
		ID: itemID, Title: "Pan the map", CreatedBy: "Ada", CreatedAt: when,
		Status: status, StatusChangedAt: when,
	}
	if station != "" {
		item.StationID = &station
	}
	fake := &fakeBoard{
		items:        map[string]board.Item{itemID: item},
		itemProjects: map[string]*board.ProjectRef{},
		projectRules: map[string]string{},
		artifacts:    map[string][]board.ArtifactSummary{itemID: {}},
		messages:     map[string][]board.Message{itemID: {}},
	}
	if project != nil {
		fake.itemProjects[itemID] = project
		fake.projectRules[project.ID] = rules
	}
	return fake
}

func assertItemProject(t *testing.T, body map[string]any, id, name string) {
	t.Helper()
	item, _ := body["item"].(map[string]any)
	project, _ := item["project"].(map[string]any)
	if project["id"] != id || project["name"] != name {
		t.Fatalf("%s", mustJSON(body))
	}
}

func assertGetItemKeys(t *testing.T, body map[string]any) {
	t.Helper()
	for _, key := range []string{"item", "rules", "artifacts", "messages"} {
		if _, ok := body[key]; !ok {
			t.Fatalf("missing %s in %s", key, mustJSON(body))
		}
	}
	item, _ := body["item"].(map[string]any)
	for _, field := range []string{"id", "title", "description", "source", "createdBy", "createdAt", "stationId", "status", "statusChangedAt", "claim", "project"} {
		if _, ok := item[field]; !ok {
			t.Fatalf("missing %s in %s", field, mustJSON(body))
		}
	}
}
