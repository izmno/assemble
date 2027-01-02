package tools

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/Izmno/assemble/services/mcp/internal/board" // pragma: allowlist secret
)

const rulesProject = "7a31aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"

func rulesBoard(rules string, revision int) *fakeBoard {
	fake := &fakeBoard{
		projects:         []board.Project{{ID: rulesProject, Name: "Goblinery"}},
		projectRules:     map[string]string{},
		projectRevisions: map[string]int{},
	}
	if rules != "" || revision != 0 {
		fake.projectRules[rulesProject] = rules
		fake.projectRevisions[rulesProject] = revision
	}
	return fake
}

func rulesAnswerOf(t *testing.T, project map[string]any) (string, float64) {
	t.Helper()
	rules, _ := project["rules"].(string)
	rev, _ := project["rulesRevision"].(float64)
	return rules, rev
}

// TestMCP_RULES_01 covers reading a stored project with its rules.
func TestMCP_RULES_01(t *testing.T) {
	fake := rulesBoard("Keep maps printable.", 3)
	cs := connectBoard(t, fake, projectUser())
	project := projectAnswerOf(t, callTool(t, cs, "get_project", map[string]any{"projectId": rulesProject}))
	rules, rev := rulesAnswerOf(t, project)
	if project["id"] != rulesProject || project["name"] != "Goblinery" || project["description"] != nil || rules != "Keep maps printable." || rev != 3 {
		t.Fatalf("%s", mustJSON(project))
	}
	if fake.projectGets != 1 || len(fake.rulesGets) != 1 || fake.rulesGets[0] != rulesProject {
		t.Fatalf("reads projects %d rules %v", fake.projectGets, fake.rulesGets)
	}
	if len(fake.projectUpdates) != 0 || len(fake.rulesPuts) != 0 {
		t.Fatalf("changed %+v %+v", fake.projectUpdates, fake.rulesPuts)
	}
}

// TestMCP_RULES_02 covers a project whose rules were never saved.
func TestMCP_RULES_02(t *testing.T) {
	id := "b2c4aaaa-aaaa-4aaa-8aaa-000000000001"
	fake := &fakeBoard{projects: []board.Project{{ID: id, Name: "Groundwork"}}}
	cs := connectBoard(t, fake, projectUser())
	project := projectAnswerOf(t, callTool(t, cs, "get_project", map[string]any{"projectId": id}))
	rules, rev := rulesAnswerOf(t, project)
	if rules != "" || rev != 0 {
		t.Fatalf("%s", mustJSON(project))
	}
}

// TestMCP_RULES_03 covers unknown projects and malformed get_project arguments.
func TestMCP_RULES_03(t *testing.T) {
	fake := rulesBoard("Keep maps printable.", 3)
	cs := connectBoard(t, fake, projectUser())
	res := callToolOK(t, cs, "get_project", map[string]any{"projectId": "abc"})
	if !res.IsError || !strings.HasPrefix(toolText(res), "not_found") {
		t.Fatalf("%q", toolText(res))
	}
	res = callToolOK(t, cs, "get_project", map[string]any{"projectId": unknownProject})
	if !res.IsError || !strings.HasPrefix(toolText(res), "not_found") {
		t.Fatalf("unknown %q", toolText(res))
	}
	for _, args := range []any{
		map[string]any{},
		map[string]any{"projectId": 1},
		map[string]any{"projectId": rulesProject, "rules": "x"},
		[]any{rulesProject},
		"x",
	} {
		res = callToolOK(t, cs, "get_project", args)
		if !res.IsError || !strings.HasPrefix(toolText(res), "invalid_request") {
			t.Fatalf("%#v %q", args, toolText(res))
		}
	}
	if fake.projects[0].Name != "Goblinery" || fake.projectRules[rulesProject] != "Keep maps printable." {
		t.Fatalf("changed %+v %v", fake.projects, fake.projectRules)
	}
}

