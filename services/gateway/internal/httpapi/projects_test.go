package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Izmno/assemble/services/gateway/internal/accounts" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/auth"     // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/board"    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/httpapi"  // pragma: allowlist secret
)

func TestListProjectsReturnsBoardOrder(t *testing.T) {
	line := "5b7e0000-0000-4000-8000-000000000001"
	assemble := board.Project{ID: "p-assemble", Name: "Assemble", CreatedAt: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)}
	desc := "Printable maps"
	goblinery := board.Project{ID: "p-goblinery", Name: "Goblinery", Description: &desc, LineID: &line, CreatedAt: time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)}
	projects := &fakeProjects{list: []board.Project{assemble, goblinery}}
	srv := newProjectGateway(t, projects)

	empty := &fakeProjects{}
	emptySrv := newProjectGateway(t, empty)
	gotEmpty := getProjects(t, emptySrv)
	if gotEmpty == nil || len(gotEmpty) != 0 {
		t.Fatalf("empty %#v", gotEmpty)
	}

	rows := getProjects(t, srv)
	if len(rows) != 2 || rows[0]["name"] != "Assemble" || rows[1]["name"] != "Goblinery" {
		t.Fatalf("rows %#v", rows)
	}
	if rows[0]["description"] != nil || rows[1]["description"] != "Printable maps" {
		t.Fatalf("description %#v", rows)
	}
	if rows[0]["lineId"] != nil || rows[1]["lineId"] != line {
		t.Fatalf("lineId %#v", rows)
	}
	for _, row := range rows {
		for _, key := range []string{"id", "name", "createdAt"} {
			if row[key] == nil || row[key] == "" {
				t.Fatalf("missing %s in %#v", key, row)
			}
		}
		if _, ok := row["description"]; !ok {
			t.Fatalf("description omitted %#v", row)
		}
		if _, ok := row["lineId"]; !ok {
			t.Fatalf("lineId omitted %#v", row)
		}
	}
}

func TestCreateProjectReturnsCreated(t *testing.T) {
	projects := &fakeProjects{}
	srv := newProjectGateway(t, projects)
	created := postProject(t, srv, `{"name":"Goblinery","description":null}`, http.StatusCreated)
	if created["name"] != "Goblinery" || created["description"] != nil || created["lineId"] != nil {
		t.Fatalf("created %#v", created)
	}
	if _, ok := created["lineId"]; !ok {
		t.Fatalf("lineId omitted %#v", created)
	}
	if _, err := uuid.Parse(created["id"].(string)); err != nil {
		t.Fatalf("id %v", created["id"])
	}
	if _, err := time.Parse(time.RFC3339Nano, created["createdAt"].(string)); err != nil {
		t.Fatalf("createdAt %v", created["createdAt"])
	}
	if projects.creates != 1 || string(projects.lastCreate) != `{"name":"Goblinery","description":null}` {
		t.Fatalf("forwarded %d %s", projects.creates, projects.lastCreate)
	}

	withDesc := postProject(t, srv, `{"name":"Assemble","description":"Maps"}`, http.StatusCreated)
	if withDesc["name"] != "Assemble" || withDesc["description"] != "Maps" {
		t.Fatalf("with desc %#v", withDesc)
	}
}

func TestUpdateProjectChangesDescription(t *testing.T) {
	id := "7a31c0b4-6c2a-4f0a-9d1e-2b7a6c8d9e10"
	desc := "Old maps"
	line := "5b7e0000-0000-4000-8000-000000000001"
	projects := &fakeProjects{byID: map[string]board.Project{
		id: {ID: id, Name: "Goblinery", Description: &desc, LineID: &line, CreatedAt: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)},
	}}
	srv := newProjectGateway(t, projects)

	updated := patchProject(t, srv, id, `{"description":"Printable maps"}`, http.StatusOK)
	if updated["description"] != "Printable maps" || updated["name"] != "Goblinery" || updated["id"] != id || updated["lineId"] != line {
		t.Fatalf("updated %#v", updated)
	}

	cleared := patchProject(t, srv, id, `{"description":null}`, http.StatusOK)
	if cleared["description"] != nil || cleared["name"] != "Goblinery" || cleared["lineId"] != line {
		t.Fatalf("cleared %#v", cleared)
	}

	same := patchProject(t, srv, id, `{}`, http.StatusOK)
	if same["name"] != "Goblinery" || same["description"] != nil || same["lineId"] != line {
		t.Fatalf("empty %#v", same)
	}
}

