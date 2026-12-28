package httpapi_test

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/gateway/internal/board"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/httpapi" // pragma: allowlist secret
)

const (
	writerAgentID   = "7a10aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	writerAgentName = "Proposal writer"
	checkerAgentID  = "51d0aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	checkerAgent    = "Size checker"
)

func writerAgent() *board.AgentRef {
	return &board.AgentRef{ID: writerAgentID, Name: writerAgentName}
}

func checkerAgentRef() *board.AgentRef {
	return &board.AgentRef{ID: checkerAgentID, Name: checkerAgent}
}

func namedArtifact(when time.Time, agent *board.AgentRef, inspections []board.Inspection) board.Artifact {
	if inspections == nil {
		inspections = []board.Inspection{}
	}
	return board.Artifact{
		Version: 2, StationID: stationA, Type: "text", Status: "current",
		Content: "# Draft", CreatedBy: "Ada Lovelace", CreatedAt: when,
		Inspections: inspections, Agent: agent,
	}
}

func TestSubmitArtifactForwardsNamedAgent(t *testing.T) {
	when := time.Date(2026, 12, 28, 8, 0, 0, 0, time.UTC)
	reply := namedArtifact(when, writerAgent(), nil)
	items := &fakeBoard{submitReply: &reply}
	path := artifactPath(artifactID)
	body := `{"content":"# Draft","agent":"Proposal writer"}`

	session := artifactServer(t, adaUser(), items, nil)
	resp := keyCall(t, session, http.MethodPost, path, body, "", "assemble", "sess")
	raw := readBody(t, resp)
	assertNamedArtifactAgent(t, resp.StatusCode, http.StatusCreated, raw, writerAgentID, writerAgentName)
	if items.submitIn.Agent == nil || *items.submitIn.Agent != "Proposal writer" || items.submitIn.UserID != "user-ada" || items.submitIn.Content != "# Draft" {
		t.Fatalf("session agent %v user %s content %q", items.submitIn.Agent, items.submitIn.UserID, items.submitIn.Content)
	}

	items.submitIn = board.NewArtifact{}
	keySrv := keyGateway(t, keyAccounts(), nil, items, nil)
	resp = keyCall(t, keySrv, http.MethodPost, path, body, bearer(apiKeySecret), "", "")
	raw = readBody(t, resp)
	assertNamedArtifactAgent(t, resp.StatusCode, http.StatusCreated, raw, writerAgentID, writerAgentName)
	if items.submitIn.Agent == nil || *items.submitIn.Agent != "Proposal writer" || items.submitIn.UserID != apiOwner {
		t.Fatalf("key agent %v user %s", items.submitIn.Agent, items.submitIn.UserID)
	}

	spaced := "  Proposal writer "
	resp = keyCall(t, session, http.MethodPost, path, `{"content":"# Draft","agent":"  Proposal writer "}`, "", "assemble", "sess")
	raw = readBody(t, resp)
	assertNamedArtifactAgent(t, resp.StatusCode, http.StatusCreated, raw, writerAgentID, writerAgentName)
	if items.submitIn.Agent == nil || *items.submitIn.Agent != spaced {
		t.Fatalf("unchanged %v", items.submitIn.Agent)
	}
}

func TestSubmitArtifactOmitsDefaultAgent(t *testing.T) {
	when := time.Date(2026, 12, 28, 8, 0, 0, 0, time.UTC)
	reply := namedArtifact(when, nil, nil)
	items := &fakeBoard{submitReply: &reply}
	srv := artifactServer(t, adaUser(), items, nil)
	path := artifactPath(artifactID)

	for _, body := range []string{`{"content":"# Draft"}`, `{"content":"# Draft","agent":null}`} {
		items.submitIn.Agent = strPtr("stale")
		resp := keyCall(t, srv, http.MethodPost, path, body, "", "assemble", "sess")
		raw := readBody(t, resp)
		if resp.StatusCode != http.StatusCreated || items.submitIn.Agent != nil {
			t.Fatalf("%s %d agent %v %s", body, resp.StatusCode, items.submitIn.Agent, raw)
		}
		if !strings.Contains(raw, `"createdBy":"Ada Lovelace"`) || !strings.Contains(raw, `"agent":null`) {
			t.Fatalf("createdBy or agent %s", raw)
		}
	}

	keySrv := keyGateway(t, keyAccounts(), nil, items, nil)
	resp := keyCall(t, keySrv, http.MethodPost, path, `{"content":"# Draft"}`, bearer(apiKeySecret), "", "")
	raw := readBody(t, resp)
	if resp.StatusCode != http.StatusCreated || items.submitIn.Agent != nil || items.submitIn.UserID != apiOwner {
		t.Fatalf("key omitted %d agent %v user %s %s", resp.StatusCode, items.submitIn.Agent, items.submitIn.UserID, raw)
	}
	if !strings.Contains(raw, `"agent":null`) {
		t.Fatalf("key agent %s", raw)
	}
}