// TestMCP_RULES_04 covers replacing rules with the current revision.
func TestMCP_RULES_04(t *testing.T) {
	fake := rulesBoard("Keep maps printable.", 3)
	cs := connectBoard(t, fake, projectUser())
	project := projectAnswerOf(t, callTool(t, cs, "update_project", map[string]any{
		"projectId": rulesProject, "rulesRevision": 3, "rules": "Keep maps printable on A4.",
	}))
	rules, rev := rulesAnswerOf(t, project)
	if project["name"] != "Goblinery" || project["description"] != nil || rules != "Keep maps printable on A4." || rev != 4 {
		t.Fatalf("%s", mustJSON(project))
	}
	if fake.projectRules[rulesProject] != "Keep maps printable on A4." || fake.projectRevisions[rulesProject] != 4 {
		t.Fatalf("%v %v", fake.projectRules, fake.projectRevisions)
	}

	project = projectAnswerOf(t, callTool(t, cs, "update_project", map[string]any{
		"projectId": rulesProject, "name": "Maps", "description": "A4", "rules": strings.Repeat("r", 10000), "rulesRevision": 4,
	}))
	rules, rev = rulesAnswerOf(t, project)
	if project["name"] != "Maps" || project["description"] != "A4" || utf8.RuneCountInString(rules) != 10000 || rev != 5 {
		t.Fatalf("%s", mustJSON(project))
	}
}

// TestMCP_RULES_05 covers omitted, removed, and unchanged rules.
func TestMCP_RULES_05(t *testing.T) {
	fake := rulesBoard("Keep maps printable.", 3)
	cs := connectBoard(t, fake, projectUser())
	project := projectAnswerOf(t, callTool(t, cs, "update_project", map[string]any{"projectId": rulesProject, "name": "Goblinery"}))
	rules, rev := rulesAnswerOf(t, project)
	if rules != "Keep maps printable." || rev != 3 || len(fake.rulesPuts) != 0 {
		t.Fatalf("omit %s puts %d", mustJSON(project), len(fake.rulesPuts))
	}

	project = projectAnswerOf(t, callTool(t, cs, "update_project", map[string]any{
		"projectId": rulesProject, "rules": "", "rulesRevision": 3,
	}))
	rules, rev = rulesAnswerOf(t, project)
	if rules != "" || rev != 4 {
		t.Fatalf("empty %s", mustJSON(project))
	}

	fake = rulesBoard("Keep maps printable.", 3)
	cs = connectBoard(t, fake, projectUser())
	project = projectAnswerOf(t, callTool(t, cs, "update_project", map[string]any{
		"projectId": rulesProject, "rules": "Keep maps printable.", "rulesRevision": 3,
	}))
	rules, rev = rulesAnswerOf(t, project)
	if rules != "Keep maps printable." || rev != 3 {
		t.Fatalf("same %s", mustJSON(project))
	}
}

// TestMCP_RULES_06 covers rulesRevision required with rules.
func TestMCP_RULES_06(t *testing.T) {
	fake := rulesBoard("Keep maps printable.", 3)
	cs := connectBoard(t, fake, projectUser())
	res := callToolOK(t, cs, "update_project", map[string]any{"projectId": rulesProject, "rules": "Go only."})
	text := toolText(res)
	if !res.IsError || !strings.HasPrefix(text, "invalid_request") || !strings.Contains(text, "rulesRevision") || !strings.Contains(text, "get_project") {
		t.Fatalf("%q", text)
	}
	if fake.projectRules[rulesProject] != "Keep maps printable." || fake.projectRevisions[rulesProject] != 3 || len(fake.rulesPuts) != 0 {
		t.Fatalf("stored %v %v", fake.projectRules, fake.projectRevisions)
	}
	for _, args := range []map[string]any{
		{"projectId": rulesProject, "rulesRevision": 3},
		{"projectId": rulesProject, "rules": "Go only.", "rulesRevision": -1},
		{"projectId": rulesProject, "rules": "Go only.", "rulesRevision": 1.5},
		{"projectId": rulesProject, "rules": "Go only.", "rulesRevision": "3"},
	} {
		res = callToolOK(t, cs, "update_project", args)
		if !res.IsError || !strings.HasPrefix(toolText(res), "invalid_request") {
			t.Fatalf("%#v %q", args, toolText(res))
		}
	}
	if len(fake.projectUpdates) != 0 || len(fake.rulesPuts) != 0 || fake.projectRules[rulesProject] != "Keep maps printable." {
		t.Fatalf("wrote %+v %+v", fake.projectUpdates, fake.rulesPuts)
	}
}

// TestMCP_RULES_07 covers a stale rules revision.
func TestMCP_RULES_07(t *testing.T) {
	fake := rulesBoard("Keep maps printable.", 4)
	cs := connectBoard(t, fake, projectUser())
	res := callToolOK(t, cs, "update_project", map[string]any{"projectId": rulesProject, "rules": "Other", "rulesRevision": 3})
	text := toolText(res)
	if !res.IsError || !strings.HasPrefix(text, "stale_revision") || !strings.Contains(text, "get_project") {
		t.Fatalf("%q", text)
	}
	if fake.projectRules[rulesProject] != "Keep maps printable." || fake.projectRevisions[rulesProject] != 4 {
		t.Fatalf("%v %v", fake.projectRules, fake.projectRevisions)
	}
}

