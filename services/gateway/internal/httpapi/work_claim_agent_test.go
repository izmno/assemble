package httpapi_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/gateway/internal/auth"    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/board"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/httpapi" // pragma: allowlist secret
)

const (
	claimAgentID   = "7a10aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	claimAgentName = "Proposal writer"
)

func namedClaim(exp time.Time) board.Claim {
	return board.Claim{
		By: "Ada", Role: "builder", ExpiresAt: exp,
		Agent: &board.ClaimAgent{ID: claimAgentID, Name: claimAgentName},
	}
}

func unnamedClaim(exp time.Time) board.Claim {
	return board.Claim{By: "Ada", Role: "builder", ExpiresAt: exp}
}

func TestClaimForwardsNamedAgent(t *testing.T) {
	exp := time.Date(2026, 12, 13, 14, 30, 0, 0, time.UTC)
	items := &fakeBoard{claimReply: namedClaim(exp)}
	path := "/api/work/" + workItemID + "/claim"
	body := `{"role":"builder","agent":"Proposal writer"}`

	session := keyGateway(t, adaUser(), nil, items, nil)
	resp := keyCall(t, session, http.MethodPost, path, body, "", "assemble", "sess")
	raw := readBody(t, resp)
	assertNamedClaim(t, resp.StatusCode, raw, exp)
	if items.claimAgent == nil || *items.claimAgent != "Proposal writer" || items.claimUser != "user-ada" || items.claimRole != "builder" {
		t.Fatalf("session agent %v user %s role %s", items.claimAgent, items.claimUser, items.claimRole)
	}

	items.claimAgent = nil
	keySrv := keyGateway(t, keyAccounts(), nil, items, nil)
	resp = keyCall(t, keySrv, http.MethodPost, path, body, bearer(apiKeySecret), "", "")
	raw = readBody(t, resp)
	assertNamedClaim(t, resp.StatusCode, raw, exp)
	if items.claimAgent == nil || *items.claimAgent != "Proposal writer" || items.claimUser != apiOwner {
		t.Fatalf("key agent %v user %s", items.claimAgent, items.claimUser)
	}

	spaced := "  Proposal writer "
	items.claimReply = namedClaim(exp)
	resp = keyCall(t, session, http.MethodPost, path, `{"role":"builder","agent":"  Proposal writer "}`, "", "assemble", "sess")
	raw = readBody(t, resp)
	assertNamedClaim(t, resp.StatusCode, raw, exp)
	if items.claimAgent == nil || *items.claimAgent != spaced {
		t.Fatalf("unchanged %v", items.claimAgent)
	}
}

func TestClaimOmitsDefaultAgent(t *testing.T) {
	exp := time.Date(2026, 12, 13, 14, 30, 0, 0, time.UTC)
	items := &fakeBoard{claimReply: unnamedClaim(exp)}
	srv := keyGateway(t, adaUser(), nil, items, nil)
	path := "/api/work/" + workItemID + "/claim"

	for _, body := range []string{`{"role":"builder"}`, `{"role":"builder","agent":null}`} {
		items.claimAgent = strPtr("stale")
		resp := keyCall(t, srv, http.MethodPost, path, body, "", "assemble", "sess")
		raw := readBody(t, resp)
		if resp.StatusCode != http.StatusOK || items.claimAgent != nil {
			t.Fatalf("%s %d agent %v %s", body, resp.StatusCode, items.claimAgent, raw)
		}
		assertClaimAgentNull(t, raw)
	}

	keySrv := keyGateway(t, keyAccounts(), nil, items, nil)
	resp := keyCall(t, keySrv, http.MethodPost, path, `{"role":"builder"}`, bearer(apiKeySecret), "", "")
	raw := readBody(t, resp)
	if resp.StatusCode != http.StatusOK || items.claimAgent != nil || items.claimUser != apiOwner {
		t.Fatalf("key omitted %d agent %v user %s %s", resp.StatusCode, items.claimAgent, items.claimUser, raw)
	}
	assertClaimAgentNull(t, raw)
}