func TestSubmitArtifactAlreadyClaimed(t *testing.T) {
	items := &fakeBoard{submitErr: &board.APIError{Status: http.StatusConflict, Code: "already_claimed", Message: "item is claimed by someone else"}}
	srv := artifactServer(t, adaUser(), items, nil)
	resp := keyCall(t, srv, http.MethodPost, artifactPath(artifactID), `{"content":"# Draft"}`, "", "assemble", "sess")
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("status %d", resp.StatusCode)
	}
	assertExactError(t, resp, "already_claimed", "item is claimed by someone else")

	items.submitErr = &board.APIError{Status: http.StatusConflict, Code: "already_claimed", Message: "item is claimed as another agent"}
	resp = keyCall(t, srv, http.MethodPost, artifactPath(artifactID), `{"content":"# Draft","agent":"Proposal writer"}`, "", "assemble", "sess")
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("named %d", resp.StatusCode)
	}
	assertExactError(t, resp, "already_claimed", "item is claimed as another agent")
}

func TestRecordInspectionForwardsNamedAgent(t *testing.T) {
	when := time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)
	reply := namedArtifact(when, writerAgent(), []board.Inspection{{
		By: "Ada Lovelace", UserID: apiOwner, Kind: "agent", Verdict: "pass",
		Findings: []board.Finding{}, At: when, Agent: checkerAgentRef(),
	}})
	items := &fakeBoard{inspectReply: &reply}
	srv := keyGateway(t, keyAccounts(), nil, items, nil)
	body := `{"verdict":"pass","agent":"Size checker"}`
	resp := keyCall(t, srv, http.MethodPost, inspectionPath(artifactID, "2"), body, bearer(apiKeySecret), "", "")
	raw := readBody(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("%d %s", resp.StatusCode, raw)
	}
	if items.inspectIn.Agent == nil || *items.inspectIn.Agent != "Size checker" || items.inspectIn.Kind != "agent" || items.inspectIn.UserID != apiOwner {
		t.Fatalf("forwarded %+v", items.inspectIn)
	}
	if !strings.Contains(raw, `"by":"Ada Lovelace"`) || !strings.Contains(raw, `"kind":"agent"`) {
		t.Fatalf("by or kind %s", raw)
	}
	assertInspectionAgent(t, raw, checkerAgentID, checkerAgent)
	assertNamedArtifactAgent(t, resp.StatusCode, http.StatusOK, raw, writerAgentID, writerAgentName)

	items.inspectIn = board.NewInspection{}
	resp = keyCall(t, srv, http.MethodPost, inspectionPath(artifactID, "2"), `{"verdict":"pass","kind":"agent","agent":"  Size checker "}`, bearer(apiKeySecret), "", "")
	raw = readBody(t, resp)
	if resp.StatusCode != http.StatusOK || items.inspectIn.Agent == nil || *items.inspectIn.Agent != "  Size checker " {
		t.Fatalf("spaced %d agent %v %s", resp.StatusCode, items.inspectIn.Agent, raw)
	}
}

