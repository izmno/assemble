package tools

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/Izmno/assemble/services/mcp/internal/board" // pragma: allowlist secret
)

const (
	lineMissing = "00000000-0000-4000-8000-000000000000"
	lineProject = "b2c4aaaa-aaaa-4aaa-8aaa-000000000001"
)

func lineBoard(lineID *string) *fakeBoard {
	return &fakeBoard{
		projects: []board.Project{{ID: lineProject, Name: "Groundwork", LineID: lineID}},
		lines:    []string{lineResearch},
	}
}

func lineIDOf(t *testing.T, project map[string]any) any {
	t.Helper()
	if _, ok := project["lineId"]; !ok {
		t.Fatalf("missing lineId in %s", mustJSON(project))
	}
	return project["lineId"]
}

func assertUnknownLine(t *testing.T, text string) {
	t.Helper()
	if !strings.HasPrefix(text, "invalid_request") || !strings.Contains(text, "list_lines") {
		t.Fatalf("%q", text)
	}
}

// TestMCP_PLINE_01 covers creating a project on a stored line.
func TestMCP_PLINE_01(t *testing.T) {
	fake := &fakeBoard{lines: []string{lineResearch}}
	cs := connectBoard(t, fake, projectUser())
	project := projectAnswerOf(t, callTool(t, cs, "create_project", map[string]any{"name": "Groundwork", "lineId": lineResearch}))
	if project["name"] != "Groundwork" || lineIDOf(t, project) != lineResearch {
		t.Fatalf("%s", mustJSON(project))
	}
	if len(fake.projectCreates) != 1 || !fake.projectCreates[0].in.SetLineID || fake.projectCreates[0].in.LineID == nil || *fake.projectCreates[0].in.LineID != lineResearch {
		t.Fatalf("%+v", fake.projectCreates)
	}
	if fake.projects[0].LineID == nil || *fake.projects[0].LineID != lineResearch {
		t.Fatalf("%+v", fake.projects[0])
	}
}

// TestMCP_PLINE_02 covers create without a line and with lineId null.
func TestMCP_PLINE_02(t *testing.T) {
	fake := &fakeBoard{lines: []string{lineResearch}}
	cs := connectBoard(t, fake, projectUser())
	project := projectAnswerOf(t, callTool(t, cs, "create_project", map[string]any{"name": "Groundwork"}))
	if lineIDOf(t, project) != nil {
		t.Fatalf("%s", mustJSON(project))
	}
	if len(fake.projectCreates) != 1 || fake.projectCreates[0].in.SetLineID {
		t.Fatalf("omitted sent line %+v", fake.projectCreates)
	}

	project = projectAnswerOf(t, callTool(t, cs, "create_project", map[string]any{"name": "NullLine", "lineId": nil}))
	if lineIDOf(t, project) != nil {
		t.Fatalf("null %s", mustJSON(project))
	}
	if len(fake.projectCreates) != 2 || !fake.projectCreates[1].in.SetLineID || fake.projectCreates[1].in.LineID != nil {
		t.Fatalf("null not sent %+v", fake.projectCreates)
	}
}

// TestMCP_PLINE_03 covers changing the line with update_project.
func TestMCP_PLINE_03(t *testing.T) {
	fake := lineBoard(nil)
	cs := connectBoard(t, fake, projectUser())
	project := projectAnswerOf(t, callTool(t, cs, "update_project", map[string]any{"projectId": lineProject, "lineId": lineResearch}))
	if project["name"] != "Groundwork" || lineIDOf(t, project) != lineResearch {
		t.Fatalf("%s", mustJSON(project))
	}
	if len(fake.projectUpdates) != 1 || fake.projectUpdates[0].in.Name != nil || fake.projectUpdates[0].in.SetDescription || !fake.projectUpdates[0].in.SetLineID {
		t.Fatalf("%+v", fake.projectUpdates)
	}

	project = projectAnswerOf(t, callTool(t, cs, "update_project", map[string]any{
		"projectId": lineProject, "name": "Maps", "description": "A4", "lineId": lineResearch,
	}))
	if project["name"] != "Maps" || project["description"] != "A4" || lineIDOf(t, project) != lineResearch {
		t.Fatalf("combo %s", mustJSON(project))
	}

	project = projectAnswerOf(t, callTool(t, cs, "update_project", map[string]any{"projectId": lineProject, "lineId": lineResearch}))
	if project["name"] != "Maps" || lineIDOf(t, project) != lineResearch {
		t.Fatalf("repeat %s", mustJSON(project))
	}
}