func TestProjectsRequireSessionWithoutCallingBoard(t *testing.T) {
	projects := &fakeProjects{}
	srv := newProjectGateway(t, projects)
	cases := []struct {
		method, path, body string
		csrf               bool
	}{
		{http.MethodGet, "/api/projects", "", false},
		{http.MethodPost, "/api/projects", `{"name":"Goblinery"}`, true},
		{http.MethodPost, "/api/projects", `{"name":"Goblinery"}`, false},
		{http.MethodPatch, "/api/projects/missing", `{"name":"X"}`, true},
		{http.MethodPatch, "/api/projects/missing", `{"name":"X"}`, false},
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

func TestProjectMutationsRequireCSRFForSession(t *testing.T) {
	projects := &fakeProjects{}
	srv := newProjectGateway(t, projects)
	post := callProject(t, srv, http.MethodPost, "/api/projects", `{"name":"Goblinery"}`, true, false, "")
	if post.StatusCode != http.StatusForbidden {
		post.Body.Close()
		t.Fatalf("post %d", post.StatusCode)
	}
	assertErrorCode(t, post, "forbidden")

	patch := callProject(t, srv, http.MethodPatch, "/api/projects/p1", `{"name":"X"}`, true, false, "")
	if patch.StatusCode != http.StatusForbidden {
		patch.Body.Close()
		t.Fatalf("patch %d", patch.StatusCode)
	}
	assertErrorCode(t, patch, "forbidden")
	if projects.calls() != 0 {
		t.Fatalf("board calls %d", projects.calls())
	}
}

func TestAPIKeyProjectsBypassCSRF(t *testing.T) {
	projects := &fakeProjects{}
	srv := newProjectKeyGateway(t, projects)

	listed := keyCall(t, srv, http.MethodGet, "/api/projects", "", bearer(apiKeySecret), "", "")
	if listed.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(listed.Body)
		listed.Body.Close()
		t.Fatalf("list %d %s", listed.StatusCode, b)
	}
	listed.Body.Close()

	created := keyCall(t, srv, http.MethodPost, "/api/projects", `{"name":"Goblinery"}`, bearer(apiKeySecret), "", "")
	raw, _ := io.ReadAll(created.Body)
	created.Body.Close()
	if created.StatusCode != http.StatusCreated {
		t.Fatalf("create %d %s", created.StatusCode, raw)
	}
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	if body["name"] != "Goblinery" {
		t.Fatalf("created %#v", body)
	}

	id := body["id"].(string)
	patched := keyCall(t, srv, http.MethodPatch, "/api/projects/"+id, `{"description":"Maps"}`, bearer(apiKeySecret), "nope", "")
	raw, _ = io.ReadAll(patched.Body)
	patched.Body.Close()
	if patched.StatusCode != http.StatusOK {
		t.Fatalf("patch %d %s", patched.StatusCode, raw)
	}
}

func TestProjectBodiesRejectInvalidInput(t *testing.T) {
	projects := &fakeProjects{}
	srv := newProjectGateway(t, projects)
	over := strings.Repeat("x", 1<<20+1)
	bodies := []string{
		`not json`,
		`null`,
		`[]`,
		`{"name":"A","extra":1}`,
		`{"name":"Goblinery"}{"name":"Other"}`,
		over,
	}
	for _, body := range bodies {
		resp := callProject(t, srv, http.MethodPost, "/api/projects", body, true, true, "")
		if resp.StatusCode != http.StatusBadRequest {
			resp.Body.Close()
			t.Fatalf("post body status %d", resp.StatusCode)
		}
		assertExactError(t, resp, "invalid_request", "invalid request")

		resp = callProject(t, srv, http.MethodPatch, "/api/projects/p1", body, true, true, "")
		if resp.StatusCode != http.StatusBadRequest {
			resp.Body.Close()
			t.Fatalf("patch body status %d", resp.StatusCode)
		}
		assertExactError(t, resp, "invalid_request", "invalid request")
	}
	if projects.calls() != 0 {
		t.Fatalf("board calls %d", projects.calls())
	}

	projects.createErr = &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "name must be at most 64 characters"}
	resp := callProject(t, srv, http.MethodPost, "/api/projects", `{"name":"`+strings.Repeat("a", 65)+`"}`, true, true, "")
	assertExactError(t, resp, "invalid_request", "invalid request")

	projects.createErr = &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "at most 100 projects"}
	resp = callProject(t, srv, http.MethodPost, "/api/projects", `{"name":"Overflow"}`, true, true, "")
	assertExactError(t, resp, "invalid_request", "invalid request")

	projects.createErr = nil
	projects.updateErr = &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "name must not be null"}
	resp = callProject(t, srv, http.MethodPatch, "/api/projects/p1", `{"name":null}`, true, true, "")
	assertExactError(t, resp, "invalid_request", "invalid request")

	projects.updateErr = &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "description must be at most 500 characters"}
	resp = callProject(t, srv, http.MethodPatch, "/api/projects/p1", `{"description":"`+strings.Repeat("d", 501)+`"}`, true, true, "")
	assertExactError(t, resp, "invalid_request", "invalid request")
}

