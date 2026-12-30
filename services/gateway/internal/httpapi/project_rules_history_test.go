package httpapi_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/gateway/internal/accounts" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/auth"     // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/board"    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/httpapi"  // pragma: allowlist secret
)

func TestGTW_RUL_01_ForwardAuthenticatedCaller(t *testing.T) {
	projects := &fakeProjects{
		byID:  map[string]board.Project{rulesProjectID: {ID: rulesProjectID, Name: "Goblinery"}},
		rules: map[string]board.ProjectRules{rulesProjectID: {Rules: "Keep it short.", Revision: 1}},
	}
	srv := newProjectGateway(t, projects)
	resp := rulesHistoryCall(t, srv, http.MethodPut, "/api/projects/"+rulesProjectID+"/rules", `{"rules":"Components: maps.","revision":1}`, true, true, "", map[string]string{
		"X-User-Id": "usr_other",
	})
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	var got map[string]any
	if resp.StatusCode != http.StatusOK || json.Unmarshal(raw, &got) != nil || got["rules"] != "Components: maps." || got["revision"] != float64(2) {
		t.Fatalf("put %d %s", resp.StatusCode, raw)
	}
	if projects.lastRulesUser != "user-1" {
		t.Fatalf("forwarded user %q", projects.lastRulesUser)
	}

	keyProjects := &fakeProjects{
		byID:  map[string]board.Project{rulesProjectID: {ID: rulesProjectID, Name: "Goblinery"}},
		rules: map[string]board.ProjectRules{rulesProjectID: {Rules: "Keep it short.", Revision: 1}},
	}
	keySrv := newProjectKeyGateway(t, keyProjects)
	keyed := rulesHistoryCall(t, keySrv, http.MethodPut, "/api/projects/"+rulesProjectID+"/rules", `{"rules":"Components: maps.","revision":1}`, false, false, apiKeySecret, map[string]string{
		"X-User-Id": "usr_other",
	})
	raw, _ = io.ReadAll(keyed.Body)
	keyed.Body.Close()
	if keyed.StatusCode != http.StatusOK || json.Unmarshal(raw, &got) != nil || got["revision"] != float64(2) {
		t.Fatalf("key put %d %s", keyed.StatusCode, raw)
	}
	if keyProjects.lastRulesUser != apiOwner {
		t.Fatalf("key forwarded user %q", keyProjects.lastRulesUser)
	}
}

func TestGTW_RUL_02_ListHistoryWithDisplayNames(t *testing.T) {
	savedAt := time.Date(2027, 1, 4, 9, 12, 0, 0, time.UTC)
	saver := "usr_1"
	projects := &fakeProjects{
		byID: map[string]board.Project{rulesProjectID: {ID: rulesProjectID, Name: "Goblinery"}},
		history: map[string][]board.ProjectRulesRevision{
			rulesProjectID: {{Revision: 2, SavedBy: &saver, SavedAt: savedAt}},
		},
	}
	users := rulesHistoryUsers()
	srv := newRulesHistoryGateway(t, projects, users)
	resp := callProject(t, srv, http.MethodGet, "/api/projects/"+rulesProjectID+"/rules/history", "", true, false, "")
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	var got struct {
		Revisions []struct {
			Revision int     `json:"revision"`
			SavedBy  *string `json:"savedBy"`
			SavedAt  string  `json:"savedAt"`
		} `json:"revisions"`
	}
	if resp.StatusCode != http.StatusOK || json.Unmarshal(raw, &got) != nil || len(got.Revisions) != 1 {
		t.Fatalf("list %d %s", resp.StatusCode, raw)
	}
	if got.Revisions[0].Revision != 2 || got.Revisions[0].SavedBy == nil || *got.Revisions[0].SavedBy != "Simon" || got.Revisions[0].SavedAt != "2027-01-04T09:12:00Z" {
		t.Fatalf("entry %#v", got.Revisions[0])
	}
	if strings.Contains(string(raw), saver) {
		t.Fatalf("leaked user id %s", raw)
	}
}

