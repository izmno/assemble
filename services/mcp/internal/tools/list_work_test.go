package tools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/Izmno/assemble/services/mcp/internal/board" // pragma: allowlist secret
)

func TestListWorkProject(t *testing.T) {
	p1 := &board.ProjectRef{ID: projectGoblinery, Name: "Goblinery"}
	p2 := &board.ProjectRef{ID: projectOther, Name: "Assemble"}
	one := builderEntry()
	one.Item.ID = itemInbox
	one.Item.Title = "P1"
	one.Item.Project = p1
	dup := builderEntry()
	dup.Item.Title = "P1 again"
	dup.Item.Project = p1
	two := builderEntry()
	two.Item.Title = "P2"
	two.Item.Project = p2
	none := builderEntry()
	none.Item.ID = "55555555-5555-4555-8555-555555555555"
	none.Item.Title = "None"
	inspect := inspectorEntry()
	inspect.Item.Project = p1
	fake := &fakeBoard{
		entries: map[string][]board.WorkEntry{
			"builder":   {one, dup, two, none},
			"inspector": {inspect},
		},
		workRules: map[string]string{
			projectGoblinery: "Keep maps printable.",
			projectOther:     "Ship small.",
		},
	}
	cs := connectBoard(t, fake, User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"})

	body := structured(t, callTool(t, cs, "list_work", map[string]any{"role": "builder"}))
	work, _ := body["work"].([]any)
	projects, _ := body["projects"].([]any)
	if len(work) != 4 || len(projects) != 2 {
		t.Fatalf("%s", mustJSON(body))
	}
	assertWorkProject(t, work[0], projectGoblinery, "Goblinery")
	assertWorkProject(t, work[2], projectOther, "Assemble")
	if work[3].(map[string]any)["item"].(map[string]any)["project"] != nil {
		t.Fatalf("%s", mustJSON(body))
	}
	if projects[0].(map[string]any)["id"] != projectGoblinery || projects[0].(map[string]any)["rules"] != "Keep maps printable." {
		t.Fatalf("%s", mustJSON(body))
	}
	if projects[1].(map[string]any)["id"] != projectOther || projects[1].(map[string]any)["name"] != "Assemble" {
		t.Fatalf("%s", mustJSON(body))
	}
	if fake.work[len(fake.work)-1].projectID != "" {
		t.Fatalf("%+v", fake.work)
	}

	body = structured(t, callTool(t, cs, "list_work", map[string]any{"role": "builder", "projectId": projectGoblinery}))
	work, _ = body["work"].([]any)
	projects, _ = body["projects"].([]any)
	if len(work) != 2 || len(projects) != 1 || projects[0].(map[string]any)["id"] != projectGoblinery || projects[0].(map[string]any)["rules"] != "Keep maps printable." {
		t.Fatalf("%s", mustJSON(body))
	}
	if fake.work[len(fake.work)-1].projectID != projectGoblinery {
		t.Fatalf("%+v", fake.work)
	}

	body = structured(t, callTool(t, cs, "list_work", map[string]any{"role": "builder", "projectId": "none"}))
	work, _ = body["work"].([]any)
	projects, ok := body["projects"].([]any)
	if len(work) != 1 || work[0].(map[string]any)["item"].(map[string]any)["title"] != "None" || !ok || len(projects) != 0 {
		t.Fatalf("%s", mustJSON(body))
	}
	if work[0].(map[string]any)["item"].(map[string]any)["project"] != nil {
		t.Fatalf("%s", mustJSON(body))
	}

	body = structured(t, callTool(t, cs, "list_work", map[string]any{"role": "builder", "projectId": unknownProject}))
	work, wok := body["work"].([]any)
	projects, pok := body["projects"].([]any)
	if !wok || len(work) != 0 || !pok || len(projects) != 0 {
		t.Fatalf("%s", mustJSON(body))
	}

	before := len(fake.work)
	assertToolText(t, callToolOK(t, cs, "list_work", map[string]any{"role": "builder", "projectId": "Goblinery"}), "invalid_request: projectId must be a project id or none")
	if len(fake.work) != before {
		t.Fatalf("board calls %d", len(fake.work))
	}

	body = structured(t, callTool(t, cs, "list_work", map[string]any{"role": "inspector", "projectId": projectGoblinery}))
	work, _ = body["work"].([]any)
	projects, _ = body["projects"].([]any)
	if len(work) != 1 || len(projects) != 1 || projects[0].(map[string]any)["rules"] != "Keep maps printable." {
		t.Fatalf("%s", mustJSON(body))
	}
	assertWorkProject(t, work[0], projectGoblinery, "Goblinery")
	if fake.work[len(fake.work)-1] != (workCall{role: "inspector", userID: userID, projectID: projectGoblinery}) {
		t.Fatalf("%+v", fake.work[len(fake.work)-1])
	}
}

func TestListWorkProjectBoardInvalid(t *testing.T) {
	user := User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"}
	bad := &fakeBoard{err: &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "projectId must be a project id or none"}}
	cs := connectBoard(t, bad, user)
	assertToolText(t, callToolOK(t, cs, "list_work", map[string]any{"role": "builder", "projectId": projectGoblinery}), "invalid_request: projectId must be a project id or none")
}

func TestListWorkProjectDescription(t *testing.T) {
	cs := connectBoard(t, &fakeBoard{}, User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"})
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var desc string
	var hasProjectID bool
	for _, tool := range res.Tools {
		if tool.Name != "list_work" {
			continue
		}
		desc = tool.Description
		in, _ := tool.InputSchema.(map[string]any)
		props, _ := in["properties"].(map[string]any)
		_, hasProjectID = props["projectId"]
		out, _ := tool.OutputSchema.(map[string]any)
		outProps, _ := out["properties"].(map[string]any)
		if _, ok := outProps["projects"]; !ok {
			t.Fatalf("output schema missing projects: %s", mustJSON(out))
		}
	}
	if desc == "" || !hasProjectID {
		t.Fatalf("list_work schema or description missing")
	}
	for _, want := range []string{
		"projectId",
		"item.project",
		"projects",
		"Follow the rules of the item's project alongside the station's instructions. Where the two differ, the project's rules win.",
	} {
		if !strings.Contains(desc, want) {
			t.Fatalf("missing %q in %s", want, desc)
		}
	}
}

func assertWorkProject(t *testing.T, entry any, id, name string) {
	t.Helper()
	item, _ := entry.(map[string]any)["item"].(map[string]any)
	project, _ := item["project"].(map[string]any)
	if project["id"] != id || project["name"] != name {
		t.Fatalf("%v", entry)
	}
}
