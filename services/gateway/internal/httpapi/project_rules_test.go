package httpapi_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Izmno/assemble/services/gateway/internal/board" // pragma: allowlist secret
)

const rulesProjectID = "7a31c0b4-6c2a-4f0a-9d1e-2b7a6c8d9e10"

func TestGetProjectRules(t *testing.T) {
	projects := &fakeProjects{
		byID:  map[string]board.Project{rulesProjectID: {ID: rulesProjectID, Name: "Goblinery"}},
		rules: map[string]board.ProjectRules{rulesProjectID: {Rules: "Keep it short.", Revision: 2}},
	}
	srv := newProjectGateway(t, projects)
	resp := callProject(t, srv, http.MethodGet, "/api/projects/"+rulesProjectID+"/rules", "", true, false, "")
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	var got map[string]any
	if resp.StatusCode != http.StatusOK || json.Unmarshal(raw, &got) != nil || got["rules"] != "Keep it short." || got["revision"] != float64(2) {
		t.Fatalf("get %d %s", resp.StatusCode, raw)
	}

	missing := callProject(t, srv, http.MethodGet, "/api/projects/missing/rules", "", true, false, "")
	if missing.StatusCode != http.StatusNotFound {
		missing.Body.Close()
		t.Fatalf("missing %d", missing.StatusCode)
	}
	assertErrorCode(t, missing, "not_found")
}

func TestPutProjectRules(t *testing.T) {
	projects := &fakeProjects{
		byID:  map[string]board.Project{rulesProjectID: {ID: rulesProjectID, Name: "Goblinery"}},
		rules: map[string]board.ProjectRules{rulesProjectID: {Rules: "Keep it short.", Revision: 2}},
	}
	srv := newProjectGateway(t, projects)
	resp := callProject(t, srv, http.MethodPut, "/api/projects/"+rulesProjectID+"/rules", `{"rules":"Updated.","revision":2}`, true, true, "")
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	var got map[string]any
	if resp.StatusCode != http.StatusOK || json.Unmarshal(raw, &got) != nil || got["rules"] != "Updated." || got["revision"] != float64(3) {
		t.Fatalf("put %d %s", resp.StatusCode, raw)
	}
	if string(projects.lastRules) != `{"rules":"Updated.","revision":2}` {
		t.Fatalf("forwarded %s", projects.lastRules)
	}

	stale := callProject(t, srv, http.MethodPut, "/api/projects/"+rulesProjectID+"/rules", `{"rules":"Again.","revision":2}`, true, true, "")
	if stale.StatusCode != http.StatusConflict {
		stale.Body.Close()
		t.Fatalf("stale %d", stale.StatusCode)
	}
	assertErrorCode(t, stale, "stale_revision")

	missing := callProject(t, srv, http.MethodPut, "/api/projects/missing/rules", `{"rules":"","revision":0}`, true, true, "")
	if missing.StatusCode != http.StatusNotFound {
		missing.Body.Close()
		t.Fatalf("missing %d", missing.StatusCode)
	}
	assertErrorCode(t, missing, "not_found")
}

func TestProjectRulesRequireSessionWithoutCallingBoard(t *testing.T) {
	projects := &fakeProjects{}
	srv := newProjectGateway(t, projects)
	cases := []struct {
		method, path, body string
		csrf               bool
	}{
		{http.MethodGet, "/api/projects/" + rulesProjectID + "/rules", "", false},
		{http.MethodPut, "/api/projects/" + rulesProjectID + "/rules", `{"rules":"","revision":0}`, true},
		{http.MethodPut, "/api/projects/" + rulesProjectID + "/rules", `{"rules":"","revision":0}`, false},
	}
	for _, tc := range cases {
		resp := callProject(t, srv, tc.method, tc.path, tc.body, false, tc.csrf, "")
		if resp.StatusCode != http.StatusUnauthorized {
			resp.Body.Close()
			t.Fatalf("%s %s status %d", tc.method, tc.path, resp.StatusCode)
		}
		assertErrorCode(t, resp, "unauthenticated")
	}
	if projects.calls() != 0 {
		t.Fatalf("board calls %d", projects.calls())
	}
}