func TestClaimAgentSerializedOnReads(t *testing.T) {
	when := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	exp := time.Date(2026, 12, 13, 14, 30, 0, 0, time.UTC)
	station := workStationID
	named := namedClaim(exp)
	plain := unnamedClaim(exp)
	claimed := board.Item{
		ID: "claimed", Title: "Claimed", CreatedBy: "Ada", CreatedAt: when, StationID: &station,
		Status: "in_progress", StatusChangedAt: when, Claim: &named,
	}
	plainItem := board.Item{
		ID: "plain", Title: "Plain", CreatedBy: "Ada", CreatedAt: when, StationID: &station,
		Status: "in_progress", StatusChangedAt: when, Claim: &plain,
	}
	items := &fakeBoard{
		items:    []board.Item{claimed, plainItem},
		userIDs:  []string{"user-ada", "user-ada"},
		getReply: &claimed,
		workEntries: []board.WorkEntry{{
			Item: claimed, Station: board.WorkStation{ID: station, Name: "Spec", Artifact: "Spec page"},
			Instructions: board.WorkInstructions{Guidelines: "Write the spec.", Role: "builder"},
			Claim:        &named,
		}, {
			Item: plainItem, Station: board.WorkStation{ID: station, Name: "Spec", Artifact: "Spec page"},
			Instructions: board.WorkInstructions{Guidelines: "Write the spec.", Role: "builder"},
			Claim:        &plain,
		}},
	}
	srv := keyGateway(t, adaUser(), nil, items, nil)

	resp := keyCall(t, srv, http.MethodGet, "/api/items", "", "", "", "sess")
	raw := readBody(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list %d %s", resp.StatusCode, raw)
	}
	assertItemClaimAgent(t, raw, "claimed", claimAgentID, claimAgentName)
	assertItemClaimAgentNull(t, raw, "plain")

	resp = keyCall(t, srv, http.MethodGet, "/api/items/claimed", "", "", "", "sess")
	raw = readBody(t, resp)
	if resp.StatusCode != http.StatusOK || !strings.Contains(raw, `"agent":{"id":"`+claimAgentID+`","name":"`+claimAgentName+`"}`) {
		t.Fatalf("detail %d %s", resp.StatusCode, raw)
	}

	items.getReply = &plainItem
	resp = keyCall(t, srv, http.MethodGet, "/api/items/plain", "", "", "", "sess")
	raw = readBody(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("plain detail %d %s", resp.StatusCode, raw)
	}
	assertClaimAgentNull(t, raw)

	resp = keyCall(t, srv, http.MethodGet, "/api/work?role=builder", "", "", "", "sess")
	raw = readBody(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("work %d %s", resp.StatusCode, raw)
	}
	assertWorkClaimAgents(t, raw)
}

func TestLineSummaryWorkingAgent(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	live := now.Add(20 * time.Minute)
	from := stationFrom
	named := namedClaim(live)
	plain := unnamedClaim(live)
	items := withUsers(&fakeBoard{items: []board.Item{
		{ID: "n42", Number: 42, StationID: &from, Status: "in_progress", Claim: &named},
		{ID: "n43", Number: 43, StationID: &from, Status: "in_progress", Claim: &plain},
	}})
	srv := clockGateway(t, now, adaUser(), &fakeStations{rows: summaryStations()[:1]}, items)
	got, raw := readSummary(t, srv)
	if len(got.Stations) != 1 || len(got.Stations[0].Working) != 2 {
		t.Fatalf("working %s", raw)
	}
	if got.Stations[0].Counts.InProgress != 2 {
		t.Fatalf("counts %+v %s", got.Stations[0].Counts, raw)
	}
	first, second := got.Stations[0].Working[0], got.Stations[0].Working[1]
	if first.ItemNumber != 42 || first.Agent == nil || first.Agent.Id != claimAgentID || first.Agent.Name != claimAgentName {
		t.Fatalf("named %+v %s", first, raw)
	}
	if second.ItemNumber != 43 || second.Agent != nil || !strings.Contains(raw, `"agent":null`) {
		t.Fatalf("unnamed %+v %s", second, raw)
	}
	if !strings.Contains(raw, `"agent":{"id":"`+claimAgentID+`","name":"`+claimAgentName+`"}`) {
		t.Fatalf("wire %s", raw)
	}
}

