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
	agentProposalID   = "7a10aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	agentProposalName = "Proposal writer"
	itemClaimedAgent  = "9c1eaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	itemClaimedNone   = "8b2daaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
)

func proposalAgent() *board.ClaimAgent {
	return &board.ClaimAgent{ID: agentProposalID, Name: agentProposalName}
}

func namedClaim() *board.Claim {
	return &board.Claim{By: "Ada", Agent: proposalAgent(), Role: "builder", ExpiresAt: "2026-12-13T14:30:00Z"}
}

func unnamedClaim() *board.Claim {
	return &board.Claim{By: "Ada", Role: "builder", ExpiresAt: "2026-12-13T14:30:00Z"}
}

func TestClaimWorkNamedAgent(t *testing.T) {
	fake := &fakeBoard{}
	cs := connectBoard(t, fake, User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"})
	body := structured(t, callTool(t, cs, "claim_work", map[string]any{
		"itemId": itemClaimedAgent, "role": "builder", "agent": agentProposalName,
	}))
	claim, _ := body["claim"].(map[string]any)
	agent, _ := claim["agent"].(map[string]any)
	if agent["id"] != agentProposalID || agent["name"] != agentProposalName {
		t.Fatalf("%s", mustJSON(body))
	}
	if len(fake.claims) != 1 || fake.claims[0].agent == nil || *fake.claims[0].agent != agentProposalName {
		t.Fatalf("%+v", fake.claims)
	}
}

func TestClaimWorkOmitsAgentWhenMissingOrNull(t *testing.T) {
	user := User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"}
	for _, args := range []map[string]any{
		{"itemId": itemAtStation, "role": "builder"},
		{"itemId": itemAtStation, "role": "builder", "agent": nil},
	} {
		fake := &fakeBoard{}
		cs := connectBoard(t, fake, user)
		body := structured(t, callTool(t, cs, "claim_work", args))
		claim, _ := body["claim"].(map[string]any)
		if _, ok := claim["agent"]; !ok || claim["agent"] != nil {
			t.Fatalf("%v %s", args, mustJSON(body))
		}
		if len(fake.claims) != 1 || fake.claims[0].agent != nil {
			t.Fatalf("%v %+v", args, fake.claims)
		}
	}
}

func TestClaimWorkAgentErrors(t *testing.T) {
	user := User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"}
	fake := &fakeBoard{}
	cs := connectBoard(t, fake, user)

	fake.err = &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "unknown agent"}
	res := callToolOK(t, cs, "claim_work", map[string]any{"itemId": itemClaimedAgent, "role": "builder", "agent": "Old name"})
	assertToolText(t, res, `invalid_request: unknown agent "Old name"`)
	if !strings.Contains(toolText(res), `"Old name"`) {
		t.Fatalf("%s", toolText(res))
	}

	fake.err = &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "agent name is empty"}
	assertToolText(t, callToolOK(t, cs, "claim_work", map[string]any{"itemId": itemClaimedAgent, "role": "builder", "agent": ""}), "invalid_request: agent name is empty")

	fake.err = &board.APIError{Status: http.StatusConflict, Code: "already_claimed", Message: "item is claimed by someone else"}
	assertToolText(t, callToolOK(t, cs, "claim_work", map[string]any{"itemId": itemClaimedAgent, "role": "builder", "agent": agentProposalName}), "already_claimed: item is claimed by someone else")

	fake.err = &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: `unknown agent "Old name"`}
	assertToolText(t, callToolOK(t, cs, "claim_work", map[string]any{"itemId": itemClaimedAgent, "role": "builder", "agent": "Old name"}), `invalid_request: unknown agent "Old name"`)
}

