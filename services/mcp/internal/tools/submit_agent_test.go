package tools

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Izmno/assemble/services/mcp/internal/board" // pragma: allowlist secret
)

const (
	agentCheckerID   = "51d0aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	agentCheckerName = "Size checker"
	itemNamedSubmit  = "9c1eaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
)

func writerAgent() *board.ClaimAgent {
	return &board.ClaimAgent{ID: agentProposalID, Name: agentProposalName}
}

func checkerAgent() *board.ClaimAgent {
	return &board.ClaimAgent{ID: agentCheckerID, Name: agentCheckerName}
}

func TestSubmitArtifactNamedAgent(t *testing.T) {
	fake := &fakeBoard{}
	cs := connectBoard(t, fake, User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"})
	body := structured(t, callTool(t, cs, "submit_artifact", map[string]any{
		"itemId": itemNamedSubmit, "content": "# Draft", "agent": agentProposalName,
	}))
	art, _ := body["artifact"].(map[string]any)
	assertNamedAgent(t, art["agent"], agentProposalID, agentProposalName)
	if len(fake.submits) != 1 || fake.submits[0].in.Agent == nil || *fake.submits[0].in.Agent != agentProposalName {
		t.Fatalf("%+v", fake.submits)
	}
}

func TestSubmitArtifactOmitsAgentWhenMissingOrNull(t *testing.T) {
	user := User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"}
	for _, args := range []map[string]any{
		{"itemId": itemNamedSubmit, "content": "# Draft"},
		{"itemId": itemNamedSubmit, "content": "# Draft", "agent": nil},
	} {
		fake := &fakeBoard{}
		cs := connectBoard(t, fake, user)
		body := structured(t, callTool(t, cs, "submit_artifact", args))
		art, _ := body["artifact"].(map[string]any)
		assertAgentNull(t, art)
		if len(fake.submits) != 1 || fake.submits[0].in.Agent != nil {
			t.Fatalf("%v %+v", args, fake.submits)
		}
	}
}

func TestSubmitInspectionNamedAgent(t *testing.T) {
	fake := &fakeBoard{}
	cs := connectBoard(t, fake, User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"})
	body := structured(t, callTool(t, cs, "submit_inspection", map[string]any{
		"itemId": itemNamedSubmit, "version": 2, "kind": "agent", "agent": agentCheckerName, "verdict": "pass",
	}))
	art, _ := body["artifact"].(map[string]any)
	inspections, _ := art["inspections"].([]any)
	if len(inspections) != 1 {
		t.Fatalf("%s", mustJSON(body))
	}
	insp, _ := inspections[0].(map[string]any)
	assertNamedAgent(t, insp["agent"], agentCheckerID, agentCheckerName)
	if len(fake.inspections) != 1 || fake.inspections[0].in.Agent == nil || *fake.inspections[0].in.Agent != agentCheckerName || fake.inspections[0].in.Kind != "agent" {
		t.Fatalf("%+v", fake.inspections)
	}
}

func TestSubmitInspectionOmitsAgentWhenMissingOrNull(t *testing.T) {
	user := User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"}
	for _, args := range []map[string]any{
		{"itemId": itemNamedSubmit, "version": 2, "kind": "agent", "verdict": "pass"},
		{"itemId": itemNamedSubmit, "version": 2, "kind": "agent", "agent": nil, "verdict": "pass"},
		{"itemId": itemNamedSubmit, "version": 2, "kind": "human", "verdict": "pass"},
	} {
		fake := &fakeBoard{}
		cs := connectBoard(t, fake, user)
		body := structured(t, callTool(t, cs, "submit_inspection", args))
		art, _ := body["artifact"].(map[string]any)
		inspections, _ := art["inspections"].([]any)
		if len(inspections) != 1 {
			t.Fatalf("%v %s", args, mustJSON(body))
		}
		assertAgentNull(t, inspections[0].(map[string]any))
		if len(fake.inspections) != 1 || fake.inspections[0].in.Agent != nil {
			t.Fatalf("%v %+v", args, fake.inspections)
		}
	}
}

func TestNamedAgentOnArtifactReads(t *testing.T) {
	station := stationID
	version := board.Artifact{
		Version: 2, StationID: station, Type: "text", Status: "current",
		Content: "# Draft", CreatedBy: "Ada", CreatedAt: when, Agent: writerAgent(),
		Inspections: []board.Inspection{{
			By: "Ada", UserID: userID, Kind: "agent", Verdict: "pass", At: when, Agent: checkerAgent(),
		}},
	}
	plain := board.Artifact{
		Version: 1, StationID: station, Type: "text", Status: "superseded",
		Content: "old", CreatedBy: "Ada", CreatedAt: when,
		Inspections: []board.Inspection{{
			By: "Ada", UserID: userID, Kind: "human", Verdict: "pass", At: when,
		}},
	}
	work := inspectorEntry()
	work.Item.ID = itemNamedSubmit
	work.CurrentArtifact = &version
	fake := &fakeBoard{
		items: map[string]board.Item{
			itemNamedSubmit: stationItem(itemNamedSubmit, station),
		},
		artifacts: map[string][]board.ArtifactSummary{
			itemNamedSubmit: {
				{Version: 2, StationID: station, Type: "text", Status: "current", CreatedBy: "Ada", CreatedAt: when, Agent: writerAgent()},
				{Version: 1, StationID: station, Type: "text", Status: "superseded", CreatedBy: "Ada", CreatedAt: when},
			},
		},
		versions: map[string][]board.Artifact{itemNamedSubmit: {plain, version}},
		entries:  map[string][]board.WorkEntry{"inspector": {work}},
	}
	cs := connectBoard(t, fake, User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"})

	got := structured(t, callTool(t, cs, "get_artifact", map[string]any{"itemId": itemNamedSubmit, "version": 2}))
	art, _ := got["artifact"].(map[string]any)
	assertNamedAgent(t, art["agent"], agentProposalID, agentProposalName)
	inspections, _ := art["inspections"].([]any)
	if len(inspections) != 1 {
		t.Fatalf("%s", mustJSON(got))
	}
	assertNamedAgent(t, inspections[0].(map[string]any)["agent"], agentCheckerID, agentCheckerName)

	plainGot := structured(t, callTool(t, cs, "get_artifact", map[string]any{"itemId": itemNamedSubmit, "version": 1}))
	plainArt, _ := plainGot["artifact"].(map[string]any)
	assertAgentNull(t, plainArt)
	plainInsps, _ := plainArt["inspections"].([]any)
	if len(plainInsps) != 1 {
		t.Fatalf("%s", mustJSON(plainGot))
	}
	assertAgentNull(t, plainInsps[0].(map[string]any))

	item := structured(t, callTool(t, cs, "get_item", map[string]any{"itemId": itemNamedSubmit}))
	summaries, _ := item["artifacts"].([]any)
	if len(summaries) != 2 {
		t.Fatalf("%s", mustJSON(item))
	}
	assertNamedAgent(t, summaries[0].(map[string]any)["agent"], agentProposalID, agentProposalName)
	assertAgentNull(t, summaries[1].(map[string]any))

	listed := structured(t, callTool(t, cs, "list_work", map[string]any{"role": "inspector"}))
	entries, _ := listed["work"].([]any)
	if len(entries) != 1 {
		t.Fatalf("%s", mustJSON(listed))
	}
	current, _ := entries[0].(map[string]any)["currentArtifact"].(map[string]any)
	assertNamedAgent(t, current["agent"], agentProposalID, agentProposalName)
	workInsps, _ := current["inspections"].([]any)
	if len(workInsps) != 1 {
		t.Fatalf("%s", mustJSON(listed))
	}
	assertNamedAgent(t, workInsps[0].(map[string]any)["agent"], agentCheckerID, agentCheckerName)
}

func TestSubmitAgentErrors(t *testing.T) {
	user := User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"}
	fake := &fakeBoard{}
	cs := connectBoard(t, fake, user)

	fake.err = &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "agent is only allowed when kind is agent"}
	assertToolText(t, callToolOK(t, cs, "submit_inspection", map[string]any{
		"itemId": itemNamedSubmit, "version": 2, "kind": "human", "agent": agentCheckerName, "verdict": "pass",
	}), "invalid_request: agent is only allowed when kind is agent")
	if len(fake.inspections) != 1 || fake.inspections[0].in.Agent == nil || *fake.inspections[0].in.Agent != agentCheckerName || fake.inspections[0].in.Kind != "human" {
		t.Fatalf("%+v", fake.inspections)
	}

	fake.err = &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "unknown agent"}
	res := callToolOK(t, cs, "submit_artifact", map[string]any{"itemId": itemNamedSubmit, "content": "# Draft", "agent": "Old name"})
	assertToolText(t, res, `invalid_request: unknown agent "Old name"`)
	if !strings.Contains(toolText(res), `"Old name"`) {
		t.Fatalf("%s", toolText(res))
	}

	fake.err = &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "unknown agent"}
	assertToolText(t, callToolOK(t, cs, "submit_inspection", map[string]any{
		"itemId": itemNamedSubmit, "version": 2, "kind": "agent", "agent": "Ghost", "verdict": "pass",
	}), `invalid_request: unknown agent "Ghost"`)

	fake.err = &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: `unknown agent "Old name"`}
	assertToolText(t, callToolOK(t, cs, "submit_artifact", map[string]any{
		"itemId": itemNamedSubmit, "content": "# Draft", "agent": "Old name",
	}), `invalid_request: unknown agent "Old name"`)

	fake.err = &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "agent name is empty"}
	assertToolText(t, callToolOK(t, cs, "submit_artifact", map[string]any{
		"itemId": itemNamedSubmit, "content": "# Draft", "agent": "",
	}), "invalid_request: agent name is empty")
	assertToolText(t, callToolOK(t, cs, "submit_inspection", map[string]any{
		"itemId": itemNamedSubmit, "version": 2, "kind": "agent", "agent": "", "verdict": "pass",
	}), "invalid_request: agent name is empty")

	fake.err = &board.APIError{Status: http.StatusConflict, Code: "already_claimed", Message: "item is claimed by someone else"}
	assertToolText(t, callToolOK(t, cs, "submit_artifact", map[string]any{
		"itemId": itemNamedSubmit, "content": "# Draft", "agent": agentProposalName,
	}), "already_claimed: item is claimed by someone else")
	assertToolText(t, callToolOK(t, cs, "submit_inspection", map[string]any{
		"itemId": itemNamedSubmit, "version": 2, "kind": "agent", "agent": agentCheckerName, "verdict": "pass",
	}), "already_claimed: item is claimed by someone else")
}

