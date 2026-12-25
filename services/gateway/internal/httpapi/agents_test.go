package httpapi_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/pkg/inproc"                                    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/accounts"            // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/auth"                // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/httpapi"             // pragma: allowlist secret
	gwstations "github.com/Izmno/assemble/services/gateway/internal/stations" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/stations"                             // pragma: allowlist secret
)

func TestListAgentsEmptyAndPopulated(t *testing.T) {
	srv := newLineGateway(t)
	if rows := getAgents(t, srv); len(rows) != 0 {
		t.Fatalf("empty %#v", rows)
	}
	created := postAgent(t, srv, `{"name":"Writer","instructions":"draft"}`, http.StatusCreated)
	if created["name"] != "Writer" || created["instructions"] != "draft" || created["revision"] != 1.0 {
		t.Fatalf("created %#v", created)
	}
	rows := getAgents(t, srv)
	if len(rows) != 1 || rows[0]["id"] != created["id"] || rows[0]["name"] != "Writer" {
		t.Fatalf("list %#v", rows)
	}
	for _, key := range []string{"id", "name", "instructions", "revision", "updatedAt"} {
		if rows[0][key] == nil || rows[0][key] == "" {
			t.Fatalf("missing %s in %#v", key, rows[0])
		}
	}
}

func TestCreateAndUpdateAgentEndToEnd(t *testing.T) {
	env := newLine(t, nil)
	created := postAgent(t, env.srv, `{"name":"Writer"}`, http.StatusCreated)
	if created["instructions"] != "" || created["revision"] != 1.0 {
		t.Fatalf("created %#v", created)
	}
	id := created["id"].(string)
	updated := patchAgent(t, env.srv, id, `{"revision":1,"name":"Lead","instructions":"edit"}`, http.StatusOK)
	if updated["name"] != "Lead" || updated["instructions"] != "edit" || updated["revision"] != 2.0 {
		t.Fatalf("updated %#v", updated)
	}
	cleared := patchAgent(t, env.srv, id, `{"revision":2,"instructions":null}`, http.StatusOK)
	if cleared["instructions"] != "" || cleared["revision"] != 3.0 || cleared["name"] != "Lead" {
		t.Fatalf("cleared %#v", cleared)
	}
}

func TestUpdateAgentForwardsCallerIdentity(t *testing.T) {
	tap := &agentUserTap{next: stations.MemoryHandler()}
	client := gwstations.NewWithClient(inproc.BaseURL, inproc.Client(tap))
	h := httpapi.New(&fakeOIDC{}, &fakeAccounts{
		user: accounts.User{ID: "user-1", Email: "ada@example.com", DisplayName: "Ada", CreatedAt: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)},
	}, client, &lineBoard{}, auth.Cookies{
		SessionName: "assemble_session",
		TxnName:     "assemble_oidc",
		Secret:      []byte("0123456789abcdef0123456789abcdef"),
		Secure:      false,
	}, nil, nil)
	srv := httptest.NewServer(httpapi.Router(h))
	t.Cleanup(srv.Close)

	created := postAgent(t, srv, `{"name":"Writer","instructions":"old"}`, http.StatusCreated)
	id := created["id"].(string)
	updated := patchAgent(t, srv, id, `{"revision":1,"instructions":"Do X"}`, http.StatusOK)
	if updated["instructions"] != "Do X" {
		t.Fatalf("updated %#v", updated)
	}
	if tap.user != "user-1" {
		t.Fatalf("X-User-Id %q", tap.user)
	}
}