func TestClaimAgentContractOptional(t *testing.T) {
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("caller")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", "..", "..", ".."))
	yaml, err := os.ReadFile(filepath.Join(root, "api", "gateway.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(yaml)
	claim := schemaBlock(t, text, "Claim:")
	worker := schemaBlock(t, text, "LineWorker:")
	if strings.Contains(claimRequired(claim), "agent") || strings.Contains(claimRequired(worker), "agent") {
		t.Fatalf("agent listed required\n%s\n%s", claim, worker)
	}
	if !strings.Contains(claim, "agent:") || !strings.Contains(worker, "agent:") || !strings.Contains(claim, `- type: "null"`) || !strings.Contains(worker, `- type: "null"`) {
		t.Fatalf("agent not nullable\n%s\n%s", claim, worker)
	}
	schema, err := os.ReadFile(filepath.Join(root, "web", "src", "lib", "api", "schema.d.ts"))
	if err != nil {
		t.Fatal(err)
	}
	got := string(schema)
	if !strings.Contains(got, `agent?: components["schemas"]["AgentRef"] | null;`) {
		t.Fatal("generated Claim and LineWorker types must keep agent optional and nullable")
	}
	if strings.Count(got, `agent?: components["schemas"]["AgentRef"] | null;`) < 2 {
		t.Fatal("agent optional on both Claim and LineWorker")
	}
}

func TestClaimAgentBoardErrors(t *testing.T) {
	items := &fakeBoard{}
	srv := keyGateway(t, adaUser(), nil, items, nil)
	path := "/api/work/" + workItemID + "/claim"
	cases := []struct {
		body, code, msg string
		status          int
		err             error
	}{
		{`{"role":"builder","agent":"NoSuch"}`, "invalid_request", "unknown agent", http.StatusBadRequest, &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "unknown agent"}},
		{`{"role":"builder","agent":""}`, "invalid_request", "agent name is empty", http.StatusBadRequest, &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "agent name is empty"}},
		{`{"role":"builder","agent":"Proposal writer"}`, "already_claimed", "item is claimed by someone else", http.StatusConflict, &board.APIError{Status: http.StatusConflict, Code: "already_claimed", Message: "item is claimed by someone else"}},
		{`{"role":"builder","agent":"Proposal writer"}`, "already_claimed", "item is claimed as another agent", http.StatusConflict, &board.APIError{Status: http.StatusConflict, Code: "already_claimed", Message: "item is claimed as another agent"}},
	}
	for _, tc := range cases {
		items.claimErr = tc.err
		resp := keyCall(t, srv, http.MethodPost, path, tc.body, "", "assemble", "sess")
		if resp.StatusCode != tc.status {
			resp.Body.Close()
			t.Fatalf("%s %d", tc.body, resp.StatusCode)
		}
		assertExactError(t, resp, tc.code, tc.msg)
	}
}

func TestNamedAgentClaimReleaseAndLiveUpdate(t *testing.T) {
	exp := time.Date(2026, 12, 13, 14, 30, 0, 0, time.UTC)
	items := &fakeBoard{claimReply: namedClaim(exp)}
	at := time.Date(2026, 12, 13, 15, 4, 5, 0, time.UTC)
	feed := &fnFeed{fn: script(
		board.ChangePage{Next: 7},
		board.ChangePage{Changes: []board.Change{{Seq: 8, Kind: "item.changed", ItemID: workItemID, At: at}}, Next: 8},
	)}
	srv, hub := claimEventGateway(t, items, feed)
	hub.SetIntervals(time.Hour, time.Hour)
	hub.SetWait(blockWait)
	body := openStream(t, srv, "sess", "", nil)
	frames := readFrames(body)
	if got := mustFrame(t, frames, time.Second); got != "retry: 3000\n" {
		t.Fatalf("retry %q", got)
	}

	path := "/api/work/" + workItemID + "/claim"
	resp := keyCall(t, srv, http.MethodPost, path, `{"role":"builder","agent":"Proposal writer"}`, "", "assemble", "sess")
	raw := readBody(t, resp)
	assertNamedClaim(t, resp.StatusCode, raw, exp)

	resp = keyCall(t, srv, http.MethodDelete, path, "", "", "assemble", "sess")
	if released := readBody(t, resp); resp.StatusCode != http.StatusNoContent || released != "" || items.releaseItem != workItemID || items.releaseUser != "user-ada" {
		t.Fatalf("release %d %q user %s", resp.StatusCode, released, items.releaseUser)
	}
	want := "id: 8\nevent: item.changed\ndata: {\"itemId\":\"" + workItemID + "\",\"stationId\":null,\"at\":\"" + eventAt + "\"}\n"
	if got := mustFrame(t, frames, time.Second); got != want {
		t.Fatalf("frame\n%s\nwant\n%s", got, want)
	}
}

func TestClaimAgentAuthUnchanged(t *testing.T) {
	items := &fakeBoard{claimReply: namedClaim(time.Date(2026, 12, 13, 14, 30, 0, 0, time.UTC))}
	srv := keyGateway(t, keyAccounts(), nil, items, nil)
	path := "/api/work/" + workItemID + "/claim"
	resp := keyCall(t, srv, http.MethodPost, path, `{"role":"builder","agent":"Proposal writer"}`, "", "", "sess")
	if resp.StatusCode != http.StatusForbidden {
		resp.Body.Close()
		t.Fatalf("csrf %d", resp.StatusCode)
	}
	assertExactError(t, resp, "forbidden", "missing X-Requested-With header")
	if items.claimN != 0 {
		t.Fatalf("csrf called board")
	}
	resp = keyCall(t, srv, http.MethodPost, path, `{"role":"builder","agent":"Proposal writer"}`, "", "assemble", "")
	assertExactError(t, resp, "unauthenticated", "authentication required")
}

