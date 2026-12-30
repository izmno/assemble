package httpapi_test

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/gateway/internal/board" // pragma: allowlist secret
)

const (
	lineProjectID        = "7a31c0b4-6c2a-4f0a-9d1e-2b7a6c8d9e10"
	storedLineID         = "5b7e0000-0000-4000-8000-000000000001"
	emptyLineID          = "5b7e0000-0000-4000-8000-000000000002"
	missingProjectLineID = "9f9f0000-0000-4000-8000-000000000099"
)

func linedProjects() *fakeProjects {
	line := storedLineID
	desc := "Maps"
	return &fakeProjects{
		knownLines: map[string]bool{storedLineID: true, emptyLineID: true},
		byID: map[string]board.Project{
			lineProjectID: {
				ID: lineProjectID, Name: "Groundwork", Description: &desc, LineID: &line,
				CreatedAt: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC),
			},
		},
		list: []board.Project{{
			ID: lineProjectID, Name: "Groundwork", Description: &desc, LineID: &line,
			CreatedAt: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC),
		}},
		rules: map[string]board.ProjectRules{lineProjectID: {Rules: "stay", Revision: 1}},
	}
}

func TestGTW_PLN_01_PatchPassesLineAndReturnsIt(t *testing.T) {
	projects := linedProjects()
	projects.byID[lineProjectID] = board.Project{
		ID: lineProjectID, Name: "Groundwork",
		CreatedAt: time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC),
	}
	srv := newProjectGateway(t, projects)

	updated := patchProject(t, srv, lineProjectID, `{"lineId":"`+storedLineID+`"}`, http.StatusOK)
	if updated["lineId"] != storedLineID {
		t.Fatalf("updated %#v", updated)
	}
	if string(projects.lastUpdate) != `{"lineId":"`+storedLineID+`"}` {
		t.Fatalf("forwarded %s", projects.lastUpdate)
	}

	again := patchProject(t, srv, lineProjectID, `{"lineId":"`+storedLineID+`"}`, http.StatusOK)
	if again["lineId"] != storedLineID {
		t.Fatalf("repeat %#v", again)
	}
}

func TestGTW_PLN_02_CreatePassesLineOrNull(t *testing.T) {
	projects := &fakeProjects{knownLines: map[string]bool{storedLineID: true}}
	srv := newProjectGateway(t, projects)

	named := postProject(t, srv, `{"name":"Goblinery","lineId":"`+storedLineID+`"}`, http.StatusCreated)
	if named["lineId"] != storedLineID {
		t.Fatalf("named %#v", named)
	}
	if string(projects.lastCreate) != `{"name":"Goblinery","lineId":"`+storedLineID+`"}` {
		t.Fatalf("forwarded %s", projects.lastCreate)
	}

	omitted := postProject(t, srv, `{"name":"Omitted"}`, http.StatusCreated)
	if omitted["lineId"] != nil {
		t.Fatalf("omitted %#v", omitted)
	}
	if _, ok := omitted["lineId"]; !ok {
		t.Fatalf("omitted lineId missing %#v", omitted)
	}

	cleared := postProject(t, srv, `{"name":"NullLine","lineId":null}`, http.StatusCreated)
	if cleared["lineId"] != nil {
		t.Fatalf("null %#v", cleared)
	}
	if string(projects.lastCreate) != `{"name":"NullLine","lineId":null}` {
		t.Fatalf("null forwarded %s", projects.lastCreate)
	}
}

func TestGTW_PLN_03_ProjectAnswersIncludeLineID(t *testing.T) {
	projects := linedProjects()
	srv := newProjectGateway(t, projects)

	rows := getProjects(t, srv)
	if len(rows) != 1 || rows[0]["name"] != "Groundwork" || rows[0]["lineId"] != storedLineID {
		t.Fatalf("list %#v", rows)
	}

	created := postProject(t, srv, `{"name":"Added","lineId":"`+storedLineID+`"}`, http.StatusCreated)
	if created["lineId"] != storedLineID {
		t.Fatalf("create %#v", created)
	}

	patched := patchProject(t, srv, lineProjectID, `{"description":"kept"}`, http.StatusOK)
	if patched["lineId"] != storedLineID {
		t.Fatalf("patch %#v", patched)
	}
}

func TestGTW_PLN_04_PatchNullStoresFirstLine(t *testing.T) {
	projects := linedProjects()
	srv := newProjectGateway(t, projects)

	updated := patchProject(t, srv, lineProjectID, `{"lineId":null}`, http.StatusOK)
	if updated["lineId"] != nil {
		t.Fatalf("null %#v", updated)
	}
	if _, ok := updated["lineId"]; !ok {
		t.Fatalf("lineId omitted %#v", updated)
	}
	if string(projects.lastUpdate) != `{"lineId":null}` {
		t.Fatalf("forwarded %s", projects.lastUpdate)
	}
}