// TestMCP_RULES_08 covers rules type and length.
func TestMCP_RULES_08(t *testing.T) {
	fake := rulesBoard("Keep maps printable.", 3)
	cs := connectBoard(t, fake, projectUser())
	tooLong := strings.Repeat("x", 10001)
	for _, args := range []map[string]any{
		{"projectId": rulesProject, "rules": tooLong, "rulesRevision": 3},
		{"projectId": rulesProject, "rules": nil, "rulesRevision": 3},
		{"projectId": rulesProject, "rules": 1, "rulesRevision": 3},
	} {
		res := callToolOK(t, cs, "update_project", args)
		text := toolText(res)
		if !res.IsError || !strings.HasPrefix(text, "invalid_request") || !strings.Contains(text, "rules") || !strings.Contains(text, "10000") {
			t.Fatalf("%#v %q", args, text)
		}
	}
	res := callToolOK(t, cs, "create_project", map[string]any{"name": "Groundwork", "rules": tooLong})
	text := toolText(res)
	if !res.IsError || !strings.Contains(text, "rules") || !strings.Contains(text, "10000") || len(fake.projects) != 1 {
		t.Fatalf("create %q %+v", text, fake.projects)
	}
	if fake.projectRules[rulesProject] != "Keep maps printable." || len(fake.rulesPuts) != 0 {
		t.Fatalf("stored %v puts %d", fake.projectRules, len(fake.rulesPuts))
	}
}

// TestMCP_RULES_09 covers checking every field before any write.
func TestMCP_RULES_09(t *testing.T) {
	fake := rulesBoard("Keep maps printable.", 3)
	cs := connectBoard(t, fake, projectUser())
	res := callToolOK(t, cs, "update_project", map[string]any{
		"projectId": rulesProject, "name": "Maps", "rules": strings.Repeat("x", 10001), "rulesRevision": 3,
	})
	if !res.IsError || !strings.HasPrefix(toolText(res), "invalid_request") {
		t.Fatalf("%q", toolText(res))
	}
	if fake.projects[0].Name != "Goblinery" || len(fake.projectUpdates) != 0 || len(fake.rulesPuts) != 0 {
		t.Fatalf("%+v updates %d puts %d", fake.projects, len(fake.projectUpdates), len(fake.rulesPuts))
	}
}

// TestMCP_RULES_10 covers a partial save on update.
func TestMCP_RULES_10(t *testing.T) {
	fake := rulesBoard("Keep maps printable.", 4)
	cs := connectBoard(t, fake, projectUser())
	res := callToolOK(t, cs, "update_project", map[string]any{
		"projectId": rulesProject, "name": "Maps", "rules": "Other", "rulesRevision": 3,
	})
	text := toolText(res)
	if !res.IsError || !strings.HasPrefix(text, "stale_revision") || !strings.Contains(text, "saved") || !strings.Contains(text, "rules were not") {
		t.Fatalf("%q", text)
	}
	if fake.projects[0].Name != "Maps" || fake.projectRules[rulesProject] != "Keep maps printable." || fake.projectRevisions[rulesProject] != 4 {
		t.Fatalf("%+v %v %v", fake.projects, fake.projectRules, fake.projectRevisions)
	}

	fake = rulesBoard("Keep maps printable.", 4)
	fake.err = errors.New("connection refused")
	fake.errOn = "rulesPut"
	cs = connectBoard(t, fake, projectUser())
	res = callToolOK(t, cs, "update_project", map[string]any{
		"projectId": rulesProject, "description": "A4", "rules": "Other", "rulesRevision": 4,
	})
	text = toolText(res)
	if !res.IsError || !strings.HasPrefix(text, "unavailable") || !strings.Contains(text, "saved") || !strings.Contains(text, "rules were not") {
		t.Fatalf("board %q", text)
	}
	if fake.projects[0].Description == nil || *fake.projects[0].Description != "A4" || fake.projectRules[rulesProject] != "Keep maps printable." {
		t.Fatalf("%+v %v", fake.projects[0], fake.projectRules)
	}
	if len(fake.rulesPuts) != 1 {
		t.Fatalf("retries %d", len(fake.rulesPuts))
	}
}