func TestRecordInspectionOmitsDefaultAgent(t *testing.T) {
	when := time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)
	reply := namedArtifact(when, nil, []board.Inspection{{
		By: "Ada Lovelace", UserID: "user-ada", Kind: "human", Verdict: "pass",
		Findings: []board.Finding{}, At: when,
	}})
	items := &fakeBoard{inspectReply: &reply}
	srv := artifactServer(t, adaUser(), items, nil)
	path := inspectionPath(artifactID, "2")

	for _, body := range []string{`{"verdict":"pass"}`, `{"verdict":"pass","agent":null}`} {
		items.inspectIn.Agent = strPtr("stale")
		resp := keyCall(t, srv, http.MethodPost, path, body, "", "assemble", "sess")
		raw := readBody(t, resp)
		if resp.StatusCode != http.StatusOK || items.inspectIn.Agent != nil || items.inspectIn.Kind != "human" {
			t.Fatalf("%s %d agent %v kind %s %s", body, resp.StatusCode, items.inspectIn.Agent, items.inspectIn.Kind, raw)
		}
		if !strings.Contains(raw, `"by":"Ada Lovelace"`) || !strings.Contains(raw, `"agent":null`) {
			t.Fatalf("by or agent %s", raw)
		}
	}

	keySrv := keyGateway(t, keyAccounts(), nil, items, nil)
	items.inspectReply.Inspections[0].Kind = "agent"
	items.inspectReply.Inspections[0].UserID = apiOwner
	resp := keyCall(t, keySrv, http.MethodPost, path, `{"verdict":"pass"}`, bearer(apiKeySecret), "", "")
	raw := readBody(t, resp)
	if resp.StatusCode != http.StatusOK || items.inspectIn.Agent != nil || items.inspectIn.Kind != "agent" || items.inspectIn.UserID != apiOwner {
		t.Fatalf("key omitted %d %+v %s", resp.StatusCode, items.inspectIn, raw)
	}
}

func TestRecordInspectionRejectsBrowserAgent(t *testing.T) {
	items := &fakeBoard{}
	srv := artifactServer(t, adaUser(), items, nil)
	path := inspectionPath(artifactID, "2")
	resp := keyCall(t, srv, http.MethodPost, path, `{"verdict":"pass","agent":"Size checker"}`, "", "assemble", "sess")
	if resp.StatusCode != http.StatusBadRequest || items.inspects != 0 {
		t.Fatalf("named %d inspects %d", resp.StatusCode, items.inspects)
	}
	assertExactError(t, resp, "invalid_request", "agent is not allowed for a browser session")

	resp = keyCall(t, srv, http.MethodPost, path, `{"verdict":"pass","kind":"human","agent":"Size checker"}`, "", "assemble", "sess")
	if resp.StatusCode != http.StatusBadRequest || items.inspects != 0 {
		t.Fatalf("human named %d inspects %d", resp.StatusCode, items.inspects)
	}
	assertExactError(t, resp, "invalid_request", "agent is not allowed for a browser session")

	resp = keyCall(t, srv, http.MethodPost, path, `{"verdict":"pass","kind":"agent"}`, "", "assemble", "sess")
	if resp.StatusCode != http.StatusBadRequest || items.inspects != 0 {
		t.Fatalf("kind %d inspects %d", resp.StatusCode, items.inspects)
	}
	assertExactError(t, resp, "invalid_request", "kind must be human for a browser session")
}