func TestAgentsRequireSessionAndCSRF(t *testing.T) {
	srv := newLineGateway(t)
	noSession := postAgentRaw(t, srv, `{"name":"Writer"}`, false, true)
	if noSession.StatusCode != http.StatusUnauthorized {
		noSession.Body.Close()
		t.Fatalf("no session %d", noSession.StatusCode)
	}
	assertErrorCode(t, noSession, "unauthenticated")

	noHeader := postAgentRaw(t, srv, `{"name":"Writer"}`, true, false)
	if noHeader.StatusCode != http.StatusForbidden {
		noHeader.Body.Close()
		t.Fatalf("no header %d", noHeader.StatusCode)
	}
	assertErrorCode(t, noHeader, "forbidden")

	unauthNoCSRF := postAgentRaw(t, srv, `{"name":"Writer"}`, false, false)
	if unauthNoCSRF.StatusCode != http.StatusUnauthorized {
		unauthNoCSRF.Body.Close()
		t.Fatalf("unauth no csrf %d", unauthNoCSRF.StatusCode)
	}
	assertErrorCode(t, unauthNoCSRF, "unauthenticated")

	getReq, err := http.NewRequest(http.MethodGet, srv.URL+"/api/agents", nil)
	if err != nil {
		t.Fatal(err)
	}
	getResp, err := http.DefaultClient.Do(getReq)
	if err != nil {
		t.Fatal(err)
	}
	if getResp.StatusCode != http.StatusUnauthorized {
		getResp.Body.Close()
		t.Fatalf("get %d", getResp.StatusCode)
	}
	assertErrorCode(t, getResp, "unauthenticated")

	created := postAgent(t, srv, `{"name":"Writer"}`, http.StatusCreated)
	id := created["id"].(string)
	patchNoCSRF := patchAgentRaw(t, srv, id, `{"revision":1,"name":"Lead"}`, true, false)
	if patchNoCSRF.StatusCode != http.StatusForbidden {
		patchNoCSRF.Body.Close()
		t.Fatalf("patch no csrf %d", patchNoCSRF.StatusCode)
	}
	assertErrorCode(t, patchNoCSRF, "forbidden")

	patchNoSession := patchAgentRaw(t, srv, id, `{"revision":1,"name":"Lead"}`, false, true)
	if patchNoSession.StatusCode != http.StatusUnauthorized {
		patchNoSession.Body.Close()
		t.Fatalf("patch no session %d", patchNoSession.StatusCode)
	}
	assertErrorCode(t, patchNoSession, "unauthenticated")
}

func TestAPIKeyAgentsIgnoreCSRF(t *testing.T) {
	srv := newKeyLine(t)
	createdResp := keyCall(t, srv, http.MethodPost, "/api/agents", `{"name":"Writer","instructions":"go"}`, bearer(apiKeySecret), "", "")
	created := readJSON(t, createdResp, http.StatusCreated)
	id := created["id"].(string)
	listResp := keyCall(t, srv, http.MethodGet, "/api/agents", "", bearer(apiKeySecret), "", "")
	listed := readJSON(t, listResp, http.StatusOK)
	agents, _ := listed["agents"].([]any)
	if len(agents) != 1 {
		t.Fatalf("list %#v", listed)
	}
	patchedResp := keyCall(t, srv, http.MethodPatch, "/api/agents/"+id, `{"revision":1,"name":"Lead"}`, bearer(apiKeySecret), "nope", "")
	patched := readJSON(t, patchedResp, http.StatusOK)
	if patched["name"] != "Lead" || patched["revision"] != 2.0 {
		t.Fatalf("patched %#v", patched)
	}
}

func TestAgentUnknownFieldsAndInvalidJSON(t *testing.T) {
	srv := newLineGateway(t)
	bodies := []string{
		`not json`,
		`null`,
		`[]`,
		`{"name":"Writer","nope":true}`,
		`{"name":"Writer"}{"name":"Other"}`,
	}
	for _, body := range bodies {
		resp := postAgentRaw(t, srv, body, true, true)
		if resp.StatusCode != http.StatusBadRequest {
			resp.Body.Close()
			t.Fatalf("create body %s status %d", body, resp.StatusCode)
		}
		assertErrorCode(t, resp, "invalid_request")
	}
	created := postAgent(t, srv, `{"name":"Writer"}`, http.StatusCreated)
	id := created["id"].(string)
	for _, body := range []string{
		`not json`,
		`{"revision":1,"workerId":"x"}`,
		`{"revision":1,"name":"Lead"} trailing`,
	} {
		resp := patchAgentRaw(t, srv, id, body, true, true)
		if resp.StatusCode != http.StatusBadRequest {
			resp.Body.Close()
			t.Fatalf("patch body %s status %d", body, resp.StatusCode)
		}
		assertErrorCode(t, resp, "invalid_request")
	}
}