// TestMCP_PLINE_04 covers keeping and resetting the line.
func TestMCP_PLINE_04(t *testing.T) {
	line := lineResearch
	fake := lineBoard(&line)
	cs := connectBoard(t, fake, projectUser())
	project := projectAnswerOf(t, callTool(t, cs, "update_project", map[string]any{"projectId": lineProject, "name": "Groundwork"}))
	if lineIDOf(t, project) != lineResearch {
		t.Fatalf("kept %s", mustJSON(project))
	}
	if len(fake.projectUpdates) != 1 || fake.projectUpdates[0].in.SetLineID {
		t.Fatalf("omit sent line %+v", fake.projectUpdates)
	}

	project = projectAnswerOf(t, callTool(t, cs, "update_project", map[string]any{"projectId": lineProject, "lineId": nil}))
	if lineIDOf(t, project) != nil || project["name"] != "Groundwork" {
		t.Fatalf("reset %s", mustJSON(project))
	}
	if fake.projects[0].LineID != nil {
		t.Fatalf("%+v", fake.projects[0])
	}

	fake.stationsDown = true
	fake.projects[0].LineID = &line
	project = projectAnswerOf(t, callTool(t, cs, "update_project", map[string]any{"projectId": lineProject, "lineId": nil}))
	if lineIDOf(t, project) != nil {
		t.Fatalf("null while stations away %s", mustJSON(project))
	}
}

// TestMCP_PLINE_05 covers get_project showing the line without stations.
func TestMCP_PLINE_05(t *testing.T) {
	line := lineResearch
	fake := lineBoard(&line)
	cs := connectBoard(t, fake, projectUser())
	project := projectAnswerOf(t, callTool(t, cs, "get_project", map[string]any{"projectId": lineProject}))
	if lineIDOf(t, project) != lineResearch {
		t.Fatalf("%s", mustJSON(project))
	}

	fake.projects[0].LineID = nil
	project = projectAnswerOf(t, callTool(t, cs, "get_project", map[string]any{"projectId": lineProject}))
	if lineIDOf(t, project) != nil {
		t.Fatalf("first line %s", mustJSON(project))
	}
}

// TestMCP_PLINE_06 covers an unknown or invalid line.
func TestMCP_PLINE_06(t *testing.T) {
	fake := lineBoard(nil)
	cs := connectBoard(t, fake, projectUser())
	res := callToolOK(t, cs, "update_project", map[string]any{"projectId": lineProject, "lineId": lineMissing})
	assertUnknownLine(t, toolText(res))
	if fake.projects[0].LineID != nil {
		t.Fatalf("changed %+v", fake.projects[0])
	}

	res = callToolOK(t, cs, "create_project", map[string]any{"name": "Nope", "lineId": lineMissing})
	assertUnknownLine(t, toolText(res))
	if len(fake.projects) != 1 {
		t.Fatalf("created %+v", fake.projects)
	}

	for _, line := range []any{1, true, map[string]any{}, []any{}} {
		res = callToolOK(t, cs, "update_project", map[string]any{"projectId": lineProject, "lineId": line})
		assertUnknownLine(t, toolText(res))
		res = callToolOK(t, cs, "create_project", map[string]any{"name": "Bad", "lineId": line})
		assertUnknownLine(t, toolText(res))
	}
	if fake.projects[0].LineID != nil || len(fake.projects) != 1 {
		t.Fatalf("stored %+v", fake.projects)
	}
}