func TestGTW_PLN_05_UnknownLineAndLineOnlyPatch(t *testing.T) {
	projects := linedProjects()
	srv := newProjectGateway(t, projects)

	resp := callProject(t, srv, http.MethodPatch, "/api/projects/"+lineProjectID, `{"lineId":"`+missingProjectLineID+`"}`, true, true, "")
	if resp.StatusCode != http.StatusBadRequest {
		resp.Body.Close()
		t.Fatalf("unknown status %d", resp.StatusCode)
	}
	assertExactError(t, resp, "invalid_request", "invalid request")

	created := callProject(t, srv, http.MethodPost, "/api/projects", `{"name":"Nope","lineId":"`+missingProjectLineID+`"}`, true, true, "")
	if created.StatusCode != http.StatusBadRequest {
		created.Body.Close()
		t.Fatalf("create unknown status %d", created.StatusCode)
	}
	assertExactError(t, created, "invalid_request", "invalid request")

	kept := patchProject(t, srv, lineProjectID, `{"lineId":"`+emptyLineID+`"}`, http.StatusOK)
	if kept["name"] != "Groundwork" || kept["description"] != "Maps" || kept["lineId"] != emptyLineID {
		t.Fatalf("line only %#v", kept)
	}

	resp = callProject(t, srv, http.MethodGet, "/api/projects/"+lineProjectID+"/rules", "", true, false, "")
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	var rules map[string]any
	if resp.StatusCode != http.StatusOK || json.Unmarshal(raw, &rules) != nil || rules["rules"] != "stay" || rules["revision"] != float64(1) {
		t.Fatalf("rules %d %s", resp.StatusCode, raw)
	}
}

func TestGTW_PLN_06_LineWithoutStations(t *testing.T) {
	projects := linedProjects()
	srv := newProjectGateway(t, projects)

	updated := patchProject(t, srv, lineProjectID, `{"lineId":"`+emptyLineID+`"}`, http.StatusOK)
	if updated["lineId"] != emptyLineID {
		t.Fatalf("empty line %#v", updated)
	}
	if string(projects.lastUpdate) != `{"lineId":"`+emptyLineID+`"}` {
		t.Fatalf("forwarded %s", projects.lastUpdate)
	}

	created := postProject(t, srv, `{"name":"Bare","lineId":"`+emptyLineID+`"}`, http.StatusCreated)
	if created["lineId"] != emptyLineID {
		t.Fatalf("create empty %#v", created)
	}
}

func TestGTW_PLN_07_LineChangeKeepsAuthRules(t *testing.T) {
	projects := linedProjects()
	srv := newProjectGateway(t, projects)

	patch := callProject(t, srv, http.MethodPatch, "/api/projects/"+lineProjectID, `{"lineId":"`+storedLineID+`"}`, true, false, "")
	if patch.StatusCode != http.StatusForbidden {
		patch.Body.Close()
		t.Fatalf("csrf %d", patch.StatusCode)
	}
	assertErrorCode(t, patch, "forbidden")

	post := callProject(t, srv, http.MethodPost, "/api/projects", `{"name":"Goblinery","lineId":"`+storedLineID+`"}`, true, false, "")
	if post.StatusCode != http.StatusForbidden {
		post.Body.Close()
		t.Fatalf("post csrf %d", post.StatusCode)
	}
	assertErrorCode(t, post, "forbidden")
	if projects.updates != 0 || projects.creates != 0 {
		t.Fatalf("board writes %d %d", projects.updates, projects.creates)
	}

	unauth := callProject(t, srv, http.MethodPatch, "/api/projects/"+lineProjectID, `{"lineId":"`+storedLineID+`"}`, false, true, "")
	if unauth.StatusCode != http.StatusUnauthorized {
		unauth.Body.Close()
		t.Fatalf("unauth %d", unauth.StatusCode)
	}
	assertErrorCode(t, unauth, "unauthenticated")

	keySrv := newProjectKeyGateway(t, linedProjects())
	keyed := keyCall(t, keySrv, http.MethodPatch, "/api/projects/"+lineProjectID, `{"lineId":"`+emptyLineID+`"}`, bearer(apiKeySecret), "", "")
	raw, _ := io.ReadAll(keyed.Body)
	keyed.Body.Close()
	if keyed.StatusCode != http.StatusOK {
		t.Fatalf("key patch %d %s", keyed.StatusCode, raw)
	}
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	if body["lineId"] != emptyLineID {
		t.Fatalf("key %#v", body)
	}
}

func TestGTW_PLN_08_OtherProjectFieldsUnchanged(t *testing.T) {
	projects := linedProjects()
	srv := newProjectGateway(t, projects)

	updated := patchProject(t, srv, lineProjectID, `{"description":"Maps"}`, http.StatusOK)
	if updated["description"] != "Maps" || updated["name"] != "Groundwork" || updated["lineId"] != storedLineID {
		t.Fatalf("description %#v", updated)
	}
	if string(projects.lastUpdate) != `{"description":"Maps"}` {
		t.Fatalf("forwarded %s", projects.lastUpdate)
	}

	renamed := patchProject(t, srv, lineProjectID, `{"name":"Groundwork"}`, http.StatusOK)
	if renamed["name"] != "Groundwork" || renamed["lineId"] != storedLineID {
		t.Fatalf("name %#v", renamed)
	}

	items := projectBoard()
	itemSrv := artifactServer(t, adaUser(), items, nil)
	resp := keyCall(t, itemSrv, http.MethodPost, "/api/items", `{"title":"Pan the map","projectId":"`+projectGoblinery+`"}`, "", "assemble", "sess")
	raw := []byte(readBody(t, resp))
	got := decodeItemProject(t, raw)
	if resp.StatusCode != http.StatusCreated || got.Project == nil || got.Project.ID != projectGoblinery || got.Project.Name != "Goblinery" {
		t.Fatalf("item %d %s", resp.StatusCode, raw)
	}
	if strings.Contains(string(raw), `"lineId"`) {
		t.Fatalf("item gained lineId %s", raw)
	}
}
