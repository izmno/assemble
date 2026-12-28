package tools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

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

const workerWriter = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1"

func TestListWorkWorker(t *testing.T) {
	assigned := builderEntry()
	assigned.Worker = &board.WorkerRef{ID: workerWriter, Name: "Proposal writer"}
	none := builderEntry()
	none.Item.ID = itemInbox
	none.Item.Title = "No worker"
	inspect := inspectorEntry()
	omitted := builderEntry()
	omitted.Item.Title = "Older board"
	fake := &fakeBoard{entries: map[string][]board.WorkEntry{
		"builder":   {assigned, none, omitted},
		"inspector": {inspect},
	}}
	cs := connectBoard(t, fake, User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"})

	body := structured(t, callTool(t, cs, "list_work", map[string]any{"role": "builder"}))
	raw := mustJSON(body)
	work, _ := body["work"].([]any)
	if len(work) != 3 {
		t.Fatalf("%s", raw)
	}
	assertWorkWorker(t, work[0], workerWriter, "Proposal writer")
	assertWorkWorkerNull(t, work[1], raw)
	assertWorkWorkerNull(t, work[2], raw)
	if !strings.Contains(raw, `"worker":{"id":"`+workerWriter+`","name":"Proposal writer"}`) || strings.Count(raw, `"worker":null`) != 2 {
		t.Fatalf("%s", raw)
	}

	body = structured(t, callTool(t, cs, "list_work", map[string]any{"role": "inspector"}))
	raw = mustJSON(body)
	work, _ = body["work"].([]any)
	if len(work) != 1 {
		t.Fatalf("%s", raw)
	}
	assertWorkWorkerNull(t, work[0], raw)
	if !strings.Contains(raw, `"worker":null`) {
		t.Fatalf("%s", raw)
	}
}

func TestListWorkWorkerDescription(t *testing.T) {
	cs := connectBoard(t, &fakeBoard{}, User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"})
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var desc string
	var inProps, outProps map[string]any
	for _, tool := range res.Tools {
		if tool.Name != "list_work" {
			continue
		}
		desc = tool.Description
		in, _ := tool.InputSchema.(map[string]any)
		inProps, _ = in["properties"].(map[string]any)
		out, _ := tool.OutputSchema.(map[string]any)
		outProps, _ = out["properties"].(map[string]any)
	}
	if desc == "" {
		t.Fatal("list_work description missing")
	}
	want := "`worker` is the agent this station uses for the work. Act as that worker and follow `instructions.role`, which are its instructions. It is null when the station has no worker or when you ask as inspector."
	if !strings.Contains(desc, want) {
		t.Fatalf("missing worker guidance in %s", desc)
	}
	if !strings.Contains(desc, `"worker":{"id":"...","name":"..."}`) {
		t.Fatalf("missing worker example in %s", desc)
	}
	for _, key := range []string{"role", "stationId", "projectId", "agent"} {
		if _, ok := inProps[key]; !ok {
			t.Fatalf("input missing %s: %s", key, mustJSON(inProps))
		}
	}
	if len(inProps) != 4 {
		t.Fatalf("input schema changed: %s", mustJSON(inProps))
	}
	work, _ := outProps["work"].(map[string]any)
	items, _ := work["items"].(map[string]any)
	props, _ := items["properties"].(map[string]any)
	if _, ok := props["worker"]; !ok {
		t.Fatalf("output schema missing worker: %s", mustJSON(outProps))
	}
}

func assertWorkWorker(t *testing.T, entry any, id, name string) {
	t.Helper()
	got, _ := entry.(map[string]any)
	worker, ok := got["worker"].(map[string]any)
	if !ok || worker["id"] != id || worker["name"] != name {
		t.Fatalf("%v", entry)
	}
}

func assertWorkWorkerNull(t *testing.T, entry any, raw string) {
	t.Helper()
	got, ok := entry.(map[string]any)
	if !ok {
		t.Fatalf("%s", raw)
	}
	worker, present := got["worker"]
	if !present || worker != nil {
		t.Fatalf("%s", raw)
	}
}

const (
	itemFortyTwo     = "42424242-4242-4424-8424-424242424242"
	agentFactChecker = "Fact checker"
	agentSizeChecker = "Size checker"
)

func waitingInspection() board.WorkEntry {
	entry := inspectorEntry()
	entry.Item.ID = itemFortyTwo
	entry.Item.Title = "Item 42"
	entry.Item.Project = &board.ProjectRef{ID: projectGoblinery, Name: "Goblinery"}
	entry.CurrentArtifact = &board.Artifact{
		Version: 2, StationID: stationID, Type: "text", Status: "current",
		Content: "# Item 42", CreatedBy: "Ada", CreatedAt: when,
		Inspections: []board.Inspection{{
			By: "Ada", UserID: userID, Kind: "agent", Verdict: "pass", At: when,
			Agent: &board.ClaimAgent{ID: agentCheckerID, Name: agentSizeChecker},
		}},
	}
	return entry
}

func TestListWorkNamedAgent(t *testing.T) {
	waiting := waitingInspection()
	fake := &fakeBoard{entries: map[string][]board.WorkEntry{
		"inspector": {waiting},
		"builder":   {builderEntry()},
	}}
	cs := connectBoard(t, fake, User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"})

	body := structured(t, callTool(t, cs, "list_work", map[string]any{"role": "inspector", "agent": agentFactChecker}))
	work, _ := body["work"].([]any)
	if len(work) != 1 || work[0].(map[string]any)["item"].(map[string]any)["id"] != itemFortyTwo {
		t.Fatalf("%s", mustJSON(body))
	}
	if !strings.Contains(mustJSON(body), `"guidelines":"Check it."`) || !strings.Contains(mustJSON(body), `"version":2`) {
		t.Fatalf("%s", mustJSON(body))
	}
	if len(fake.work) != 1 || fake.work[0].role != "inspector" || fake.work[0].userID != userID || fake.work[0].agent == nil || *fake.work[0].agent != agentFactChecker {
		t.Fatalf("%+v", fake.work)
	}

	body = structured(t, callTool(t, cs, "list_work", map[string]any{
		"role": "inspector", "agent": agentFactChecker, "stationId": stationID, "projectId": projectGoblinery,
	}))
	work, _ = body["work"].([]any)
	if len(work) != 1 || work[0].(map[string]any)["item"].(map[string]any)["id"] != itemFortyTwo {
		t.Fatalf("%s", mustJSON(body))
	}
	if fake.work[len(fake.work)-1].stationID != stationID || fake.work[len(fake.work)-1].projectID != projectGoblinery || fake.work[len(fake.work)-1].agent == nil || *fake.work[len(fake.work)-1].agent != agentFactChecker {
		t.Fatalf("%+v", fake.work[len(fake.work)-1])
	}
}

func TestListWorkOmitsAgentWhenMissingOrNull(t *testing.T) {
	waiting := waitingInspection()
	user := User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"}
	for _, args := range []map[string]any{
		{"role": "inspector"},
		{"role": "inspector", "agent": nil},
		{"role": "builder"},
		{"role": "builder", "agent": nil},
	} {
		fake := &fakeBoard{entries: map[string][]board.WorkEntry{
			"inspector": {waiting},
			"builder":   {builderEntry()},
		}}
		cs := connectBoard(t, fake, user)
		body := structured(t, callTool(t, cs, "list_work", args))
		work, _ := body["work"].([]any)
		if len(work) != 1 {
			t.Fatalf("%v %s", args, mustJSON(body))
		}
		if len(fake.work) != 1 || fake.work[0].agent != nil || fake.work[0].role != args["role"] || fake.work[0].userID != userID {
			t.Fatalf("%v %+v", args, fake.work)
		}
		raw := mustJSON(body)
		if args["role"] == "inspector" && !strings.Contains(raw, `"guidelines":"Check it."`) {
			t.Fatalf("%s", raw)
		}
		if args["role"] == "builder" && !strings.Contains(raw, `"guidelines":"Write it."`) {
			t.Fatalf("%s", raw)
		}
	}
}

func TestListWorkAgentErrors(t *testing.T) {
	user := User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"}
	fake := &fakeBoard{}
	cs := connectBoard(t, fake, user)

	fake.err = &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "agent is only allowed for inspector"}
	assertToolText(t, callToolOK(t, cs, "list_work", map[string]any{"role": "builder", "agent": "Proposal writer"}), "invalid_request: agent is only allowed for inspector")
	if len(fake.work) != 1 || fake.work[0].agent == nil || *fake.work[0].agent != "Proposal writer" || fake.work[0].role != "builder" {
		t.Fatalf("%+v", fake.work)
	}

	fake.err = &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "agent name is empty"}
	assertToolText(t, callToolOK(t, cs, "list_work", map[string]any{"role": "inspector", "agent": ""}), "invalid_request: agent name is empty")
	if fake.work[len(fake.work)-1].agent == nil || *fake.work[len(fake.work)-1].agent != "" {
		t.Fatalf("%+v", fake.work)
	}
	assertToolText(t, callToolOK(t, cs, "list_work", map[string]any{"role": "inspector", "agent": "  "}), "invalid_request: agent name is empty")
	if fake.work[len(fake.work)-1].agent == nil || *fake.work[len(fake.work)-1].agent != "  " {
		t.Fatalf("%+v", fake.work)
	}

	fake.err = &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "unknown agent"}
	assertToolText(t, callToolOK(t, cs, "list_work", map[string]any{"role": "inspector", "agent": "Ghost"}), "invalid_request: unknown agent")
	if fake.work[len(fake.work)-1].agent == nil || *fake.work[len(fake.work)-1].agent != "Ghost" {
		t.Fatalf("%+v", fake.work)
	}

	fake.err = &board.APIError{Status: http.StatusServiceUnavailable, Code: "unavailable", Message: "stations service is unavailable"}
	assertToolText(t, callToolOK(t, cs, "list_work", map[string]any{"role": "inspector", "agent": agentFactChecker}), "unavailable: stations service is unavailable")
}

