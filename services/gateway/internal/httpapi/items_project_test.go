package httpapi_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/gateway/internal/board"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/httpapi" // pragma: allowlist secret
)

const (
	projectGoblinery = "7a310000-0000-4000-8000-000000000001"
	projectOther     = "7a310000-0000-4000-8000-000000000002"
	projectUnknown   = "00000000-0000-4000-8000-000000000099"
	itemWithProject  = "11111111-1111-4111-8111-111111111101"
	itemNoProject    = "11111111-1111-4111-8111-111111111102"
)

type itemProjectJSON struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Project *struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"project"`
}

func projectBoard() *fakeBoard {
	return &fakeBoard{projects: map[string]string{
		projectGoblinery: "Goblinery",
		projectOther:     "Other",
	}}
}

func decodeItemProject(t *testing.T, raw []byte) itemProjectJSON {
	t.Helper()
	var got itemProjectJSON
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	return got
}

func TestCreateItemWithProject(t *testing.T) {
	items := projectBoard()
	srv := artifactServer(t, adaUser(), items, nil)
	resp := keyCall(t, srv, http.MethodPost, "/api/items", `{"title":"Pan the map","projectId":"`+projectGoblinery+`"}`, "", "assemble", "sess")
	raw := []byte(readBody(t, resp))
	got := decodeItemProject(t, raw)
	if resp.StatusCode != http.StatusCreated || got.Title != "Pan the map" || got.Project == nil || got.Project.ID != projectGoblinery || got.Project.Name != "Goblinery" {
		t.Fatalf("%d %s", resp.StatusCode, raw)
	}
	if items.lastIn.ProjectID == nil || *items.lastIn.ProjectID != projectGoblinery {
		t.Fatalf("forwarded %#v", items.lastIn.ProjectID)
	}
}

func TestCreateItemWithoutProject(t *testing.T) {
	items := projectBoard()
	srv := artifactServer(t, adaUser(), items, nil)
	for _, body := range []string{`{"title":"Pan the map"}`, `{"title":"Pan the map","projectId":null}`} {
		resp := keyCall(t, srv, http.MethodPost, "/api/items", body, "", "assemble", "sess")
		raw := []byte(readBody(t, resp))
		got := decodeItemProject(t, raw)
		if resp.StatusCode != http.StatusCreated || got.Project != nil || !strings.Contains(string(raw), `"project":null`) {
			t.Fatalf("%s -> %d %s", body, resp.StatusCode, raw)
		}
		if items.lastIn.ProjectID != nil {
			t.Fatalf("%s forwarded %#v", body, items.lastIn.ProjectID)
		}
	}
}

func TestCreateItemUnknownOrMalformedProject(t *testing.T) {
	items := projectBoard()
	srv := artifactServer(t, adaUser(), items, nil)
	for _, id := range []string{projectUnknown, "bad"} {
		resp := keyCall(t, srv, http.MethodPost, "/api/items", `{"title":"Pan","projectId":"`+id+`"}`, "", "assemble", "sess")
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("%s %d", id, resp.StatusCode)
		}
		assertExactError(t, resp, "invalid_request", "projectId must name a stored project")
	}
}

func TestUpdateItemProject(t *testing.T) {
	when := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	items := projectBoard()
	items.add(board.Item{
		ID: itemWithProject, Title: "Map", CreatedBy: "Ada Lovelace", CreatedAt: when,
		Status: "in_progress", StatusChangedAt: when, Revision: 1,
		Project: &board.ItemProject{ID: projectGoblinery, Name: "Goblinery"},
	})
	srv := artifactServer(t, adaUser(), items, nil)

	moved := keyCall(t, srv, http.MethodPatch, itemPath(itemWithProject), `{"revision":1,"projectId":"`+projectOther+`"}`, "", "assemble", "sess")
	raw := []byte(readBody(t, moved))
	got := decodeItemProject(t, raw)
	if moved.StatusCode != http.StatusOK || got.Project == nil || got.Project.ID != projectOther || got.Project.Name != "Other" {
		t.Fatalf("set %d %s", moved.StatusCode, raw)
	}
	if !items.editIn.HasProjectID || items.editIn.ProjectID == nil || *items.editIn.ProjectID != projectOther {
		t.Fatalf("set forwarded %+v", items.editIn)
	}

	cleared := keyCall(t, srv, http.MethodPatch, itemPath(itemWithProject), `{"revision":1,"projectId":null}`, "", "assemble", "sess")
	raw = []byte(readBody(t, cleared))
	got = decodeItemProject(t, raw)
	if cleared.StatusCode != http.StatusOK || got.Project != nil || !strings.Contains(string(raw), `"project":null`) {
		t.Fatalf("clear %d %s", cleared.StatusCode, raw)
	}
	if !items.editIn.HasProjectID || items.editIn.ProjectID != nil {
		t.Fatalf("clear forwarded %+v", items.editIn)
	}
}

func TestUpdateItemOmitsProjectKeepsCurrent(t *testing.T) {
	when := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	items := projectBoard()
	items.add(board.Item{
		ID: itemWithProject, Title: "Map", CreatedBy: "Ada Lovelace", CreatedAt: when,
		Status: "in_progress", StatusChangedAt: when, Revision: 1,
		Project: &board.ItemProject{ID: projectGoblinery, Name: "Goblinery"},
	})
	srv := artifactServer(t, adaUser(), items, nil)
	resp := keyCall(t, srv, http.MethodPatch, itemPath(itemWithProject), `{"revision":1,"title":"Renamed"}`, "", "assemble", "sess")
	raw := []byte(readBody(t, resp))
	got := decodeItemProject(t, raw)
	if resp.StatusCode != http.StatusOK || got.Title != "Renamed" || got.Project == nil || got.Project.ID != projectGoblinery || got.Project.Name != "Goblinery" {
		t.Fatalf("%d %s", resp.StatusCode, raw)
	}
	if items.editIn.HasProjectID {
		t.Fatalf("omitted project was forwarded %+v", items.editIn)
	}
}

func TestUpdateItemUnknownOrMalformedProject(t *testing.T) {
	when := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	items := projectBoard()
	items.add(board.Item{
		ID: itemWithProject, Title: "Map", CreatedBy: "Ada Lovelace", CreatedAt: when,
		Status: "in_progress", StatusChangedAt: when, Revision: 1,
	})
	srv := artifactServer(t, adaUser(), items, nil)
	for _, body := range []string{`{"revision":1,"projectId":"bad"}`, `{"revision":1,"projectId":"` + projectUnknown + `"}`} {
		resp := keyCall(t, srv, http.MethodPatch, itemPath(itemWithProject), body, "", "assemble", "sess")
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("%s %d", body, resp.StatusCode)
		}
		assertExactError(t, resp, "invalid_request", "projectId must name a stored project")
	}
}

func TestUpdateItemStaleRevisionWithProject(t *testing.T) {
	items := projectBoard()
	items.editErr = &board.APIError{Status: http.StatusConflict, Code: "stale_revision", Message: "item was changed by someone else"}
	srv := artifactServer(t, adaUser(), items, nil)
	resp := keyCall(t, srv, http.MethodPatch, itemPath(itemWithProject), `{"revision":1,"projectId":"`+projectGoblinery+`"}`, "", "assemble", "sess")
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("%d", resp.StatusCode)
	}
	assertExactError(t, resp, "stale_revision", "item was changed by someone else")
}

func TestListItemsByProject(t *testing.T) {
	when := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	items := projectBoard()
	items.add(board.Item{
		ID: itemWithProject, Title: "P1 work", CreatedAt: when, Status: "in_progress", StatusChangedAt: when,
		Project: &board.ItemProject{ID: projectGoblinery, Name: "Goblinery"},
	})
	items.add(board.Item{
		ID: itemNoProject, Title: "P2 work", CreatedAt: when.Add(time.Minute), Status: "in_progress", StatusChangedAt: when,
		Project: &board.ItemProject{ID: projectOther, Name: "Other"},
	})
	items.add(board.Item{
		ID: "11111111-1111-4111-8111-111111111103", Title: "Free", CreatedAt: when.Add(2 * time.Minute), Status: "done", StatusChangedAt: when,
	})
	srv := artifactServer(t, adaUser(), items, nil)

	filtered := keyCall(t, srv, http.MethodGet, "/api/items?projectId="+projectGoblinery+"&status=in_progress&limit=5", "", "", "", "sess")
	raw := readBody(t, filtered)
	var page struct {
		Items      []itemProjectJSON `json:"items"`
		NextCursor *string           `json:"nextCursor"`
	}
	if filtered.StatusCode != http.StatusOK || json.Unmarshal([]byte(raw), &page) != nil || len(page.Items) != 1 || page.Items[0].ID != itemWithProject || page.Items[0].Project == nil || page.Items[0].Project.Name != "Goblinery" {
		t.Fatalf("filter %d %s", filtered.StatusCode, raw)
	}
	got := items.pageQueries[len(items.pageQueries)-1]
	if queryString(got.ProjectID) != projectGoblinery || queryString(got.Status) != "in_progress" || queryString(got.Limit) != "5" {
		t.Fatalf("query %+v", got)
	}

	none := keyCall(t, srv, http.MethodGet, "/api/items?projectId=none", "", "", "", "sess")
	raw = readBody(t, none)
	if none.StatusCode != http.StatusOK || json.Unmarshal([]byte(raw), &page) != nil || len(page.Items) != 1 || page.Items[0].Project != nil || !strings.Contains(raw, `"project":null`) {
		t.Fatalf("none %d %s", none.StatusCode, raw)
	}

	unknown := keyCall(t, srv, http.MethodGet, "/api/items?projectId="+projectUnknown, "", "", "", "sess")
	raw = readBody(t, unknown)
	if unknown.StatusCode != http.StatusOK || json.Unmarshal([]byte(raw), &page) != nil || page.Items == nil || len(page.Items) != 0 || page.NextCursor != nil || !strings.Contains(raw, `"items":[]`) || !strings.Contains(raw, `"nextCursor":null`) {
		t.Fatalf("unknown %d %s", unknown.StatusCode, raw)
	}
}

func TestListItemsInvalidProjectFilter(t *testing.T) {
	items := projectBoard()
	srv := artifactServer(t, adaUser(), items, nil)
	for _, query := range []string{"projectId=", "projectId=bad", "projectId=not-a-uuid", "projectId=NONE"} {
		resp := keyCall(t, srv, http.MethodGet, "/api/items?"+query, "", "", "", "sess")
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("%s %d", query, resp.StatusCode)
		}
		assertExactError(t, resp, "invalid_request", "invalid request")
	}
	if len(items.pageQueries) != 0 {
		t.Fatalf("board called %+v", items.pageQueries)
	}
}

func TestItemResponsesIncludeProject(t *testing.T) {
	when := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	with := board.Item{
		ID: itemWithProject, Title: "Mapped", CreatedBy: "Ada Lovelace", CreatedAt: when,
		Status: "in_progress", StatusChangedAt: when, Revision: 1,
		Project: &board.ItemProject{ID: projectGoblinery, Name: "Goblinery"},
	}
	without := board.Item{
		ID: itemNoProject, Title: "Free", CreatedBy: "Ada Lovelace", CreatedAt: when,
		Status: "in_progress", StatusChangedAt: when, Revision: 1,
	}
	items := projectBoard()
	items.add(with)
	items.add(without)
	items.reviewReply = &with
	items.rejectReply = &with
	items.reopenReply = &without
	items.propsReply = &without
	items.workEntries = []board.WorkEntry{{
		Item:         with,
		Station:      board.WorkStation{ID: workStationID, Name: "Spec", Artifact: "Spec page"},
		Instructions: board.WorkInstructions{Guidelines: "Write the spec.", Role: "builder"},
	}, {
		Item:         without,
		Station:      board.WorkStation{ID: workStationID, Name: "Spec", Artifact: "Spec page"},
		Instructions: board.WorkInstructions{Guidelines: "Write the spec.", Role: "builder"},
	}}
	srv := artifactServer(t, adaUser(), items, nil)

	gotWith := keyCall(t, srv, http.MethodGet, itemPath(itemWithProject), "", "", "", "sess")
	raw := []byte(readBody(t, gotWith))
	item := decodeItemProject(t, raw)
	if gotWith.StatusCode != http.StatusOK || item.Project == nil || item.Project.ID != projectGoblinery || item.Project.Name != "Goblinery" {
		t.Fatalf("get with %d %s", gotWith.StatusCode, raw)
	}
	gotWithout := keyCall(t, srv, http.MethodGet, itemPath(itemNoProject), "", "", "", "sess")
	raw = []byte(readBody(t, gotWithout))
	item = decodeItemProject(t, raw)
	if gotWithout.StatusCode != http.StatusOK || item.Project != nil || !strings.Contains(string(raw), `"project":null`) {
		t.Fatalf("get without %d %s", gotWithout.StatusCode, raw)
	}

	listed := keyCall(t, srv, http.MethodGet, "/api/items", "", "", "", "sess")
	raw = []byte(readBody(t, listed))
	if listed.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"name":"Goblinery"`) || !strings.Contains(string(raw), `"project":null`) {
		t.Fatalf("list %d %s", listed.StatusCode, raw)
	}

	work := keyCall(t, srv, http.MethodGet, "/api/work?role=builder", "", "", "", "sess")
	raw = []byte(readBody(t, work))
	var workBody struct {
		Work []struct {
			Item itemProjectJSON `json:"item"`
		} `json:"work"`
	}
	if work.StatusCode != http.StatusOK || json.Unmarshal(raw, &workBody) != nil || len(workBody.Work) != 2 {
		t.Fatalf("work %d %s", work.StatusCode, raw)
	}
	if workBody.Work[0].Item.Project == nil || workBody.Work[0].Item.Project.Name != "Goblinery" || workBody.Work[1].Item.Project != nil {
		t.Fatalf("work projects %s", raw)
	}

	for _, tc := range []struct {
		method, path, body string
		wantName           string
		wantNull           bool
	}{
		{http.MethodPut, "/api/items/" + itemNoProject + "/properties", `{"properties":{"note":"keep"}}`, "", true},
		{http.MethodPost, "/api/items/" + itemWithProject + "/review", `{"decision":"approve"}`, "Goblinery", false},
		{http.MethodPost, "/api/items/" + itemWithProject + "/reject", `{"reason":"Out of scope"}`, "Goblinery", false},
		{http.MethodPost, "/api/items/" + itemNoProject + "/reopen", "", "", true},
	} {
		resp := keyCall(t, srv, tc.method, tc.path, tc.body, "", "assemble", "sess")
		raw = []byte(readBody(t, resp))
		got := decodeItemProject(t, raw)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s %s %d %s", tc.method, tc.path, resp.StatusCode, raw)
		}
		if tc.wantNull {
			if got.Project != nil || !strings.Contains(string(raw), `"project":null`) {
				t.Fatalf("%s %s %s", tc.method, tc.path, raw)
			}
			continue
		}
		if got.Project == nil || got.Project.Name != tc.wantName {
			t.Fatalf("%s %s %s", tc.method, tc.path, raw)
		}
	}
}