func TestAgentErrorsPassThrough(t *testing.T) {
	srv := newLineGateway(t)
	postAgent(t, srv, `{"name":"Writer"}`, http.StatusCreated)
	dup := postAgentRaw(t, srv, `{"name":"writer"}`, true, true)
	if dup.StatusCode != http.StatusConflict {
		dup.Body.Close()
		t.Fatalf("dup %d", dup.StatusCode)
	}
	assertErrorCode(t, dup, "name_taken")

	bad := postAgentRaw(t, srv, `{"name":""}`, true, true)
	if bad.StatusCode != http.StatusBadRequest {
		bad.Body.Close()
		t.Fatalf("bad name %d", bad.StatusCode)
	}
	assertErrorCode(t, bad, "invalid_request")

	created := postAgent(t, srv, `{"name":"Lead"}`, http.StatusCreated)
	id := created["id"].(string)
	stale := patchAgentRaw(t, srv, id, `{"revision":9,"name":"Lead"}`, true, true)
	if stale.StatusCode != http.StatusConflict {
		stale.Body.Close()
		t.Fatalf("stale %d", stale.StatusCode)
	}
	assertErrorCode(t, stale, "revision_conflict")

	missing := patchAgentRaw(t, srv, "00000000-0000-4000-8000-000000000000", `{"revision":1,"name":"Ghost"}`, true, true)
	if missing.StatusCode != http.StatusNotFound {
		missing.Body.Close()
		t.Fatalf("missing %d", missing.StatusCode)
	}
	assertErrorCode(t, missing, "not_found")
}

func TestAgentUpstreamFailures(t *testing.T) {
	line := &fakeStations{
		listAgentsErr:  errors.New("stations down"),
		createAgentErr: &gwstations.APIError{Status: http.StatusInternalServerError, Code: "internal", Message: "boom"},
		updateAgentErr: errors.New("connection refused"),
	}
	srv := keyGateway(t, adaUser(), line, &fakeBoard{}, nil)

	list := keyCall(t, srv, http.MethodGet, "/api/agents", "", "", "", "sess")
	if list.StatusCode != http.StatusInternalServerError {
		list.Body.Close()
		t.Fatalf("list %d", list.StatusCode)
	}
	assertErrorCode(t, list, "internal")

	create := keyCall(t, srv, http.MethodPost, "/api/agents", `{"name":"Writer"}`, "", "assemble", "sess")
	if create.StatusCode != http.StatusInternalServerError {
		create.Body.Close()
		t.Fatalf("create %d", create.StatusCode)
	}
	assertErrorCode(t, create, "internal")

	update := keyCall(t, srv, http.MethodPatch, "/api/agents/a1", `{"revision":1,"name":"Lead"}`, "", "assemble", "sess")
	if update.StatusCode != http.StatusInternalServerError {
		update.Body.Close()
		t.Fatalf("update %d", update.StatusCode)
	}
	assertErrorCode(t, update, "internal")
}

func TestAgentPassThroughFromFake(t *testing.T) {
	line := &fakeStations{
		createAgentErr: &gwstations.APIError{Status: http.StatusConflict, Code: "name_taken", Message: "an agent with this name already exists"},
		updateAgentErr: &gwstations.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "agent not found"},
	}
	srv := keyGateway(t, adaUser(), line, &fakeBoard{}, nil)
	create := keyCall(t, srv, http.MethodPost, "/api/agents", `{"name":"Writer"}`, "", "assemble", "sess")
	if create.StatusCode != http.StatusConflict {
		create.Body.Close()
		t.Fatalf("create %d", create.StatusCode)
	}
	assertErrorCode(t, create, "name_taken")

	line.updateAgentErr = &gwstations.APIError{Status: http.StatusConflict, Code: "revision_conflict", Message: "the agent was changed"}
	stale := keyCall(t, srv, http.MethodPatch, "/api/agents/a1", `{"revision":1}`, "", "assemble", "sess")
	if stale.StatusCode != http.StatusConflict {
		stale.Body.Close()
		t.Fatalf("stale %d", stale.StatusCode)
	}
	assertErrorCode(t, stale, "revision_conflict")

	line.updateAgentErr = &gwstations.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "invalid request"}
	bad := keyCall(t, srv, http.MethodPatch, "/api/agents/a1", `{"revision":1}`, "", "assemble", "sess")
	if bad.StatusCode != http.StatusBadRequest {
		bad.Body.Close()
		t.Fatalf("bad %d", bad.StatusCode)
	}
	assertErrorCode(t, bad, "invalid_request")
}