func TestListWorkForwardsAgentFilter(t *testing.T) {
	when := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	station := workStationID
	art := namedArtifact(when, writerAgent(), []board.Inspection{{
		By: "Grace", UserID: "user-grace", Kind: "agent", Verdict: "pass",
		Findings: []board.Finding{}, At: when, Agent: checkerAgentRef(),
	}})
	items := &fakeBoard{workEntries: []board.WorkEntry{{
		Item: board.Item{
			ID: workItemID, Title: "Rate limit", CreatedBy: "Ada", CreatedAt: when,
			StationID: &station, Status: "inspecting", StatusChangedAt: when,
		},
		Station:         board.WorkStation{ID: station, Name: "Spec", Artifact: "Spec page"},
		Instructions:    board.WorkInstructions{Guidelines: "Check it.", Role: "inspector"},
		CurrentArtifact: &art,
	}}}
	srv := keyGateway(t, adaUser(), nil, items, nil)
	resp := keyCall(t, srv, http.MethodGet, "/api/work?role=inspector&agent=Size%20checker", "", "", "", "sess")
	raw := readBody(t, resp)
	if resp.StatusCode != http.StatusOK || items.workRole != "inspector" || items.workAgent == nil || *items.workAgent != "Size checker" || items.workUser != "user-ada" {
		t.Fatalf("%d role %s agent %v user %s %s", resp.StatusCode, items.workRole, items.workAgent, items.workUser, raw)
	}
	var list httpapi.WorkList
	if err := json.Unmarshal([]byte(raw), &list); err != nil || len(list.Work) != 1 || list.Work[0].CurrentArtifact == nil {
		t.Fatalf("decode %v %s", err, raw)
	}
	got := list.Work[0].CurrentArtifact
	if got.Agent == nil || got.Agent.Id != writerAgentID || got.Agent.Name != writerAgentName {
		t.Fatalf("current %+v %s", got.Agent, raw)
	}
	if len(got.Inspections) != 1 || got.Inspections[0].Agent == nil || got.Inspections[0].Agent.Name != checkerAgent {
		t.Fatalf("inspection %+v %s", got.Inspections, raw)
	}

	keySrv := keyGateway(t, keyAccounts(), nil, items, nil)
	resp = keyCall(t, keySrv, http.MethodGet, "/api/work?role=inspector&agent=Size%20checker", "", bearer(apiKeySecret), "", "")
	raw = readBody(t, resp)
	if resp.StatusCode != http.StatusOK || items.workAgent == nil || *items.workAgent != "Size checker" || items.workUser != apiOwner {
		t.Fatalf("key %d agent %v user %s %s", resp.StatusCode, items.workAgent, items.workUser, raw)
	}

	items.workAgent = strPtr("stale")
	resp = keyCall(t, srv, http.MethodGet, "/api/work?role=inspector", "", "", "", "sess")
	raw = readBody(t, resp)
	if resp.StatusCode != http.StatusOK || items.workAgent != nil {
		t.Fatalf("omitted %d agent %v %s", resp.StatusCode, items.workAgent, raw)
	}

	n := items.workN
	resp = keyCall(t, srv, http.MethodGet, "/api/work?role=inspector&agent=Size%20checker&agent=Proposal%20writer", "", "", "", "sess")
	if resp.StatusCode != http.StatusBadRequest || items.workN != n {
		resp.Body.Close()
		t.Fatalf("repeated %d calls %d", resp.StatusCode, items.workN)
	}
	assertExactError(t, resp, "invalid_request", "invalid request")
}

func TestArtifactAgentSerializedOnReads(t *testing.T) {
	when := time.Date(2026, 12, 28, 8, 0, 0, 0, time.UTC)
	plain := board.Inspection{
		By: "Grace", UserID: "user-grace", Kind: "human", Verdict: "pass",
		Findings: []board.Finding{}, At: when,
	}
	named := board.Inspection{
		By: "Ada Lovelace", UserID: "user-ada", Kind: "agent", Verdict: "findings",
		Findings: []board.Finding{{Text: "gap", Severity: "major"}}, At: when, Agent: checkerAgentRef(),
	}
	items := &fakeBoard{
		artList: []board.ArtifactSummary{
			{Version: 2, StationID: stationA, Type: "text", Status: "current", CreatedBy: "Ada", CreatedAt: when, Agent: writerAgent()},
			{Version: 1, StationID: stationA, Type: "text", Status: "superseded", CreatedBy: "Ada", CreatedAt: when},
		},
		artReply: &board.Artifact{
			Version: 2, StationID: stationA, Type: "text", Status: "current", Content: "# Draft",
			CreatedBy: "Ada Lovelace", CreatedAt: when, Inspections: []board.Inspection{plain, named}, Agent: writerAgent(),
		},
	}
	srv := artifactServer(t, adaUser(), items, nil)

	resp := keyCall(t, srv, http.MethodGet, artifactPath(artifactID), "", "", "", "sess")
	raw := readBody(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list %d %s", resp.StatusCode, raw)
	}
	assertListedArtifactAgents(t, raw)

	resp = keyCall(t, srv, http.MethodGet, artifactPath(artifactID)+"/2?stationId="+stationA, "", "", "", "sess")
	raw = readBody(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get %d %s", resp.StatusCode, raw)
	}
	assertNamedArtifactAgent(t, resp.StatusCode, http.StatusOK, raw, writerAgentID, writerAgentName)
	assertInspectionAgents(t, raw)
}