// TestMCP_PLINE_07 covers a line check that cannot reach stations.
func TestMCP_PLINE_07(t *testing.T) {
	fake := lineBoard(nil)
	fake.stationsDown = true
	cs := connectBoard(t, fake, projectUser())
	res := callToolOK(t, cs, "update_project", map[string]any{"projectId": lineProject, "lineId": lineResearch})
	if !res.IsError || !strings.HasPrefix(toolText(res), "unavailable") {
		t.Fatalf("%q", toolText(res))
	}
	if fake.projects[0].LineID != nil || fake.projects[0].Name != "Groundwork" {
		t.Fatalf("%+v", fake.projects[0])
	}

	res = callToolOK(t, cs, "create_project", map[string]any{"name": "Nope", "lineId": lineResearch})
	if !res.IsError || !strings.HasPrefix(toolText(res), "unavailable") || len(fake.projects) != 1 {
		t.Fatalf("create %q %+v", toolText(res), fake.projects)
	}
}

// TestMCP_PLINE_08 covers lineId with other fields and rules.
func TestMCP_PLINE_08(t *testing.T) {
	fake := lineBoard(nil)
	fake.projectRules = map[string]string{lineProject: "Keep maps printable."}
	fake.projectRevisions = map[string]int{lineProject: 0}
	cs := connectBoard(t, fake, projectUser())
	res := callToolOK(t, cs, "update_project", map[string]any{
		"projectId": lineProject, "lineId": "missing", "rules": "Go only.", "rulesRevision": 0,
	})
	assertUnknownLine(t, toolText(res))
	if fake.projectRules[lineProject] != "Keep maps printable." || len(fake.rulesPuts) != 0 || fake.projects[0].LineID != nil {
		t.Fatalf("rules %v puts %d project %+v", fake.projectRules, len(fake.rulesPuts), fake.projects[0])
	}

	res = callToolOK(t, cs, "update_project", map[string]any{
		"projectId": lineProject, "name": "", "lineId": lineResearch,
	})
	if !res.IsError || !strings.HasPrefix(toolText(res), "invalid_request") || !strings.Contains(toolText(res), "name") {
		t.Fatalf("fields first %q", toolText(res))
	}
	if len(fake.projectUpdates) != 1 {
		t.Fatalf("name check wrote %+v", fake.projectUpdates)
	}

	project := projectAnswerOf(t, callTool(t, cs, "update_project", map[string]any{
		"projectId": lineProject, "lineId": lineResearch, "rules": "Go only.", "rulesRevision": 0,
	}))
	rules, rev := rulesAnswerOf(t, project)
	if lineIDOf(t, project) != lineResearch || rules != "Go only." || rev != 1 {
		t.Fatalf("%s", mustJSON(project))
	}

	fake = &fakeBoard{lines: []string{lineResearch}}
	cs = connectBoard(t, fake, projectUser())
	res = callToolOK(t, cs, "create_project", map[string]any{"name": "Nope", "lineId": lineMissing, "rules": "Go only."})
	assertUnknownLine(t, toolText(res))
	if len(fake.projects) != 0 || len(fake.rulesPuts) != 0 {
		t.Fatalf("create wrote %+v %+v", fake.projects, fake.rulesPuts)
	}
}

// TestMCP_PLINE_09 covers the published tool texts.
func TestMCP_PLINE_09(t *testing.T) {
	update := publishedTool(t, "update_project").Description
	for _, want := range []string{
		"Work in progress finishes on the line where it started",
		"New items and items in the Inbox use the new line",
		"Items wait in the Inbox while the new line has no stations",
		"list_lines",
		"null means the first line",
	} {
		if !strings.Contains(update, want) {
			t.Fatalf("update_project missing %q in %s", want, update)
		}
	}
	for _, name := range []string{"create_project", "update_project"} {
		desc := publishedTool(t, name).Description
		if !strings.Contains(desc, "list_lines") || !strings.Contains(desc, "null means the first line") {
			t.Fatalf("%s %s", name, desc)
		}
	}
	get := publishedTool(t, "get_project").Description
	if !strings.Contains(get, "lineId is null for the first line") || !strings.Contains(get, "list_lines gives the names") {
		t.Fatalf("get_project %s", get)
	}
}

