package httpapi_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/board/internal/httpapi"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items"    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/projects" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/work"     // pragma: allowlist secret
)

func TestBD_ITEM_01_CreateWithStoredProject(t *testing.T) {
	srv, store := itemProjectServer(t)
	project := createProject(t, srv, store, "Alpha")
	status, raw := callJSON(t, srv, http.MethodPost, "/v1/items", `{"userId":"user-ada","title":"Rate-limit login","projectId":"`+project+`"}`)
	got := decodeObject(t, raw)
	if status != http.StatusCreated {
		t.Fatalf("create %d %s", status, raw)
	}
	assertProject(t, got, project, "Alpha")
}

func TestBD_ITEM_02_CreateWithoutProject(t *testing.T) {
	srv, _ := itemProjectServer(t)
	for _, body := range []string{
		`{"userId":"user-ada","title":"Omitted"}`,
		`{"userId":"user-ada","title":"Null","projectId":null}`,
	} {
		status, raw := callJSON(t, srv, http.MethodPost, "/v1/items", body)
		got := decodeObject(t, raw)
		if status != http.StatusCreated {
			t.Fatalf("%s -> %d %s", body, status, raw)
		}
		if got["project"] != nil {
			t.Fatalf("project %s", raw)
		}
		if _, ok := got["project"]; !ok {
			t.Fatalf("missing project %s", raw)
		}
	}
}

func TestBD_ITEM_03_AllItemAnswersIncludeProject(t *testing.T) {
	srv, store, project := itemProjectReady(t)
	status, raw := callJSON(t, srv, http.MethodPost, "/v1/items", `{"userId":"user-ada","title":"Held","projectId":"`+project+`"}`)
	created := decodeObject(t, raw)
	if status != http.StatusCreated {
		t.Fatalf("create %d %s", status, raw)
	}
	assertProject(t, created, project, "Alpha")
	id, _ := created["id"].(string)
	itemURL := "/v1/items/" + id

	for _, tc := range []struct {
		method, path, body string
		status             int
	}{
		{http.MethodGet, "/v1/items", "", http.StatusOK},
		{http.MethodGet, itemURL, "", http.StatusOK},
		{http.MethodPatch, itemURL, `{"userId":"user-ada","revision":1}`, http.StatusOK},
		{http.MethodPut, itemURL + "/properties", `{"userId":"user-ada","properties":{"note":"kept"}}`, http.StatusOK},
		{http.MethodPost, itemURL + "/reject", `{"userId":"user-ada","reason":"Out of scope"}`, http.StatusOK},
		{http.MethodPost, itemURL + "/reopen", `{"userId":"user-ada"}`, http.StatusOK},
	} {
		status, raw = callJSON(t, srv, tc.method, tc.path, tc.body)
		if status != tc.status {
			t.Fatalf("%s %s -> %d %s", tc.method, tc.path, status, raw)
		}
		body := decodeObject(t, raw)
		if items, ok := body["items"].([]any); ok {
			if len(items) != 1 {
				t.Fatalf("list %s", raw)
			}
			body, _ = items[0].(map[string]any)
		}
		assertProject(t, body, project, "Alpha")
	}

	when := time.Date(2026, 12, 25, 8, 0, 0, 0, time.UTC)
	station := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	entry := work.Entry{Item: items.Item{
		ID: id, Title: "Held", CreatedBy: "Ada Lovelace", Status: "in_progress",
		StationID: &station, CreatedAt: when, StatusChangedAt: when,
		Project: &items.ProjectRef{ID: project, Name: "Alpha"},
	}}
	workSrv := httptest.NewServer(httpapi.Router(httpapi.New(items.New(store, store), nil, nil, nil, nil, nil, nil).WithWork(workBox{[]work.Entry{entry}})))
	t.Cleanup(workSrv.Close)
	status, raw = callJSON(t, workSrv, http.MethodGet, "/v1/work?role=builder", "")
	listed := decodeObject(t, raw)
	if status != http.StatusOK {
		t.Fatalf("work %d %s", status, raw)
	}
	rows, _ := listed["work"].([]any)
	if len(rows) != 1 {
		t.Fatalf("work %s", raw)
	}
	row, _ := rows[0].(map[string]any)
	item, _ := row["item"].(map[string]any)
	assertProject(t, item, project, "Alpha")

	stub := &revStub{item: items.Item{
		ID: id, Title: "Held", CreatedBy: "Ada Lovelace", Status: "in_progress",
		Project: &items.ProjectRef{ID: project, Name: "Alpha"},
	}}
	reviewSrv := httptest.NewServer(httpapi.Router(httpapi.New(nil, nil, nil, stub, nil, nil, nil)))
	t.Cleanup(reviewSrv.Close)
	status, raw = callJSON(t, reviewSrv, http.MethodPost, "/v1/items/"+id+"/review", `{"userId":"user-ada","decision":"approve"}`)
	if status != http.StatusOK {
		t.Fatalf("review %d %s", status, raw)
	}
	assertProject(t, decodeObject(t, raw), project, "Alpha")
}