func TestGTW_RUL_03_UnknownOrNullSaverIsNull(t *testing.T) {
	unknown := "usr_deleted"
	projects := &fakeProjects{
		byID: map[string]board.Project{rulesProjectID: {ID: rulesProjectID, Name: "Goblinery"}},
		history: map[string][]board.ProjectRulesRevision{
			rulesProjectID: {
				{Revision: 2, SavedBy: &unknown, SavedAt: time.Date(2027, 1, 4, 9, 12, 0, 0, time.UTC)},
				{Revision: 1, SavedBy: nil, SavedAt: time.Date(2027, 1, 3, 9, 12, 0, 0, time.UTC)},
			},
		},
	}
	srv := newRulesHistoryGateway(t, projects, rulesHistoryUsers())
	resp := callProject(t, srv, http.MethodGet, "/api/projects/"+rulesProjectID+"/rules/history", "", true, false, "")
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	var got struct {
		Revisions []struct {
			Revision int     `json:"revision"`
			SavedBy  *string `json:"savedBy"`
		} `json:"revisions"`
	}
	if resp.StatusCode != http.StatusOK || json.Unmarshal(raw, &got) != nil || len(got.Revisions) != 2 {
		t.Fatalf("list %d %s", resp.StatusCode, raw)
	}
	if got.Revisions[0].SavedBy != nil || got.Revisions[1].SavedBy != nil {
		t.Fatalf("savedBy %#v", got.Revisions)
	}
}

func TestGTW_RUL_04_EmptyHistoryReturnsEmptyList(t *testing.T) {
	projects := &fakeProjects{
		byID: map[string]board.Project{rulesProjectID: {ID: rulesProjectID, Name: "Goblinery"}},
	}
	srv := newProjectGateway(t, projects)
	resp := callProject(t, srv, http.MethodGet, "/api/projects/"+rulesProjectID+"/rules/history", "", true, false, "")
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || string(raw) != "{\"revisions\":[]}\n" {
		t.Fatalf("empty %d %s", resp.StatusCode, raw)
	}
}

func TestGTW_RUL_05_ReadEarlierRevisionText(t *testing.T) {
	projects := &fakeProjects{
		byID: map[string]board.Project{rulesProjectID: {ID: rulesProjectID, Name: "Goblinery"}},
		historyText: map[string]map[int]board.ProjectRules{
			rulesProjectID: {1: {Rules: "Components: maps, printer.", Revision: 1}},
		},
	}
	srv := newProjectGateway(t, projects)
	resp := callProject(t, srv, http.MethodGet, "/api/projects/"+rulesProjectID+"/rules/history/1", "", true, false, "")
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	var got map[string]any
	if resp.StatusCode != http.StatusOK || json.Unmarshal(raw, &got) != nil || got["rules"] != "Components: maps, printer." || got["revision"] != float64(1) {
		t.Fatalf("read %d %s", resp.StatusCode, raw)
	}
}