// TestMCP_PLINE_10 covers existing checks with and without lineId.
func TestMCP_PLINE_10(t *testing.T) {
	fake := lineBoard(nil)
	cs := connectBoard(t, fake, projectUser())
	res := callToolOK(t, cs, "update_project", map[string]any{"projectId": lineProject})
	if !res.IsError || !strings.HasPrefix(toolText(res), "invalid_request") {
		t.Fatalf("%q", toolText(res))
	}

	project := projectAnswerOf(t, callTool(t, cs, "update_project", map[string]any{"projectId": lineProject, "lineId": lineResearch}))
	if lineIDOf(t, project) != lineResearch {
		t.Fatalf("line only %s", mustJSON(project))
	}

	res = callToolOK(t, cs, "update_project", map[string]any{"projectId": unknownProject, "lineId": lineResearch})
	if !res.IsError || !strings.HasPrefix(toolText(res), "not_found") {
		t.Fatalf("unknown project %q", toolText(res))
	}

	res = callToolOK(t, cs, "create_project", map[string]any{"name": "Groundwork", "lineId": lineResearch, "extra": true})
	if !res.IsError || !strings.HasPrefix(toolText(res), "invalid_request") {
		t.Fatalf("unknown field %q", toolText(res))
	}

	res = callToolOK(t, cs, "create_project", map[string]any{"name": "groundwork", "lineId": lineResearch})
	if !res.IsError || !strings.HasPrefix(toolText(res), "name_taken") {
		t.Fatalf("taken %q", toolText(res))
	}

	res = callToolOK(t, cs, "create_project", map[string]any{"name": "", "lineId": lineResearch})
	if !res.IsError || !strings.Contains(toolText(res), "name") {
		t.Fatalf("name %q", toolText(res))
	}

	full := make([]board.Project, 100)
	for i := range full {
		full[i] = board.Project{ID: fmt.Sprintf("aaaaaaaa-aaaa-4aaa-8aaa-%012d", i+1), Name: fmt.Sprintf("P%03d", i)}
	}
	fake.projects = full
	res = callToolOK(t, cs, "create_project", map[string]any{"name": "Extra", "lineId": lineResearch})
	if !res.IsError || !strings.Contains(toolText(res), "100") || len(fake.projects) != 100 {
		t.Fatalf("limit %q len %d", toolText(res), len(fake.projects))
	}

	fake = lineBoard(nil)
	cs = connectBoard(t, fake, projectUser())
	res = callToolOK(t, cs, "update_project", map[string]any{"projectId": lineProject, "lineId": lineResearch, "rules": "Go only."})
	if !res.IsError || !strings.Contains(toolText(res), "rulesRevision") || fake.projects[0].LineID != nil {
		t.Fatalf("rulesRevision %q %+v", toolText(res), fake.projects[0])
	}
}

// TestMCP_PLINE_11 covers preserved list_projects, list_lines, and other tools.
func TestMCP_PLINE_11(t *testing.T) {
	line := lineResearch
	fake := &fakeBoard{
		projects: []board.Project{
			{ID: lineProject, Name: "Groundwork", LineID: &line},
			{ID: "b2c4aaaa-aaaa-4aaa-8aaa-000000000002", Name: "Maps"},
		},
		lines: []string{lineResearch},
	}
	cs := connectBoard(t, fake, projectUser())
	listed := listedProjects(t, cs)
	if len(listed) != 2 {
		t.Fatalf("%s", mustJSON(listed))
	}
	for _, row := range listed {
		entry := row.(map[string]any)
		if _, ok := entry["lineId"]; ok {
			t.Fatalf("list_projects has lineId %s", mustJSON(entry))
		}
		if _, ok := entry["id"]; !ok {
			t.Fatalf("%s", mustJSON(entry))
		}
		if _, ok := entry["name"]; !ok {
			t.Fatalf("%s", mustJSON(entry))
		}
		if _, ok := entry["description"]; !ok {
			t.Fatalf("%s", mustJSON(entry))
		}
		if len(entry) != 3 {
			t.Fatalf("keys %s", mustJSON(entry))
		}
	}
	for _, name := range []string{"list_projects", "list_lines", "get_item", "list_work"} {
		if publishedTool(t, name) == nil {
			t.Fatalf("missing %s", name)
		}
	}
	schema := inputSchema(t, publishedTool(t, "list_projects"))
	props, _ := schema["properties"].(map[string]any)
	if len(props) != 0 {
		t.Fatalf("list_projects input %v", props)
	}
	out, err := json.Marshal(publishedTool(t, "list_lines").OutputSchema)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), `"isFirst"`) {
		t.Fatalf("list_lines %s", out)
	}
}