func TestListWorkAgentDescription(t *testing.T) {
	cs := connectBoard(t, &fakeBoard{}, User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"})
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var desc string
	var inProps map[string]any
	for _, tool := range res.Tools {
		if tool.Name != "list_work" {
			continue
		}
		desc = tool.Description
		in, _ := tool.InputSchema.(map[string]any)
		inProps, _ = in["properties"].(map[string]any)
	}
	if desc == "" {
		t.Fatal("list_work description missing")
	}
	for _, want := range []string{
		"Inspecting agents pass their name to list_work with role inspector and to submit_inspection.",
		"list_work",
		"submit_inspection",
	} {
		if !strings.Contains(desc, want) {
			t.Fatalf("missing %q in %s", want, desc)
		}
	}
	agent, _ := inProps["agent"].(map[string]any)
	if agent == nil {
		t.Fatalf("input missing agent: %s", mustJSON(inProps))
	}
	types, _ := agent["type"].([]any)
	if len(types) != 2 {
		t.Fatalf("agent type %v", agent["type"])
	}
}

func TestListWorkRejectsNonStringAgent(t *testing.T) {
	cs := connectBoard(t, &fakeBoard{}, User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"})
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "list_work", Arguments: map[string]any{"role": "inspector", "agent": 7}})
	if err != nil || res == nil || !res.IsError {
		t.Fatalf("protocol %v text %q", err, toolText(res))
	}
}