func TestGTW_RUL_06_HistoryRequiresAuthentication(t *testing.T) {
	projects := &fakeProjects{
		byID: map[string]board.Project{rulesProjectID: {ID: rulesProjectID, Name: "Goblinery"}},
		historyText: map[string]map[int]board.ProjectRules{
			rulesProjectID: {1: {Rules: "Components: maps, printer.", Revision: 1}},
		},
	}
	srv := newProjectGateway(t, projects)
	for _, path := range []string{
		"/api/projects/" + rulesProjectID + "/rules/history",
		"/api/projects/" + rulesProjectID + "/rules/history/1",
		"/api/projects/" + rulesProjectID + "/rules/history/abc",
	} {
		resp := callProject(t, srv, http.MethodGet, path, "", false, false, "")
		if resp.StatusCode != http.StatusUnauthorized {
			resp.Body.Close()
			t.Fatalf("%s status %d", path, resp.StatusCode)
		}
		assertErrorCode(t, resp, "unauthenticated")
	}
	if projects.calls() != 0 {
		t.Fatalf("board calls %d", projects.calls())
	}

	keySrv := newProjectKeyGateway(t, projects)
	listed := keyCall(t, keySrv, http.MethodGet, "/api/projects/"+rulesProjectID+"/rules/history", "", bearer(apiKeySecret), "", "")
	raw, _ := io.ReadAll(listed.Body)
	listed.Body.Close()
	if listed.StatusCode != http.StatusOK {
		t.Fatalf("key list %d %s", listed.StatusCode, raw)
	}
	kept := keyCall(t, keySrv, http.MethodGet, "/api/projects/"+rulesProjectID+"/rules/history/1", "", bearer(apiKeySecret), "", "")
	raw, _ = io.ReadAll(kept.Body)
	kept.Body.Close()
	if kept.StatusCode != http.StatusOK {
		t.Fatalf("key read %d %s", kept.StatusCode, raw)
	}
}

func TestGTW_RUL_07_InvalidRevisionAndMissingErrors(t *testing.T) {
	projects := &fakeProjects{
		byID: map[string]board.Project{rulesProjectID: {ID: rulesProjectID, Name: "Goblinery"}},
		historyText: map[string]map[int]board.ProjectRules{
			rulesProjectID: {1: {Rules: "Components: maps, printer.", Revision: 1}},
		},
	}
	srv := newProjectGateway(t, projects)
	for _, rev := range []string{"abc", "1.5"} {
		resp := callProject(t, srv, http.MethodGet, "/api/projects/"+rulesProjectID+"/rules/history/"+rev, "", true, false, "")
		if resp.StatusCode != http.StatusBadRequest {
			resp.Body.Close()
			t.Fatalf("%s status %d", rev, resp.StatusCode)
		}
		assertErrorCode(t, resp, "invalid_request")
	}
	if projects.historyRevGets != 0 {
		t.Fatalf("invalid revision called board %d", projects.historyRevGets)
	}

	missingRev := callProject(t, srv, http.MethodGet, "/api/projects/"+rulesProjectID+"/rules/history/999", "", true, false, "")
	if missingRev.StatusCode != http.StatusNotFound {
		missingRev.Body.Close()
		t.Fatalf("missing revision %d", missingRev.StatusCode)
	}
	assertErrorCode(t, missingRev, "not_found")

	zero := callProject(t, srv, http.MethodGet, "/api/projects/"+rulesProjectID+"/rules/history/0", "", true, false, "")
	if zero.StatusCode != http.StatusNotFound {
		zero.Body.Close()
		t.Fatalf("revision 0 %d", zero.StatusCode)
	}
	assertErrorCode(t, zero, "not_found")

	missingProject := callProject(t, srv, http.MethodGet, "/api/projects/missing/rules/history", "", true, false, "")
	if missingProject.StatusCode != http.StatusNotFound {
		missingProject.Body.Close()
		t.Fatalf("missing project %d", missingProject.StatusCode)
	}
	assertErrorCode(t, missingProject, "not_found")

	projects.historyErr = errors.New("connection refused")
	down := callProject(t, srv, http.MethodGet, "/api/projects/"+rulesProjectID+"/rules/history", "", true, false, "")
	if down.StatusCode != http.StatusServiceUnavailable {
		down.Body.Close()
		t.Fatalf("down %d", down.StatusCode)
	}
	assertErrorCode(t, down, "unavailable")

	unwired := newUnwiredProjectGateway(t)
	unavailable := callProject(t, unwired, http.MethodGet, "/api/projects/"+rulesProjectID+"/rules/history/1", "", true, false, "")
	if unavailable.StatusCode != http.StatusServiceUnavailable {
		unavailable.Body.Close()
		t.Fatalf("unconfigured %d", unavailable.StatusCode)
	}
	assertErrorCode(t, unavailable, "unavailable")
}