func TestListAgentsHandlesLargePayload(t *testing.T) {
	instructions := strings.Repeat("é", 10000)
	rows := make([]gwstations.Agent, 0, 100)
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	for i := 0; i < 100; i++ {
		rows = append(rows, gwstations.Agent{
			ID:           "00000000-0000-4000-8000-" + pad12(i),
			Name:         "Agent-" + pad3(i),
			Instructions: instructions,
			Revision:     1,
			UpdatedAt:    now,
		})
	}
	line := &fakeStations{agents: rows}
	srv := keyGateway(t, adaUser(), line, &fakeBoard{}, nil)
	resp := keyCall(t, srv, http.MethodGet, "/api/agents", "", "", "", "sess")
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d %s", resp.StatusCode, raw)
	}
	var out struct {
		Agents []map[string]any `json:"agents"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Agents) != 100 {
		t.Fatalf("len %d", len(out.Agents))
	}
	for i, row := range out.Agents {
		if row["instructions"] != instructions || row["name"] != rows[i].Name {
			t.Fatalf("row %d truncated or changed", i)
		}
	}
}

func TestUpdateAgentRecordsCallerOnFake(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	line := &fakeStations{
		updateAgent: gwstations.Agent{ID: "a1", Name: "Lead", Instructions: "go", Revision: 2, UpdatedAt: now},
	}
	srv := keyGateway(t, adaUser(), line, &fakeBoard{}, nil)
	resp := keyCall(t, srv, http.MethodPatch, "/api/agents/a1", `{"revision":1,"name":"Lead"}`, "", "assemble", "sess")
	got := readJSON(t, resp, http.StatusOK)
	if got["name"] != "Lead" || line.updateAgentUser != "user-ada" || line.updateAgentID != "a1" {
		t.Fatalf("got %#v user %q id %q", got, line.updateAgentUser, line.updateAgentID)
	}
}

type agentUserTap struct {
	next http.Handler
	user string
}

func (s *agentUserTap) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPatch && strings.HasPrefix(r.URL.Path, "/v1/agents/") {
		s.user = r.Header.Get("X-User-Id")
	}
	s.next.ServeHTTP(w, r)
}

func postAgent(t *testing.T, srv *httptest.Server, body string, want int) map[string]any {
	t.Helper()
	resp := postAgentRaw(t, srv, body, true, true)
	return readJSON(t, resp, want)
}

func postAgentRaw(t *testing.T, srv *httptest.Server, body string, session, csrf bool) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/api/agents", bytes.NewReader([]byte(body)))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if csrf {
		req.Header.Set("X-Requested-With", "assemble")
	}
	if session {
		req.AddCookie(&http.Cookie{Name: "assemble_session", Value: "sess"})
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func patchAgent(t *testing.T, srv *httptest.Server, id, body string, want int) map[string]any {
	t.Helper()
	return readJSON(t, patchAgentRaw(t, srv, id, body, true, true), want)
}

func patchAgentRaw(t *testing.T, srv *httptest.Server, id, body string, session, csrf bool) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodPatch, srv.URL+"/api/agents/"+id, bytes.NewReader([]byte(body)))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if csrf {
		req.Header.Set("X-Requested-With", "assemble")
	}
	if session {
		req.AddCookie(&http.Cookie{Name: "assemble_session", Value: "sess"})
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func getAgents(t *testing.T, srv *httptest.Server) []map[string]any {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, srv.URL+"/api/agents", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(&http.Cookie{Name: "assemble_session", Value: "sess"})
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list %d %s", resp.StatusCode, raw)
	}
	var out struct {
		Agents []map[string]any `json:"agents"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if out.Agents == nil {
		t.Fatal("null agents")
	}
	return out.Agents
}

func readJSON(t *testing.T, resp *http.Response, want int) map[string]any {
	t.Helper()
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != want {
		t.Fatalf("status %d body %s", resp.StatusCode, raw)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func pad12(n int) string {
	s := "000000000000"
	v := s + itoa(n)
	return v[len(v)-12:]
}

func pad3(n int) string {
	s := "000" + itoa(n)
	return s[len(s)-3:]
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [12]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