func TestCreateProjectDuplicateName(t *testing.T) {
	projects := &fakeProjects{createErr: &board.APIError{Status: http.StatusConflict, Code: "name_taken", Message: "name taken"}}
	srv := newProjectGateway(t, projects)
	resp := callProject(t, srv, http.MethodPost, "/api/projects", `{"name":"goblinery"}`, true, true, "")
	if resp.StatusCode != http.StatusConflict {
		resp.Body.Close()
		t.Fatalf("status %d", resp.StatusCode)
	}
	assertErrorCode(t, resp, "name_taken")

	projects.createErr = nil
	projects.updateErr = &board.APIError{Status: http.StatusConflict, Code: "name_taken", Message: "name taken"}
	resp = callProject(t, srv, http.MethodPatch, "/api/projects/p1", `{"name":"Assemble"}`, true, true, "")
	if resp.StatusCode != http.StatusConflict {
		resp.Body.Close()
		t.Fatalf("patch status %d", resp.StatusCode)
	}
	assertErrorCode(t, resp, "name_taken")
}

func TestUpdateUnknownProject(t *testing.T) {
	projects := &fakeProjects{updateErr: &board.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "project not found"}}
	srv := newProjectGateway(t, projects)
	resp := callProject(t, srv, http.MethodPatch, "/api/projects/missing", `{"name":"X"}`, true, true, "")
	if resp.StatusCode != http.StatusNotFound {
		resp.Body.Close()
		t.Fatalf("status %d", resp.StatusCode)
	}
	assertErrorCode(t, resp, "not_found")
}

func TestProjectUpstreamFailure(t *testing.T) {
	projects := &fakeProjects{listErr: &board.APIError{Status: http.StatusServiceUnavailable, Code: "internal", Message: "board unavailable"}}
	srv := newProjectGateway(t, projects)
	resp := callProject(t, srv, http.MethodGet, "/api/projects", "", true, false, "")
	if resp.StatusCode != http.StatusInternalServerError {
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		t.Fatalf("status %d %s", resp.StatusCode, b)
	}
	assertExactError(t, resp, "internal", "internal error")

	projects.listErr = errors.New("connection refused")
	resp = callProject(t, srv, http.MethodGet, "/api/projects", "", true, false, "")
	assertExactError(t, resp, "internal", "internal error")

	projects.listErr = nil
	projects.createErr = &board.APIError{Status: http.StatusInternalServerError, Code: "internal", Message: "boom"}
	resp = callProject(t, srv, http.MethodPost, "/api/projects", `{"name":"Goblinery"}`, true, true, "")
	assertExactError(t, resp, "internal", "internal error")

	projects.createErr = nil
	projects.updateErr = errors.New("dial tcp")
	resp = callProject(t, srv, http.MethodPatch, "/api/projects/p1", `{"name":"X"}`, true, true, "")
	assertExactError(t, resp, "internal", "internal error")
}

func TestExistingStationRouteStillWorks(t *testing.T) {
	srv := newLineGateway(t)
	if rows := getStations(t, srv); len(rows) != 0 {
		t.Fatalf("stations %#v", rows)
	}
}

func newProjectGateway(t *testing.T, projects *fakeProjects) *httptest.Server {
	t.Helper()
	h := httpapi.New(&fakeOIDC{}, &fakeAccounts{
		user: accounts.User{ID: "user-1", Email: "ada@example.com", DisplayName: "Ada", CreatedAt: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)},
	}, &fakeStations{}, &fakeBoard{}, auth.Cookies{
		SessionName: "assemble_session",
		TxnName:     "assemble_oidc",
		Secret:      []byte("0123456789abcdef0123456789abcdef"),
		Secure:      false,
	}, nil, nil).WithProjects(projects)
	srv := httptest.NewServer(httpapi.Router(h))
	t.Cleanup(srv.Close)
	return srv
}