func TestBD_ITEM_05_PatchSetsClearsAndKeepsProject(t *testing.T) {
	srv, store, project := itemProjectReady(t)
	other := createProject(t, srv, store, "Beta")
	status, raw := callJSON(t, srv, http.MethodPost, "/v1/items", `{"userId":"user-ada","title":"Held"}`)
	created := decodeObject(t, raw)
	if status != http.StatusCreated {
		t.Fatalf("create %d %s", status, raw)
	}
	id, _ := created["id"].(string)
	itemURL := "/v1/items/" + id

	status, raw = callJSON(t, srv, http.MethodPatch, itemURL, `{"userId":"user-ada","revision":1,"projectId":"`+project+`"}`)
	if status != http.StatusOK {
		t.Fatalf("set %d %s", status, raw)
	}
	assertProject(t, decodeObject(t, raw), project, "Alpha")

	status, raw = callJSON(t, srv, http.MethodPatch, itemURL, `{"userId":"user-ada","revision":1,"title":"Held"}`)
	if status != http.StatusOK {
		t.Fatalf("keep %d %s", status, raw)
	}
	assertProject(t, decodeObject(t, raw), project, "Alpha")

	status, raw = callJSON(t, srv, http.MethodPatch, itemURL, `{"userId":"user-ada","revision":1,"projectId":"`+other+`"}`)
	if status != http.StatusOK {
		t.Fatalf("switch %d %s", status, raw)
	}
	assertProject(t, decodeObject(t, raw), other, "Beta")

	status, raw = callJSON(t, srv, http.MethodPatch, itemURL, `{"userId":"user-ada","revision":1,"projectId":null}`)
	got := decodeObject(t, raw)
	if status != http.StatusOK || got["project"] != nil {
		t.Fatalf("clear %d %s", status, raw)
	}
}

func TestBD_ITEM_06_UnknownProjectIsRejected(t *testing.T) {
	srv, _, project := itemProjectReady(t)
	status, raw := callJSON(t, srv, http.MethodPost, "/v1/items", `{"userId":"user-ada","title":"Held"}`)
	created := decodeObject(t, raw)
	if status != http.StatusCreated {
		t.Fatalf("seed %d %s", status, raw)
	}
	id, _ := created["id"].(string)
	missing := "99999999-9999-4999-8999-999999999999"
	for _, body := range []string{
		`{"userId":"user-ada","title":"Bad","projectId":""}`,
		`{"userId":"user-ada","title":"Bad","projectId":"not-a-uuid"}`,
		`{"userId":"user-ada","title":"Bad","projectId":"` + missing + `"}`,
	} {
		status, raw = callJSON(t, srv, http.MethodPost, "/v1/items", body)
		if status != http.StatusBadRequest || !strings.Contains(raw, `"invalid_request"`) {
			t.Fatalf("post %s -> %d %s", body, status, raw)
		}
	}
	status, raw = callJSON(t, srv, http.MethodGet, "/v1/items", "")
	listed := decodeObject(t, raw)
	items, _ := listed["items"].([]any)
	if status != http.StatusOK || len(items) != 1 {
		t.Fatalf("stored %d %s", status, raw)
	}
	for _, body := range []string{
		`{"userId":"user-ada","revision":1,"projectId":""}`,
		`{"userId":"user-ada","revision":1,"projectId":"zzzzzzzz-zzzz-4zzz-8zzz-zzzzzzzzzzzz"}`,
		`{"userId":"user-ada","revision":1,"projectId":"` + missing + `"}`,
	} {
		status, raw = callJSON(t, srv, http.MethodPatch, "/v1/items/"+id, body)
		if status != http.StatusBadRequest || !strings.Contains(raw, `"invalid_request"`) {
			t.Fatalf("patch %s -> %d %s", body, status, raw)
		}
	}
	status, raw = callJSON(t, srv, http.MethodGet, "/v1/items/"+id, "")
	if status != http.StatusOK || decodeObject(t, raw)["project"] != nil {
		t.Fatalf("kept %d %s", status, raw)
	}
	for _, body := range []string{
		`{"userId":"user-ada","title":"Bad","projectId":1}`,
		`{"userId":"user-ada","title":"Bad","projectId":true}`,
	} {
		status, raw = callJSON(t, srv, http.MethodPost, "/v1/items", body)
		if status != http.StatusBadRequest || !strings.Contains(raw, `"invalid_request"`) || !strings.Contains(raw, "invalid JSON body") {
			t.Fatalf("type %s -> %d %s", body, status, raw)
		}
	}
	for _, body := range []string{
		`{"userId":"user-ada","revision":1,"projectId":1}`,
		`{"userId":"user-ada","revision":1,"projectId":false}`,
	} {
		status, raw = callJSON(t, srv, http.MethodPatch, "/v1/items/"+id, body)
		if status != http.StatusBadRequest || !strings.Contains(raw, `"invalid_request"`) || !strings.Contains(raw, "invalid JSON body") {
			t.Fatalf("patch type %s -> %d %s", body, status, raw)
		}
	}
	_ = project
}