func TestArtifactAgentContractOptional(t *testing.T) {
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
	for _, name := range []string{"Artifact:", "ArtifactSummary:", "Inspection:"} {
		block := schemaBlock(t, text, name)
		if strings.Contains(claimRequired(block), "agent") {
			t.Fatalf("agent listed required on %s\n%s", name, block)
		}
		if !strings.Contains(block, "agent:") || !strings.Contains(block, `- type: "null"`) {
			t.Fatalf("agent not nullable on %s\n%s", name, block)
		}
	}
	if !strings.Contains(text, "name: agent") {
		t.Fatal("GET /api/work must accept agent")
	}
	schema, err := os.ReadFile(filepath.Join(root, "web", "src", "lib", "api", "schema.d.ts"))
	if err != nil {
		t.Fatal(err)
	}
	got := string(schema)
	if strings.Count(got, `agent?: components["schemas"]["AgentRef"] | null;`) < 5 {
		t.Fatal("generated Artifact, ArtifactSummary, Inspection, Claim, and LineWorker types must keep agent optional and nullable")
	}
}

func TestArtifactAgentBoardErrors(t *testing.T) {
	items := &fakeBoard{}
	session := artifactServer(t, adaUser(), items, nil)
	keySrv := keyGateway(t, keyAccounts(), nil, items, nil)

	submitCases := []struct {
		body, code, msg string
		status          int
		err             error
	}{
		{`{"content":"# Draft","agent":"NoSuch"}`, "invalid_request", "unknown agent", http.StatusBadRequest, &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "unknown agent"}},
		{`{"content":"# Draft","agent":""}`, "invalid_request", "agent name is empty", http.StatusBadRequest, &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "agent name is empty"}},
		{`{"content":"# Draft","agent":"Proposal writer"}`, "already_claimed", "item is claimed as another agent", http.StatusConflict, &board.APIError{Status: http.StatusConflict, Code: "already_claimed", Message: "item is claimed as another agent"}},
	}
	for _, tc := range submitCases {
		items.submitErr = tc.err
		resp := keyCall(t, session, http.MethodPost, artifactPath(artifactID), tc.body, "", "assemble", "sess")
		if resp.StatusCode != tc.status {
			resp.Body.Close()
			t.Fatalf("submit %s %d", tc.body, resp.StatusCode)
		}
		assertExactError(t, resp, tc.code, tc.msg)
	}

	inspectCases := []struct {
		body, code, msg string
		status          int
		err             error
	}{
		{`{"verdict":"pass","agent":"NoSuch"}`, "invalid_request", "unknown agent", http.StatusBadRequest, &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "unknown agent"}},
		{`{"verdict":"pass","agent":""}`, "invalid_request", "agent name is empty", http.StatusBadRequest, &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "agent name is empty"}},
		{`{"verdict":"pass","kind":"human","agent":"Size checker"}`, "invalid_request", "agent is only allowed when kind is agent", http.StatusBadRequest, &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "agent is only allowed when kind is agent"}},
		{`{"verdict":"pass","agent":"Size checker"}`, "already_claimed", "item is claimed as another agent", http.StatusConflict, &board.APIError{Status: http.StatusConflict, Code: "already_claimed", Message: "item is claimed as another agent"}},
	}
	for _, tc := range inspectCases {
		items.inspectErr = tc.err
		resp := keyCall(t, keySrv, http.MethodPost, inspectionPath(artifactID, "2"), tc.body, bearer(apiKeySecret), "", "")
		if resp.StatusCode != tc.status {
			resp.Body.Close()
			t.Fatalf("inspect %s %d", tc.body, resp.StatusCode)
		}
		assertExactError(t, resp, tc.code, tc.msg)
	}

	workCases := []struct {
		query, code, msg string
		err              error
	}{
		{"role=inspector&agent=NoSuch", "invalid_request", "unknown agent", &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "unknown agent"}},
		{"role=inspector&agent=", "invalid_request", "agent name is empty", &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "agent name is empty"}},
		{"role=builder&agent=Writer", "invalid_request", "agent is not allowed for builder role", &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "agent is not allowed for builder role"}},
		{"role=inspector&agent=Size%20checker", "already_claimed", "item is claimed by someone else", &board.APIError{Status: http.StatusConflict, Code: "already_claimed", Message: "item is claimed by someone else"}},
	}
	for _, tc := range workCases {
		items.workErr = tc.err
		resp := keyCall(t, session, http.MethodGet, "/api/work?"+tc.query, "", "", "", "sess")
		want := http.StatusBadRequest
		if tc.code == "already_claimed" {
			want = http.StatusConflict
		}
		if resp.StatusCode != want {
			resp.Body.Close()
			t.Fatalf("work %s %d", tc.query, resp.StatusCode)
		}
		assertExactError(t, resp, tc.code, tc.msg)
	}
}