func TestSubmitAgentToolDescriptions(t *testing.T) {
	cs := connectBoard(t, &fakeBoard{}, User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"})
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var submitArtifact, submitInspection string
	var artifactIn, inspectionIn map[string]any
	for _, tool := range res.Tools {
		in, _ := tool.InputSchema.(map[string]any)
		props, _ := in["properties"].(map[string]any)
		switch tool.Name {
		case "submit_artifact":
			submitArtifact = tool.Description
			artifactIn = props
		case "submit_inspection":
			submitInspection = tool.Description
			inspectionIn = props
		}
	}
	if !strings.Contains(submitArtifact, "Pass agent to submit as a named agent") || !strings.Contains(submitArtifact, "Omit agent") {
		t.Fatalf("submit_artifact description: %s", submitArtifact)
	}
	if !strings.Contains(submitInspection, "Pass agent with kind agent") || !strings.Contains(submitInspection, "replaces only that agent's earlier inspection") {
		t.Fatalf("submit_inspection description: %s", submitInspection)
	}
	if artifactIn["agent"] == nil {
		t.Fatalf("submit_artifact schema missing agent: %s", mustJSON(artifactIn))
	}
	if inspectionIn["agent"] == nil {
		t.Fatalf("submit_inspection schema missing agent: %s", mustJSON(inspectionIn))
	}
}

func TestSubmitRejectsNonStringAgent(t *testing.T) {
	cs := connectBoard(t, &fakeBoard{}, User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"})
	for _, call := range []struct {
		name string
		args map[string]any
	}{
		{"submit_artifact", map[string]any{"itemId": itemNamedSubmit, "content": "# Draft", "agent": 7}},
		{"submit_inspection", map[string]any{"itemId": itemNamedSubmit, "version": 2, "kind": "agent", "agent": 7, "verdict": "pass"}},
	} {
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: call.name, Arguments: call.args})
		if err != nil || res == nil || !res.IsError {
			t.Fatalf("%s protocol %v text %q", call.name, err, toolText(res))
		}
	}
}

func TestReviewItemUnchangedWithoutAgent(t *testing.T) {
	fake := &fakeBoard{}
	cs := connectBoard(t, fake, User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"})
	body := structured(t, callTool(t, cs, "review_item", map[string]any{"itemId": itemAtStation, "decision": "approve"}))
	item, _ := body["item"].(map[string]any)
	if item["status"] != "done" {
		t.Fatalf("%s", mustJSON(body))
	}
	if len(fake.reviews) != 1 || fake.reviews[0].in.Decision != "approve" {
		t.Fatalf("%+v", fake.reviews)
	}
}

func assertNamedAgent(t *testing.T, agent any, id, name string) {
	t.Helper()
	got, _ := agent.(map[string]any)
	if got["id"] != id || got["name"] != name {
		t.Fatalf("%v", agent)
	}
}

func assertAgentNull(t *testing.T, obj map[string]any) {
	t.Helper()
	agent, present := obj["agent"]
	if !present || agent != nil {
		t.Fatalf("%v", obj)
	}
}