func TestBD_ITEM_07_ProjectOnlyEditKeepsRevision(t *testing.T) {
	srv, _, project := itemProjectReady(t)
	status, raw := callJSON(t, srv, http.MethodPost, "/v1/items", `{"userId":"user-ada","title":"Held","description":"d"}`)
	created := decodeObject(t, raw)
	if status != http.StatusCreated {
		t.Fatalf("create %d %s", status, raw)
	}
	id, _ := created["id"].(string)
	status, raw = callJSON(t, srv, http.MethodPatch, "/v1/items/"+id, `{"userId":"user-ada","revision":1,"projectId":"`+project+`"}`)
	got := decodeObject(t, raw)
	if status != http.StatusOK || got["revision"] != float64(1) || got["title"] != "Held" {
		t.Fatalf("edit %d %s", status, raw)
	}
	assertProject(t, got, project, "Alpha")
	status, raw = callJSON(t, srv, http.MethodGet, "/v1/items/"+id+"/revisions", "")
	if status != http.StatusOK || !strings.Contains(raw, `"revisions":[]`) {
		t.Fatalf("revisions %d %s", status, raw)
	}
}

func TestBD_ITEM_08_PatchErrorOrder(t *testing.T) {
	srv, _, project := itemProjectReady(t)
	status, raw := callJSON(t, srv, http.MethodPost, "/v1/items", `{"userId":"user-ada","title":"Held"}`)
	created := decodeObject(t, raw)
	if status != http.StatusCreated {
		t.Fatalf("create %d %s", status, raw)
	}
	id, _ := created["id"].(string)
	missingItem := "11111111-1111-4111-8111-111111111111"
	missingProject := "99999999-9999-4999-8999-999999999999"

	status, raw = callJSON(t, srv, http.MethodPatch, "/v1/items/"+missingItem, `{"userId":"user-ada","revision":1,"projectId":"`+missingProject+`"}`)
	if status != http.StatusNotFound || !strings.Contains(raw, `"not_found"`) {
		t.Fatalf("unknown item %d %s", status, raw)
	}

	status, raw = callJSON(t, srv, http.MethodPatch, "/v1/items/"+id, `{"userId":"user-ada","revision":1,"title":"Next"}`)
	if status != http.StatusOK {
		t.Fatalf("bump %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodPatch, "/v1/items/"+id, `{"userId":"user-ada","revision":1,"projectId":"`+missingProject+`"}`)
	if status != http.StatusConflict || !strings.Contains(raw, `"stale_revision"`) {
		t.Fatalf("stale %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodGet, "/v1/items/"+id, "")
	got := decodeObject(t, raw)
	if status != http.StatusOK || got["title"] != "Next" || got["project"] != nil || got["revision"] != float64(2) {
		t.Fatalf("unchanged %d %s", status, raw)
	}

	status, raw = callJSON(t, srv, http.MethodPatch, "/v1/items/"+id, `{"userId":"user-ada","revision":2,"projectId":"`+missingProject+`"}`)
	if status != http.StatusBadRequest || !strings.Contains(raw, `"invalid_request"`) {
		t.Fatalf("unknown project %d %s", status, raw)
	}
	_ = project
}

func TestBD_ITEM_11_ProjectChangeKeepsStationAndStatus(t *testing.T) {
	srv, store, project := itemProjectReady(t)
	status, raw := callJSON(t, srv, http.MethodPost, "/v1/items", `{"userId":"user-ada","title":"Inbox"}`)
	created := decodeObject(t, raw)
	if status != http.StatusCreated {
		t.Fatalf("create %d %s", status, raw)
	}
	id, _ := created["id"].(string)
	status, raw = callJSON(t, srv, http.MethodPatch, "/v1/items/"+id, `{"userId":"user-ada","revision":1,"projectId":"`+project+`"}`)
	got := decodeObject(t, raw)
	if status != http.StatusOK || got["stationId"] != nil || got["status"] != "in_progress" {
		t.Fatalf("inbox %d %s", status, raw)
	}
	assertProject(t, got, project, "Alpha")

	station := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	store.mu.Lock()
	store.rows[0].StationID = &station
	store.rows[0].Status = "awaiting_review"
	store.mu.Unlock()
	status, raw = callJSON(t, srv, http.MethodPost, "/v1/items/"+id+"/reject", `{"userId":"user-ada","reason":"Later"}`)
	if status != http.StatusOK {
		t.Fatalf("reject %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodPatch, "/v1/items/"+id, `{"userId":"user-ada","revision":1,"projectId":null}`)
	got = decodeObject(t, raw)
	if status != http.StatusOK || got["status"] != "rejected" || got["stationId"] != station || got["project"] != nil {
		t.Fatalf("rejected %d %s", status, raw)
	}
}

func TestBD_ITEM_12_RenameShowsCurrentName(t *testing.T) {
	srv, store, project := itemProjectReady(t)
	status, raw := callJSON(t, srv, http.MethodPost, "/v1/items", `{"userId":"user-ada","title":"Held","projectId":"`+project+`"}`)
	created := decodeObject(t, raw)
	if status != http.StatusCreated {
		t.Fatalf("create %d %s", status, raw)
	}
	id, _ := created["id"].(string)
	status, raw = callJSON(t, srv, http.MethodPatch, "/v1/projects/"+project, `{"name":"Renamed"}`)
	if status != http.StatusOK {
		t.Fatalf("rename %d %s", status, raw)
	}
	store.mu.Lock()
	store.projects[project] = "Renamed"
	store.mu.Unlock()
	status, raw = callJSON(t, srv, http.MethodGet, "/v1/items/"+id, "")
	if status != http.StatusOK {
		t.Fatalf("get %d %s", status, raw)
	}
	assertProject(t, decodeObject(t, raw), project, "Renamed")
}

func TestBD_ITEM_13_TextAndProjectEditTogether(t *testing.T) {
	srv, _, project := itemProjectReady(t)
	status, raw := callJSON(t, srv, http.MethodPost, "/v1/items", `{"userId":"user-ada","title":"Held"}`)
	created := decodeObject(t, raw)
	if status != http.StatusCreated {
		t.Fatalf("create %d %s", status, raw)
	}
	id, _ := created["id"].(string)
	status, raw = callJSON(t, srv, http.MethodPatch, "/v1/items/"+id, `{"userId":"user-ada","revision":1,"title":"Next","projectId":"`+project+`"}`)
	got := decodeObject(t, raw)
	if status != http.StatusOK || got["title"] != "Next" || got["revision"] != float64(2) {
		t.Fatalf("edit %d %s", status, raw)
	}
	assertProject(t, got, project, "Alpha")
	status, raw = callJSON(t, srv, http.MethodGet, "/v1/items/"+id+"/revisions", "")
	if status != http.StatusOK || !strings.Contains(raw, `"revision":1`) || !strings.Contains(raw, `"title":"Held"`) {
		t.Fatalf("revisions %d %s", status, raw)
	}
}

func itemProjectServer(t *testing.T) (*httptest.Server, *apiStore) {
	t.Helper()
	store := newAPIStore()
	store.users["user-ada"] = "Ada Lovelace"
	srv := httptest.NewServer(httpapi.Router(httpapi.New(items.New(store, store), nil, nil, nil, nil, nil, nil).WithProjects(projects.New(newProjectMem()))))
	t.Cleanup(srv.Close)
	return srv, store
}

func itemProjectReady(t *testing.T) (*httptest.Server, *apiStore, string) {
	t.Helper()
	srv, store := itemProjectServer(t)
	return srv, store, createProject(t, srv, store, "Alpha")
}

func createProject(t *testing.T, srv *httptest.Server, store *apiStore, name string) string {
	t.Helper()
	status, raw := callJSON(t, srv, http.MethodPost, "/v1/projects", `{"name":"`+name+`"}`)
	var created projectBody
	if status != http.StatusCreated || json.Unmarshal([]byte(raw), &created) != nil || created.ID == "" {
		t.Fatalf("project %d %s", status, raw)
	}
	store.mu.Lock()
	store.projects[created.ID] = created.Name
	store.mu.Unlock()
	return created.ID
}

func assertProject(t *testing.T, body map[string]any, id, name string) {
	t.Helper()
	project, _ := body["project"].(map[string]any)
	if project == nil || project["id"] != id || project["name"] != name {
		t.Fatalf("project %+v want %s %s", body["project"], id, name)
	}
	if len(project) != 2 {
		t.Fatalf("project keys %+v", project)
	}
}