func TestClaimAgentOnListedReads(t *testing.T) {
	station := stationID
	named := board.ProjectedItem{Item: board.Item{
		ID: itemClaimedAgent, Title: "Named", StationID: &station, Status: "in_progress", StatusChangedAt: when, Claim: namedClaim(),
	}}
	plain := board.ProjectedItem{Item: board.Item{
		ID: itemClaimedNone, Title: "Plain", StationID: &station, Status: "in_progress", StatusChangedAt: when, Claim: unnamedClaim(),
	}}
	workNamed := builderEntry()
	workNamed.Item.ID = itemClaimedAgent
	workNamed.Item.Claim = namedClaim()
	workNamed.Claim = namedClaim()
	workPlain := builderEntry()
	workPlain.Item.ID = itemClaimedNone
	workPlain.Item.Title = "Plain"
	workPlain.Item.Claim = unnamedClaim()
	workPlain.Claim = unnamedClaim()
	fake := &fakeBoard{
		listed: []board.ProjectedItem{named, plain},
		items: map[string]board.Item{
			itemClaimedAgent: named.Item,
			itemClaimedNone:  plain.Item,
		},
		entries: map[string][]board.WorkEntry{"builder": {workNamed, workPlain}},
	}
	cs := connectBoard(t, fake, User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"})

	listed := structured(t, callTool(t, cs, "list_items", map[string]any{}))
	items, _ := listed["items"].([]any)
	if len(items) != 2 {
		t.Fatalf("%s", mustJSON(listed))
	}
	assertClaimAgent(t, items[0].(map[string]any)["claim"], agentProposalID, agentProposalName)
	assertClaimAgentNull(t, items[1].(map[string]any)["claim"])

	gotNamed := structured(t, callTool(t, cs, "get_item", map[string]any{"itemId": itemClaimedAgent}))
	assertClaimAgent(t, gotNamed["item"].(map[string]any)["claim"], agentProposalID, agentProposalName)
	gotPlain := structured(t, callTool(t, cs, "get_item", map[string]any{"itemId": itemClaimedNone}))
	assertClaimAgentNull(t, gotPlain["item"].(map[string]any)["claim"])

	work := structured(t, callTool(t, cs, "list_work", map[string]any{"role": "builder"}))
	entries, _ := work["work"].([]any)
	if len(entries) != 2 {
		t.Fatalf("%s", mustJSON(work))
	}
	assertClaimAgent(t, entries[0].(map[string]any)["claim"], agentProposalID, agentProposalName)
	assertClaimAgent(t, entries[0].(map[string]any)["item"].(map[string]any)["claim"], agentProposalID, agentProposalName)
	assertClaimAgentNull(t, entries[1].(map[string]any)["claim"])
	assertClaimAgentNull(t, entries[1].(map[string]any)["item"].(map[string]any)["claim"])
}

func TestClaimAgentToolDescriptions(t *testing.T) {
	cs := connectBoard(t, &fakeBoard{}, User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"})
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var listWork, releaseWork, claimWork string
	var claimIn map[string]any
	names := make([]string, 0, len(res.Tools))
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
		switch tool.Name {
		case "list_work":
			listWork = tool.Description
		case "release_work":
			releaseWork = tool.Description
		case "claim_work":
			claimWork = tool.Description
			in, _ := tool.InputSchema.(map[string]any)
			claimIn, _ = in["properties"].(map[string]any)
		}
	}
	if !strings.Contains(listWork, "worker.name") || !strings.Contains(listWork, "agent") || !strings.Contains(listWork, "claim_work") {
		t.Fatalf("list_work description: %s", listWork)
	}
	if !strings.Contains(releaseWork, "another agent of the same user") || !strings.Contains(releaseWork, "release only your own claims") {
		t.Fatalf("release_work description: %s", releaseWork)
	}
	if !strings.Contains(claimWork, "agent") {
		t.Fatalf("claim_work description: %s", claimWork)
	}
	agentSchema, _ := claimIn["agent"].(map[string]any)
	if agentSchema == nil {
		t.Fatalf("claim_work schema missing agent: %s", mustJSON(claimIn))
	}
	if strings.Join(names, ",") != "claim_work,create_item,create_project,get_artifact,get_item,get_project,list_items,list_lines,list_projects,list_work,post_message,release_work,review_item,set_item_project,submit_artifact,submit_inspection,update_project,whoami" {
		t.Fatal(names)
	}

	role := claimIn["role"].(map[string]any)
	enum, _ := role["enum"].([]any)
	if len(enum) != 2 || enum[0] != "builder" || enum[1] != "inspector" {
		t.Fatalf("roles %v", enum)
	}

	body := structured(t, callTool(t, cs, "release_work", map[string]any{"itemId": itemAtStation}))
	if body["released"] != true {
		t.Fatalf("%s", mustJSON(body))
	}
}

func TestClaimWorkRejectsNonStringAgent(t *testing.T) {
	cs := connectBoard(t, &fakeBoard{}, User{ID: userID, Email: "ada@example.com", DisplayName: "Ada"})
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "claim_work", Arguments: map[string]any{
		"itemId": itemAtStation, "role": "builder", "agent": 7,
	}})
	if err != nil || res == nil || !res.IsError {
		t.Fatalf("protocol %v text %q", err, toolText(res))
	}
}

func assertClaimAgent(t *testing.T, claim any, id, name string) {
	t.Helper()
	got, _ := claim.(map[string]any)
	agent, _ := got["agent"].(map[string]any)
	if agent["id"] != id || agent["name"] != name {
		t.Fatalf("%v", claim)
	}
}

func assertClaimAgentNull(t *testing.T, claim any) {
	t.Helper()
	got, ok := claim.(map[string]any)
	if !ok {
		t.Fatalf("%v", claim)
	}
	agent, present := got["agent"]
	if !present || agent != nil {
		t.Fatalf("%v", claim)
	}
}