func TestGTW_RUL_08_ExistingRulesReadAndSavePreserved(t *testing.T) {
	projects := &fakeProjects{
		byID:  map[string]board.Project{rulesProjectID: {ID: rulesProjectID, Name: "Goblinery"}},
		rules: map[string]board.ProjectRules{rulesProjectID: {Rules: "Keep it short.", Revision: 2}},
	}
	srv := newProjectGateway(t, projects)
	got := callProject(t, srv, http.MethodGet, "/api/projects/"+rulesProjectID+"/rules", "", true, false, "")
	raw, _ := io.ReadAll(got.Body)
	got.Body.Close()
	var body map[string]any
	if got.StatusCode != http.StatusOK || json.Unmarshal(raw, &body) != nil || body["rules"] != "Keep it short." || body["revision"] != float64(2) {
		t.Fatalf("get %d %s", got.StatusCode, raw)
	}

	stale := callProject(t, srv, http.MethodPut, "/api/projects/"+rulesProjectID+"/rules", `{"rules":"Old","revision":1}`, true, true, "")
	if stale.StatusCode != http.StatusConflict {
		stale.Body.Close()
		t.Fatalf("stale %d", stale.StatusCode)
	}
	assertErrorCode(t, stale, "stale_revision")

	projects.rulePutErr = &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: "rules must be at most 10000 characters"}
	tooLong := callProject(t, srv, http.MethodPut, "/api/projects/"+rulesProjectID+"/rules", `{"rules":"`+strings.Repeat("a", 10001)+`","revision":2}`, true, true, "")
	if tooLong.StatusCode != http.StatusBadRequest {
		tooLong.Body.Close()
		t.Fatalf("too long %d", tooLong.StatusCode)
	}
	assertErrorCode(t, tooLong, "invalid_request")
}

func rulesHistoryUsers() *fakeAccounts {
	return &fakeAccounts{
		user: accounts.User{ID: "user-1", Email: "ada@example.com", DisplayName: "Ada", CreatedAt: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)},
		byID: map[string]accounts.User{
			"usr_1": {ID: "usr_1", Email: "simon@example.com", DisplayName: "Simon", CreatedAt: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)},
		},
	}
}

func newRulesHistoryGateway(t *testing.T, projects *fakeProjects, users *fakeAccounts) *httptest.Server {
	t.Helper()
	h := httpapi.New(&fakeOIDC{}, users, &fakeStations{}, &fakeBoard{}, auth.Cookies{
		SessionName: "assemble_session",
		TxnName:     "assemble_oidc",
		Secret:      []byte("0123456789abcdef0123456789abcdef"),
		Secure:      false,
	}, nil, nil).WithProjects(projects)
	srv := httptest.NewServer(httpapi.Router(h))
	t.Cleanup(srv.Close)
	return srv
}

func newUnwiredProjectGateway(t *testing.T) *httptest.Server {
	t.Helper()
	h := httpapi.New(&fakeOIDC{}, &fakeAccounts{
		user: accounts.User{ID: "user-1", Email: "ada@example.com", DisplayName: "Ada", CreatedAt: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)},
	}, &fakeStations{}, &fakeBoard{}, auth.Cookies{
		SessionName: "assemble_session",
		TxnName:     "assemble_oidc",
		Secret:      []byte("0123456789abcdef0123456789abcdef"),
		Secure:      false,
	}, nil, nil)
	srv := httptest.NewServer(httpapi.Router(h))
	t.Cleanup(srv.Close)
	return srv
}

func rulesHistoryCall(t *testing.T, srv *httptest.Server, method, path, body string, session, csrf bool, key string, hdr map[string]string) *http.Response {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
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
	for name, value := range hdr {
		req.Header.Set(name, value)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}