func newProjectKeyGateway(t *testing.T, projects *fakeProjects) *httptest.Server {
	t.Helper()
	h := httpapi.New(&fakeOIDC{}, keyAccounts(), &fakeStations{}, &fakeBoard{}, auth.Cookies{
		SessionName: "assemble_session",
		TxnName:     "assemble_oidc",
		Secret:      []byte("0123456789abcdef0123456789abcdef"),
		Secure:      false,
	}, nil, nil).WithProjects(projects)
	srv := httptest.NewServer(httpapi.Router(h))
	t.Cleanup(srv.Close)
	return srv
}

func getProjects(t *testing.T, srv *httptest.Server) []map[string]any {
	t.Helper()
	resp := callProject(t, srv, http.MethodGet, "/api/projects", "", true, false, "")
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list %d %s", resp.StatusCode, raw)
	}
	var out struct {
		Projects []map[string]any `json:"projects"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if out.Projects == nil {
		t.Fatal("null projects")
	}
	return out.Projects
}

func postProject(t *testing.T, srv *httptest.Server, body string, want int) map[string]any {
	t.Helper()
	resp := callProject(t, srv, http.MethodPost, "/api/projects", body, true, true, "")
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

func patchProject(t *testing.T, srv *httptest.Server, id, body string, want int) map[string]any {
	t.Helper()
	resp := callProject(t, srv, http.MethodPatch, "/api/projects/"+id, body, true, true, "")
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

func callProject(t *testing.T, srv *httptest.Server, method, path, body string, session, csrf bool, key string) *http.Response {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = bytes.NewReader([]byte(body))
	}
	req, err := http.NewRequest(method, srv.URL+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if csrf {
		req.Header.Set("X-Requested-With", "assemble")
	}
	if session {
		req.AddCookie(&http.Cookie{Name: "assemble_session", Value: "sess"})
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

type fakeProjects struct {
	mu             sync.Mutex
	list           []board.Project
	byID           map[string]board.Project
	rules          map[string]board.ProjectRules
	knownLines     map[string]bool
	listErr        error
	createErr      error
	updateErr      error
	ruleGetErr     error
	rulePutErr     error
	history        map[string][]board.ProjectRulesRevision
	historyText    map[string]map[int]board.ProjectRules
	historyErr     error
	historyRevErr  error
	creates        int
	updates        int
	lists          int
	ruleGets       int
	rulePuts       int
	historyGets    int
	historyRevGets int
	lastCreate     []byte
	lastUpdate     []byte
	lastRules      []byte
	lastRulesID    string
	lastRulesUser  string
	lastHistoryRev int
}

func (f *fakeProjects) calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lists + f.creates + f.updates + f.ruleGets + f.rulePuts + f.historyGets + f.historyRevGets
}

func (f *fakeProjects) ListProjects(context.Context) ([]board.Project, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lists++
	if f.listErr != nil {
		return nil, f.listErr
	}
	if f.list == nil {
		return []board.Project{}, nil
	}
	return append([]board.Project{}, f.list...), nil
}

func (f *fakeProjects) CreateProject(_ context.Context, body []byte) (board.Project, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.creates++
	f.lastCreate = append([]byte{}, body...)
	if f.createErr != nil {
		return board.Project{}, f.createErr
	}
	var in struct {
		Name        string  `json:"name"`
		Description *string `json:"description"`
	}
	_ = json.Unmarshal(body, &in)
	p := board.Project{ID: uuid.NewString(), Name: in.Name, Description: in.Description, CreatedAt: time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)}
	if err := f.applyLineID(&p, body, true); err != nil {
		return board.Project{}, err
	}
	if f.byID == nil {
		f.byID = map[string]board.Project{}
	}
	f.byID[p.ID] = p
	f.list = append(f.list, p)
	return p, nil
}

func (f *fakeProjects) GetProjectRules(_ context.Context, id string) (board.ProjectRules, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ruleGets++
	f.lastRulesID = id
	if f.ruleGetErr != nil {
		return board.ProjectRules{}, f.ruleGetErr
	}
	if rules, ok := f.rules[id]; ok {
		return rules, nil
	}
	if _, ok := f.byID[id]; ok {
		return board.ProjectRules{}, nil
	}
	return board.ProjectRules{}, &board.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "project not found"}
}

func (f *fakeProjects) PutProjectRules(_ context.Context, id, userID string, body []byte) (board.ProjectRules, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rulePuts++
	f.lastRulesID = id
	f.lastRulesUser = userID
	f.lastRules = append([]byte{}, body...)
	if f.rulePutErr != nil {
		return board.ProjectRules{}, f.rulePutErr
	}
	if _, ok := f.byID[id]; !ok {
		if _, known := f.rules[id]; !known {
			return board.ProjectRules{}, &board.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "project not found"}
		}
	}
	var in board.ProjectRules
	_ = json.Unmarshal(body, &in)
	current := f.rules[id]
	if in.Revision != current.Revision {
		return board.ProjectRules{}, &board.APIError{Status: http.StatusConflict, Code: "stale_revision", Message: "rules were changed by someone else"}
	}
	if in.Rules != current.Rules {
		current.Rules = in.Rules
		current.Revision++
	}
	if f.rules == nil {
		f.rules = map[string]board.ProjectRules{}
	}
	f.rules[id] = current
	return current, nil
}

func (f *fakeProjects) ListProjectRulesHistory(_ context.Context, id string) ([]board.ProjectRulesRevision, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.historyGets++
	f.lastRulesID = id
	if f.historyErr != nil {
		return nil, f.historyErr
	}
	if _, ok := f.byID[id]; !ok {
		if _, known := f.rules[id]; !known {
			if _, listed := f.history[id]; !listed {
				return nil, &board.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "project not found"}
			}
		}
	}
	list := f.history[id]
	if list == nil {
		return []board.ProjectRulesRevision{}, nil
	}
	return append([]board.ProjectRulesRevision{}, list...), nil
}

func (f *fakeProjects) GetProjectRulesHistoryRevision(_ context.Context, id string, revision int) (board.ProjectRules, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.historyRevGets++
	f.lastRulesID = id
	f.lastHistoryRev = revision
	if f.historyRevErr != nil {
		return board.ProjectRules{}, f.historyRevErr
	}
	if _, ok := f.byID[id]; !ok {
		if _, known := f.rules[id]; !known {
			if _, listed := f.history[id]; !listed {
				if _, texts := f.historyText[id]; !texts {
					return board.ProjectRules{}, &board.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "project not found"}
				}
			}
		}
	}
	if revision < 1 {
		return board.ProjectRules{}, &board.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "project not found"}
	}
	if texts, ok := f.historyText[id]; ok {
		if got, found := texts[revision]; found {
			return got, nil
		}
	}
	return board.ProjectRules{}, &board.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "project not found"}
}

func (f *fakeProjects) UpdateProject(_ context.Context, id string, body []byte) (board.Project, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.updates++
	f.lastUpdate = append([]byte{}, body...)
	if f.updateErr != nil {
		return board.Project{}, f.updateErr
	}
	p, ok := f.byID[id]
	if !ok {
		return board.Project{}, &board.APIError{Status: http.StatusNotFound, Code: "not_found", Message: "project not found"}
	}
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(body, &fields)
	if raw, ok := fields["name"]; ok {
		var name string
		_ = json.Unmarshal(raw, &name)
		p.Name = name
	}
	if raw, ok := fields["description"]; ok {
		if string(raw) == "null" {
			p.Description = nil
		} else {
			var desc string
			_ = json.Unmarshal(raw, &desc)
			p.Description = &desc
		}
	}
	if err := f.applyLineID(&p, body, false); err != nil {
		return board.Project{}, err
	}
	f.byID[id] = p
	return p, nil
}

func (f *fakeProjects) applyLineID(p *board.Project, body []byte, creating bool) error {
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(body, &fields)
	raw, ok := fields["lineId"]
	if !ok {
		if creating {
			p.LineID = nil
		}
		return nil
	}
	if string(raw) == "null" {
		p.LineID = nil
		return nil
	}
	var id string
	if err := json.Unmarshal(raw, &id); err != nil || id == "" || (len(f.knownLines) > 0 && !f.knownLines[id]) {
		return &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "invalid request"}
	}
	p.LineID = &id
	return nil
}
