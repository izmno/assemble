package httpapi_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestListItemsProjectFilter(t *testing.T) {
	srv, store := itemProjectServer(t)
	p1 := createProject(t, srv, store, "Alpha")
	p2 := createProject(t, srv, store, "Beta")
	createProjectItem(t, srv, "P1-old", p1)
	createProjectItem(t, srv, "P2-a", p2)
	createProjectItem(t, srv, "free-a", "")
	createProjectItem(t, srv, "P1-new", p1)
	createProjectItem(t, srv, "P2-b", p2)
	createProjectItem(t, srv, "free-b", "")
	createProjectItem(t, srv, "P2-c", p2)

	eqHTTP(t, getPage(t, srv.URL+"/v1/items?projectId="+p1), false, "P1-new", "P1-old")
	eqHTTP(t, getPage(t, srv.URL+"/v1/items?projectId="+strings.ToUpper(p1)), false, "P1-new", "P1-old")
	none := getPage(t, srv.URL+"/v1/items?projectId=none")
	eqHTTP(t, none, false, "free-b", "free-a")
	if !strings.Contains(none.raw, `"project":null`) {
		t.Fatalf("unassigned %s", none.raw)
	}
	unknown := getPage(t, srv.URL+"/v1/items?projectId=00000000-0000-4000-8000-000000000099")
	if unknown.status != http.StatusOK || !strings.Contains(unknown.raw, `"items":[]`) || !strings.Contains(unknown.raw, `"nextCursor":null`) {
		t.Fatalf("unknown %d %s", unknown.status, unknown.raw)
	}
	all := getPage(t, srv.URL+"/v1/items")
	if all.status != http.StatusOK || len(all.titles) != 7 {
		t.Fatalf("all %d %v", all.status, all.titles)
	}
	seen := map[string]bool{}
	for _, title := range all.titles {
		seen[title] = true
	}
	for _, title := range []string{"P1-old", "P1-new", "P2-a", "P2-b", "P2-c", "free-a", "free-b"} {
		if !seen[title] {
			t.Fatalf("missing %s in %v", title, all.titles)
		}
	}
}

func TestListItemsProjectFilterInvalid(t *testing.T) {
	srv, _, _ := itemProjectReady(t)
	for _, query := range []string{"projectId=", "projectId=NONE", "projectId=bad", "projectId=not-a-uuid"} {
		page := getPage(t, srv.URL+"/v1/items?"+query)
		if page.status != http.StatusBadRequest || !strings.Contains(page.raw, `"invalid_request"`) {
			t.Fatalf("%s -> %d %s", query, page.status, page.raw)
		}
	}
}

func TestListItemsProjectFilterCombinesAndPages(t *testing.T) {
	srv, store := itemProjectServer(t)
	p1 := createProject(t, srv, store, "Alpha")
	p2 := createProject(t, srv, store, "Beta")
	held := createProjectItem(t, srv, "map held", p1)
	createProjectItem(t, srv, "map inbox a", p1)
	createProjectItem(t, srv, "map inbox b", p1)
	createProjectItem(t, srv, "map inbox c", p1)
	createProjectItem(t, srv, "other inbox", p1)
	createProjectItem(t, srv, "map inbox p2", p2)
	station := "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee"
	placeListed(store, held, &station, "in_progress")

	page := getPage(t, srv.URL+"/v1/items?projectId="+p1+"&stationId=inbox&status=in_progress&q=map&limit=2")
	eqHTTP(t, page, true, "map inbox c", "map inbox b")
	if page.next == nil {
		t.Fatal(page.raw)
	}
	next := getPage(t, srv.URL+"/v1/items?projectId="+p1+"&stationId=inbox&status=in_progress&q=map&limit=2&cursor="+url.QueryEscape(*page.next))
	eqHTTP(t, next, false, "map inbox a")
}

func TestListItemsProjectFilterCapAfterFilter(t *testing.T) {
	srv, store := itemProjectServer(t)
	p1 := createProject(t, srv, store, "Alpha")
	p2 := createProject(t, srv, store, "Beta")
	createProjectItem(t, srv, "quiet", p1)
	for i := 0; i < 205; i++ {
		createProjectItem(t, srv, fmt.Sprintf("busy-%03d", i), p2)
	}
	page := getPage(t, srv.URL+"/v1/items?projectId="+p1)
	eqHTTP(t, page, false, "quiet")
}

func createProjectItem(t *testing.T, srv *httptest.Server, title, projectID string) string {
	t.Helper()
	body := `{"userId":"user-ada","title":"` + title + `"}`
	if projectID != "" {
		body = `{"userId":"user-ada","title":"` + title + `","projectId":"` + projectID + `"}`
	}
	status, raw := callJSON(t, srv, http.MethodPost, "/v1/items", body)
	var created struct {
		ID string `json:"id"`
	}
	if status != http.StatusCreated || json.Unmarshal([]byte(raw), &created) != nil || created.ID == "" {
		t.Fatalf("create %s %d %s", title, status, raw)
	}
	return created.ID
}