// TestMCP_RULES_11 covers creating a project with rules.
func TestMCP_RULES_11(t *testing.T) {
	fake := &fakeBoard{}
	cs := connectBoard(t, fake, projectUser())
	project := projectAnswerOf(t, callTool(t, cs, "create_project", map[string]any{"name": "Groundwork", "rules": "Go only."}))
	rules, rev := rulesAnswerOf(t, project)
	if project["name"] != "Groundwork" || rules != "Go only." || rev != 1 {
		t.Fatalf("%s", mustJSON(project))
	}
	if len(fake.rulesPuts) != 1 || fake.rulesPuts[0].in.Rules != "Go only." || fake.rulesPuts[0].in.Revision != 0 {
		t.Fatalf("%+v", fake.rulesPuts)
	}

	for _, args := range []map[string]any{
		{"name": "NoRules"},
		{"name": "EmptyRules", "rules": ""},
	} {
		project = projectAnswerOf(t, callTool(t, cs, "create_project", args))
		rules, rev = rulesAnswerOf(t, project)
		if rules != "" || rev != 0 {
			t.Fatalf("%#v %s", args, mustJSON(project))
		}
	}
	if len(fake.rulesPuts) != 1 {
		t.Fatalf("empty rules wrote %+v", fake.rulesPuts)
	}

	project = projectAnswerOf(t, callTool(t, cs, "create_project", map[string]any{"name": "Long", "rules": strings.Repeat("é", 10000)}))
	rules, rev = rulesAnswerOf(t, project)
	if utf8.RuneCountInString(rules) != 10000 || rev != 1 {
		t.Fatalf("%s", mustJSON(project))
	}
}

// TestMCP_RULES_12 covers a partial save on create.
func TestMCP_RULES_12(t *testing.T) {
	fake := &fakeBoard{err: errors.New("connection refused"), errOn: "rulesPut"}
	cs := connectBoard(t, fake, projectUser())
	res := callToolOK(t, cs, "create_project", map[string]any{"name": "Groundwork", "rules": "Go only."})
	text := toolText(res)
	if !res.IsError || !strings.HasPrefix(text, "unavailable") || !strings.Contains(text, "created") || !strings.Contains(text, "rules were not saved") {
		t.Fatalf("%q", text)
	}
	if len(fake.projects) != 1 || fake.projects[0].Name != "Groundwork" || !strings.Contains(text, fake.projects[0].ID) {
		t.Fatalf("%q %+v", text, fake.projects)
	}
	listed := listedProjects(t, cs)
	if len(listed) != 1 || listed[0].(map[string]any)["name"] != "Groundwork" {
		t.Fatalf("%s", mustJSON(listed))
	}
	if len(fake.rulesPuts) != 1 {
		t.Fatalf("retries %d", len(fake.rulesPuts))
	}
}

// TestMCP_RULES_13 covers sending the signed-in user on a rules write.
func TestMCP_RULES_13(t *testing.T) {
	fake := rulesBoard("Keep maps printable.", 3)
	cs := connectBoard(t, fake, projectUser())
	callTool(t, cs, "update_project", map[string]any{"projectId": rulesProject, "rules": "Keep maps printable on A4.", "rulesRevision": 3})
	if len(fake.rulesPuts) != 1 || fake.rulesPuts[0].in.UserID != userID {
		t.Fatalf("%+v", fake.rulesPuts)
	}
	fake = &fakeBoard{}
	cs = connectBoard(t, fake, projectUser())
	callTool(t, cs, "create_project", map[string]any{"name": "Groundwork", "rules": "Go only."})
	if len(fake.rulesPuts) != 1 || fake.rulesPuts[0].in.UserID != userID {
		t.Fatalf("create %+v", fake.rulesPuts)
	}
}

// TestMCP_RULES_14 covers the published tool texts.
func TestMCP_RULES_14(t *testing.T) {
	get := publishedTool(t, "get_project").Description
	if !strings.Contains(get, "rules") || !strings.Contains(get, "rulesRevision") {
		t.Fatalf("get_project %s", get)
	}
	for _, name := range []string{"create_project", "update_project"} {
		desc := publishedTool(t, name).Description
		lower := strings.ToLower(desc)
		if !strings.Contains(lower, "replace the whole text") || !strings.Contains(desc, "get_project") || !strings.Contains(lower, "only when the user asks") {
			t.Fatalf("%s %s", name, desc)
		}
	}
}