func TestArtifactAgentAuthUnchanged(t *testing.T) {
	items := &fakeBoard{}
	srv := keyGateway(t, keyAccounts(), nil, items, nil)
	resp := keyCall(t, srv, http.MethodPost, artifactPath(artifactID), `{"content":"# Draft","agent":"Proposal writer"}`, "", "", "sess")
	if resp.StatusCode != http.StatusForbidden || items.submits != 0 {
		resp.Body.Close()
		t.Fatalf("csrf %d submits %d", resp.StatusCode, items.submits)
	}
	assertExactError(t, resp, "forbidden", "missing X-Requested-With header")

	resp = keyCall(t, srv, http.MethodPost, inspectionPath(artifactID, "2"), `{"verdict":"pass","agent":"Size checker"}`, "", "assemble", "")
	if items.inspects != 0 {
		resp.Body.Close()
		t.Fatalf("inspect called")
	}
	assertExactError(t, resp, "unauthenticated", "authentication required")

	resp = keyCall(t, srv, http.MethodGet, "/api/work?role=inspector&agent=Size%20checker", "", "", "", "")
	if items.workN != 0 {
		resp.Body.Close()
		t.Fatalf("work called")
	}
	assertExactError(t, resp, "unauthenticated", "authentication required")
}

func assertNamedArtifactAgent(t *testing.T, status, want int, raw, id, name string) {
	t.Helper()
	var art httpapi.Artifact
	if status != want || json.Unmarshal([]byte(raw), &art) != nil || art.Agent == nil || art.Agent.Id != id || art.Agent.Name != name {
		t.Fatalf("artifact %d %s", status, raw)
	}
	if !strings.Contains(raw, `"agent":{"id":"`+id+`","name":"`+name+`"}`) {
		t.Fatalf("wire %s", raw)
	}
}

func assertInspectionAgent(t *testing.T, raw, id, name string) {
	t.Helper()
	var art httpapi.Artifact
	if json.Unmarshal([]byte(raw), &art) != nil || len(art.Inspections) != 1 || art.Inspections[0].Agent == nil || art.Inspections[0].Agent.Id != id || art.Inspections[0].Agent.Name != name {
		t.Fatalf("inspection %s", raw)
	}
}

func assertListedArtifactAgents(t *testing.T, raw string) {
	t.Helper()
	var list struct {
		Artifacts []map[string]any `json:"artifacts"`
	}
	if err := json.Unmarshal([]byte(raw), &list); err != nil || len(list.Artifacts) != 2 {
		t.Fatalf("decode %v %s", err, raw)
	}
	named, _ := list.Artifacts[0]["agent"].(map[string]any)
	if named["id"] != writerAgentID || named["name"] != writerAgentName {
		t.Fatalf("named %+v %s", list.Artifacts[0]["agent"], raw)
	}
	if _, ok := list.Artifacts[1]["agent"]; !ok || list.Artifacts[1]["agent"] != nil {
		t.Fatalf("plain %+v %s", list.Artifacts[1]["agent"], raw)
	}
}

func assertInspectionAgents(t *testing.T, raw string) {
	t.Helper()
	var art struct {
		Inspections []map[string]any `json:"inspections"`
	}
	if err := json.Unmarshal([]byte(raw), &art); err != nil || len(art.Inspections) != 2 {
		t.Fatalf("decode %v %s", err, raw)
	}
	if _, ok := art.Inspections[0]["agent"]; !ok || art.Inspections[0]["agent"] != nil {
		t.Fatalf("plain %+v %s", art.Inspections[0]["agent"], raw)
	}
	named, _ := art.Inspections[1]["agent"].(map[string]any)
	if named["id"] != checkerAgentID || named["name"] != checkerAgent {
		t.Fatalf("named %+v %s", art.Inspections[1]["agent"], raw)
	}
	if art.Inspections[0]["by"] != "Grace" || art.Inspections[1]["by"] != "Ada Lovelace" {
		t.Fatalf("by %+v", art.Inspections)
	}
}