func TestPutProjectRulesRequireCSRFForSession(t *testing.T) {
	projects := &fakeProjects{}
	srv := newProjectGateway(t, projects)
	resp := callProject(t, srv, http.MethodPut, "/api/projects/"+rulesProjectID+"/rules", `{"rules":"","revision":0}`, true, false, "")
	if resp.StatusCode != http.StatusForbidden {
		resp.Body.Close()
		t.Fatalf("status %d", resp.StatusCode)
	}
	assertErrorCode(t, resp, "forbidden")
	if projects.calls() != 0 {
		t.Fatalf("board calls %d", projects.calls())
	}
}

func TestAPIKeyProjectRulesBypassCSRF(t *testing.T) {
	projects := &fakeProjects{
		byID:  map[string]board.Project{rulesProjectID: {ID: rulesProjectID, Name: "Goblinery"}},
		rules: map[string]board.ProjectRules{rulesProjectID: {Rules: "", Revision: 0}},
	}
	srv := newProjectKeyGateway(t, projects)
	got := keyCall(t, srv, http.MethodGet, "/api/projects/"+rulesProjectID+"/rules", "", bearer(apiKeySecret), "", "")
	raw, _ := io.ReadAll(got.Body)
	got.Body.Close()
	if got.StatusCode != http.StatusOK {
		t.Fatalf("get %d %s", got.StatusCode, raw)
	}

	saved := keyCall(t, srv, http.MethodPut, "/api/projects/"+rulesProjectID+"/rules", `{"rules":"From a key.","revision":0}`, bearer(apiKeySecret), "", "")
	raw, _ = io.ReadAll(saved.Body)
	saved.Body.Close()
	var body map[string]any
	if saved.StatusCode != http.StatusOK || json.Unmarshal(raw, &body) != nil || body["rules"] != "From a key." || body["revision"] != float64(1) {
		t.Fatalf("put %d %s", saved.StatusCode, raw)
	}
}

func TestPutProjectRulesRejectInvalidInput(t *testing.T) {
	projects := &fakeProjects{
		byID: map[string]board.Project{rulesProjectID: {ID: rulesProjectID, Name: "Goblinery"}},
	}
	srv := newProjectGateway(t, projects)
	over := strings.Repeat("x", 1<<20+1)
	bodies := []string{
		`not json`,
		`null`,
		`[]`,
		`{"rules":"Keep it short.","revision":0,"extra":1}`,
		`{"rules":"Keep it short.","revision":0}{"rules":"Other","revision":0}`,
		over,
	}
	for _, body := range bodies {
		resp := callProject(t, srv, http.MethodPut, "/api/projects/"+rulesProjectID+"/rules", body, true, true, "")
		if resp.StatusCode != http.StatusBadRequest {
			resp.Body.Close()
			t.Fatalf("body status %d", resp.StatusCode)
		}
		assertExactError(t, resp, "invalid_request", "invalid request")
	}
	if projects.rulePuts != 0 {
		t.Fatalf("board puts %d", projects.rulePuts)
	}

	projects.rulePutErr = &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "rules must be at most 10000 characters"}
	resp := callProject(t, srv, http.MethodPut, "/api/projects/"+rulesProjectID+"/rules", `{"rules":"`+strings.Repeat("a", 10001)+`","revision":0}`, true, true, "")
	assertExactError(t, resp, "invalid_request", "invalid request")
}

func TestProjectRulesUpstreamFailure(t *testing.T) {
	projects := &fakeProjects{ruleGetErr: errors.New("connection refused")}
	srv := newProjectGateway(t, projects)
	resp := callProject(t, srv, http.MethodGet, "/api/projects/"+rulesProjectID+"/rules", "", true, false, "")
	assertExactError(t, resp, "internal", "internal error")

	projects.ruleGetErr = nil
	projects.rulePutErr = &board.APIError{Status: http.StatusInternalServerError, Code: "internal", Message: "boom"}
	resp = callProject(t, srv, http.MethodPut, "/api/projects/"+rulesProjectID+"/rules", `{"rules":"","revision":0}`, true, true, "")
	assertExactError(t, resp, "internal", "internal error")
}