// TestMCP_RULES_15 covers baseline checks when rules are supplied.
func TestMCP_RULES_15(t *testing.T) {
	fake := &fakeBoard{projects: []board.Project{{ID: rulesProject, Name: "Groundwork"}}}
	cs := connectBoard(t, fake, projectUser())
	res := callToolOK(t, cs, "create_project", map[string]any{"name": "groundwork", "rules": "Go only."})
	if !res.IsError || !strings.HasPrefix(toolText(res), "name_taken") || len(fake.projects) != 1 {
		t.Fatalf("%q %+v", toolText(res), fake.projects)
	}

	fake = rulesBoard("Keep maps printable.", 3)
	cs = connectBoard(t, fake, projectUser())
	project := projectAnswerOf(t, callTool(t, cs, "update_project", map[string]any{
		"projectId": rulesProject, "rules": "Keep maps printable on A4.", "rulesRevision": 3,
	}))
	if project["name"] != "Goblinery" {
		t.Fatalf("%s", mustJSON(project))
	}
	res = callToolOK(t, cs, "update_project", map[string]any{"projectId": rulesProject})
	if !res.IsError || !strings.HasPrefix(toolText(res), "invalid_request") {
		t.Fatalf("empty %q", toolText(res))
	}
	res = callToolOK(t, cs, "update_project", map[string]any{"projectId": rulesProject, "rule": "x"})
	if !res.IsError || !strings.HasPrefix(toolText(res), "invalid_request") {
		t.Fatalf("unknown %q", toolText(res))
	}

	full := make([]board.Project, 100)
	for i := range full {
		full[i] = board.Project{ID: fmt.Sprintf("aaaaaaaa-aaaa-4aaa-8aaa-%012d", i+1), Name: fmt.Sprintf("P%03d", i)}
	}
	fake.projects = full
	res = callToolOK(t, cs, "create_project", map[string]any{"name": "Extra", "rules": "Go only."})
	if !res.IsError || !strings.Contains(toolText(res), "100") || len(fake.projects) != 100 {
		t.Fatalf("limit %q len %d", toolText(res), len(fake.projects))
	}
}

// TestMCP_RULES_16 covers signed-in callers and board failure.
func TestMCP_RULES_16(t *testing.T) {
	fake := rulesBoard("Keep maps printable.", 3)
	cs := connectBoard(t, fake, User{})
	assertToolText(t, callToolOK(t, cs, "get_project", map[string]any{"projectId": rulesProject}), "unavailable: no signed-in user")

	fake.err = errors.New("connection refused")
	cs = connectBoard(t, fake, projectUser())
	assertToolText(t, callToolOK(t, cs, "get_project", map[string]any{"projectId": rulesProject}), "unavailable: connection refused")

	fake.err = context.DeadlineExceeded
	assertToolText(t, callToolOK(t, cs, "get_project", map[string]any{"projectId": rulesProject}), "unavailable: board request timed out")

	fake.err = &board.APIError{Status: http.StatusInternalServerError, Code: "internal", Message: "board request failed"}
	assertToolText(t, callToolOK(t, cs, "get_project", map[string]any{"projectId": rulesProject}), "unavailable: board request failed")

	cs = connectBoard(t, nil, projectUser())
	assertToolText(t, callToolOK(t, cs, "get_project", map[string]any{"projectId": rulesProject}), "unavailable: board is not configured")

	fake = rulesBoard("Keep maps printable.", 3)
	fake.err = errors.New("connection refused")
	fake.errOn = "rulesPut"
	cs = connectBoard(t, fake, projectUser())
	assertToolText(t, callToolOK(t, cs, "update_project", map[string]any{
		"projectId": rulesProject, "rules": "Other", "rulesRevision": 3,
	}), "unavailable: connection refused")
	if len(fake.rulesPuts) != 1 || fake.projectRules[rulesProject] != "Keep maps printable." {
		t.Fatalf("retry %+v %v", fake.rulesPuts, fake.projectRules)
	}
}

// TestMCP_RULES_17 covers preserved list_projects, get_item, and list_work contracts.
func TestMCP_RULES_17(t *testing.T) {
	fake := rulesBoard("Keep maps printable.", 3)
	cs := connectBoard(t, fake, projectUser())
	listed := listedProjects(t, cs)
	if len(listed) != 1 {
		t.Fatalf("%s", mustJSON(listed))
	}
	entry := listed[0].(map[string]any)
	if _, ok := entry["rules"]; ok {
		t.Fatalf("list_projects has rules %s", mustJSON(entry))
	}
	if entry["id"] != rulesProject || entry["name"] != "Goblinery" {
		t.Fatalf("%s", mustJSON(entry))
	}
	for _, name := range []string{"get_item", "list_work", "list_projects"} {
		if publishedTool(t, name) == nil {
			t.Fatalf("missing %s", name)
		}
	}
	schema := inputSchema(t, publishedTool(t, "list_projects"))
	props, _ := schema["properties"].(map[string]any)
	if len(props) != 0 {
		t.Fatalf("list_projects input %v", props)
	}
}