func claimEventGateway(t *testing.T, items *fakeBoard, feed *fnFeed) (*httptest.Server, *httpapi.EventHub) {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	hub := httpapi.NewEventHub(feed, log)
	h := httpapi.New(&fakeOIDC{}, adaUser(), &fakeStations{}, items, auth.Cookies{
		SessionName: "assemble_session",
		TxnName:     "assemble_oidc",
		Secret:      []byte("0123456789abcdef0123456789abcdef"),
		Secure:      false,
	}, nil, log).WithEvents(hub)
	srv := httptest.NewServer(httpapi.Router(h))
	t.Cleanup(func() {
		hub.Close()
		srv.Close()
	})
	return srv, hub
}

func assertNamedClaim(t *testing.T, status int, raw string, exp time.Time) {
	t.Helper()
	var body httpapi.ClaimResponse
	if status != http.StatusOK || json.Unmarshal([]byte(raw), &body) != nil || body.Claim.Agent == nil || body.Claim.Agent.Id != claimAgentID || body.Claim.Agent.Name != claimAgentName || !body.Claim.ExpiresAt.Equal(exp) {
		t.Fatalf("claim %d %s", status, raw)
	}
	if !strings.Contains(raw, `"agent":{"id":"`+claimAgentID+`","name":"`+claimAgentName+`"}`) {
		t.Fatalf("wire %s", raw)
	}
}

func assertClaimAgentNull(t *testing.T, raw string) {
	t.Helper()
	if !strings.Contains(raw, `"agent":null`) {
		t.Fatalf("agent not null %s", raw)
	}
}

func assertItemClaimAgent(t *testing.T, raw, id, agentID, name string) {
	t.Helper()
	var list httpapi.ItemList
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		t.Fatalf("decode %v %s", err, raw)
	}
	for _, item := range list.Items {
		if item.Id != id {
			continue
		}
		if item.Claim == nil || item.Claim.Agent == nil || item.Claim.Agent.Id != agentID || item.Claim.Agent.Name != name {
			t.Fatalf("item %s claim %+v %s", id, item.Claim, raw)
		}
		return
	}
	t.Fatalf("missing %s %s", id, raw)
}

func assertItemClaimAgentNull(t *testing.T, raw, id string) {
	t.Helper()
	var list struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		t.Fatalf("decode %v %s", err, raw)
	}
	for _, item := range list.Items {
		if item["id"] != id {
			continue
		}
		claim, _ := item["claim"].(map[string]any)
		if claim == nil {
			t.Fatalf("claim missing %s", raw)
		}
		if _, ok := claim["agent"]; !ok || claim["agent"] != nil {
			t.Fatalf("agent %+v %s", claim["agent"], raw)
		}
		return
	}
	t.Fatalf("missing %s %s", id, raw)
}

func assertWorkClaimAgents(t *testing.T, raw string) {
	t.Helper()
	var list struct {
		Work []map[string]any `json:"work"`
	}
	if err := json.Unmarshal([]byte(raw), &list); err != nil || len(list.Work) != 2 {
		t.Fatalf("decode %v %s", err, raw)
	}
	named, _ := list.Work[0]["claim"].(map[string]any)
	plain, _ := list.Work[1]["claim"].(map[string]any)
	agent, _ := named["agent"].(map[string]any)
	if agent["id"] != claimAgentID || agent["name"] != claimAgentName {
		t.Fatalf("named %+v %s", named, raw)
	}
	if _, ok := plain["agent"]; !ok || plain["agent"] != nil {
		t.Fatalf("plain %+v %s", plain, raw)
	}
	itemClaim, _ := list.Work[0]["item"].(map[string]any)
	nested, _ := itemClaim["claim"].(map[string]any)
	nestedAgent, _ := nested["agent"].(map[string]any)
	if nestedAgent["id"] != claimAgentID {
		t.Fatalf("item claim %+v %s", nested, raw)
	}
}

func schemaBlock(t *testing.T, yaml, name string) string {
	t.Helper()
	start := strings.Index(yaml, "\n    "+name+"\n")
	if start < 0 {
		t.Fatalf("missing %s", name)
	}
	rest := yaml[start+1:]
	lines := strings.Split(rest, "\n")
	var b strings.Builder
	b.WriteString(lines[0])
	for _, line := range lines[1:] {
		if strings.HasPrefix(line, "    ") && !strings.HasPrefix(line, "     ") && strings.HasSuffix(strings.TrimSpace(line), ":") {
			break
		}
		b.WriteByte('\n')
		b.WriteString(line)
	}
	return b.String()
}

func claimRequired(block string) string {
	start := strings.Index(block, "required:")
	if start < 0 {
		return ""
	}
	rest := block[start:]
	end := strings.Index(rest, "properties:")
	if end < 0 {
		return rest
	}
	return rest[:end]
}

func strPtr(s string) *string { return &s }