func TestItemProjectPreservedAuthCSRFAndSummary(t *testing.T) {
	when := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	from := stationFrom
	items := projectBoard()
	items.add(board.Item{
		ID: itemWithProject, Title: "P1", StationID: &from, CreatedAt: when, Status: "in_progress", StatusChangedAt: when,
		Project: &board.ItemProject{ID: projectGoblinery, Name: "Goblinery"},
	})
	items.add(board.Item{
		ID: itemNoProject, Title: "P2", StationID: &from, CreatedAt: when, Status: "in_progress", StatusChangedAt: when,
		Project: &board.ItemProject{ID: projectOther, Name: "Other"},
	})
	items.userIDs = []string{"user-ada", "user-ada"}
	line := &fakeStations{rows: summaryStations()}
	srv := keyGateway(t, adaUser(), line, items, nil)

	unauth := keyCall(t, srv, http.MethodGet, "/api/items?projectId="+projectGoblinery, "", "", "", "")
	if unauth.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauth %d", unauth.StatusCode)
	}
	assertExactError(t, unauth, "unauthenticated", "authentication required")

	csrf := keyCall(t, srv, http.MethodPost, "/api/items", `{"title":"Pan the map"}`, "", "", "sess")
	if csrf.StatusCode != http.StatusForbidden {
		t.Fatalf("csrf %d", csrf.StatusCode)
	}
	assertExactError(t, csrf, "forbidden", "missing X-Requested-With header")

	unknown := keyCall(t, srv, http.MethodPost, "/api/items", `{"title":"Pan the map","priority":1}`, "", "assemble", "sess")
	if unknown.StatusCode != http.StatusBadRequest {
		t.Fatalf("unknown field %d", unknown.StatusCode)
	}
	assertExactError(t, unknown, "invalid_request", "invalid JSON body")

	summary := keyCall(t, srv, http.MethodGet, "/api/line/summary", "", "", "", "sess")
	raw := readBody(t, summary)
	var got httpapi.LineSummary
	if summary.StatusCode != http.StatusOK || json.Unmarshal([]byte(raw), &got) != nil {
		t.Fatalf("summary %d %s", summary.StatusCode, raw)
	}
	if len(got.Stations) == 0 || got.Stations[0].Counts.InProgress != 2 {
		t.Fatalf("counts %+v", got.Stations)
	}
	if len(items.pageQueries) == 0 {
		t.Fatal("summary did not list items")
	}
	for _, q := range items.pageQueries {
		if q.ProjectID != nil {
			t.Fatalf("summary filtered by project %+v", q)
		}
	}
}
