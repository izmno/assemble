package store_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Izmno/assemble/pkg/item"                          // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/artifacts" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/changes"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/httpapi"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items"     // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/messages"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/projects"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/review"    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/stations"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/store"     // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/work"      // pragma: allowlist secret
)

func TestBD_ITEM_04_MySQLExistingItemsHaveNoProject(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	if err := store.Steps(testDSN, -10); err != nil {
		t.Fatal(err)
	}
	if version, dirty := migrationVersion(ctx, t, db); version != 19 || dirty {
		t.Fatalf("version %d dirty %v", version, dirty)
	}
	const id = "11111111-1111-4111-8111-111111111111"
	if _, err := db.ExecContext(ctx, `
		INSERT INTO board_items (id, title, created_by, created_at, status, status_changed_at)
		VALUES (?, 'Kept', 'user-ada', '2026-12-11 12:00:00.000000', 'in_progress', '2026-12-11 12:00:00.000000')`, id); err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	if version, dirty := migrationVersion(ctx, t, db); version != 29 || dirty {
		t.Fatalf("up %d dirty %v", version, dirty)
	}
	got, err := store.NewMySQL(db).Get(ctx, id)
	if err != nil || got.ProjectID != nil || got.Project != nil {
		t.Fatalf("%v %+v", err, got)
	}
}

func TestBD_ITEM_03_MySQLItemAnswersIncludeProject(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	db := migrated(ctx, t)
	h := itemProjectMySQL(t, db)
	project := postProjectID(t, h, "Alpha")
	status, raw := serveJSON(t, h, http.MethodPost, "/v1/items", `{"userId":"user-ada","title":"Held","projectId":"`+project+`"}`)
	created := decodeMap(t, raw)
	if status != http.StatusCreated {
		t.Fatalf("create %d %s", status, raw)
	}
	assertNamedProject(t, created, project, "Alpha")
	id, _ := created["id"].(string)

	station := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	if _, err := db.ExecContext(ctx, `UPDATE board_items SET station_id = ?, status = 'in_progress' WHERE id = ?`, station, id); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		method, path, body string
		status             int
	}{
		{http.MethodGet, "/v1/items", "", http.StatusOK},
		{http.MethodGet, "/v1/items/" + id, "", http.StatusOK},
		{http.MethodPatch, "/v1/items/" + id, `{"userId":"user-ada","revision":1}`, http.StatusOK},
		{http.MethodPut, "/v1/items/" + id + "/properties", `{"userId":"user-ada","properties":{"note":"kept"}}`, http.StatusOK},
		{http.MethodGet, "/v1/work?role=builder", "", http.StatusOK},
	} {
		status, raw = serveJSON(t, h, tc.method, tc.path, tc.body)
		if status != tc.status {
			t.Fatalf("%s %s -> %d %s", tc.method, tc.path, status, raw)
		}
		body := decodeMap(t, raw)
		switch {
		case body["items"] != nil:
			rows, _ := body["items"].([]any)
			if len(rows) != 1 {
				t.Fatalf("list %s", raw)
			}
			body, _ = rows[0].(map[string]any)
		case body["work"] != nil:
			rows, _ := body["work"].([]any)
			if len(rows) != 1 {
				t.Fatalf("work %s", raw)
			}
			row, _ := rows[0].(map[string]any)
			body, _ = row["item"].(map[string]any)
		}
		assertNamedProject(t, body, project, "Alpha")
	}

	status, raw = serveJSON(t, h, http.MethodPost, "/v1/items/"+id+"/reject", `{"userId":"user-ada","reason":"Later"}`)
	if status != http.StatusOK {
		t.Fatalf("reject %d %s", status, raw)
	}
	assertNamedProject(t, decodeMap(t, raw), project, "Alpha")
	status, raw = serveJSON(t, h, http.MethodPost, "/v1/items/"+id+"/reopen", `{"userId":"user-ada"}`)
	if status != http.StatusOK {
		t.Fatalf("reopen %d %s", status, raw)
	}
	assertNamedProject(t, decodeMap(t, raw), project, "Alpha")

	if _, err := db.ExecContext(ctx, `UPDATE board_items SET status = 'awaiting_review' WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO board_artifacts (id, item_id, station_id, version, status, created_by, created_at)
		VALUES (?, ?, ?, 1, 'current', 'user-ada', '2026-12-12 08:00:00')`, id, id, station); err != nil {
		t.Fatal(err)
	}
	status, raw = serveJSON(t, h, http.MethodPost, "/v1/items/"+id+"/review", `{"userId":"user-ada","decision":"approve"}`)
	if status != http.StatusOK {
		t.Fatalf("review %d %s", status, raw)
	}
	assertNamedProject(t, decodeMap(t, raw), project, "Alpha")
}

func TestBD_ITEM_09_MySQLProjectChangeWritesOneItemChanged(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := migrated(ctx, t)
	users := &directory{names: map[string]string{"user-ada": "Ada Lovelace"}}
	svc := items.New(store.NewMySQL(db), users)
	proj := projects.New(store.NewProjects(db))
	createdProject, err := proj.Create(ctx, "Alpha", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	created, err := svc.Create(ctx, "user-ada", item.Input{Title: "Held"})
	if err != nil {
		t.Fatal(err)
	}
	before := changeCount(ctx, t, db, created.ID, "item.changed")
	got, err := svc.Edit(ctx, created.ID, items.Edit{UserID: "user-ada", Revision: 1, HasProject: true, ProjectID: &createdProject.ID})
	if err != nil || got.Project == nil || got.Project.ID != createdProject.ID || got.Revision != 1 {
		t.Fatalf("%v %+v", err, got)
	}
	if changeCount(ctx, t, db, created.ID, "item.changed") != before+1 {
		t.Fatal("project change")
	}
	if _, err := svc.Edit(ctx, created.ID, items.Edit{UserID: "user-ada", Revision: 1, HasProject: true, ProjectID: &createdProject.ID}); err != nil {
		t.Fatal(err)
	}
	if changeCount(ctx, t, db, created.ID, "item.changed") != before+1 {
		t.Fatal("same project")
	}
}

func TestBD_ITEM_10_MySQLConcurrentProjectEditsBothSucceed(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := migrated(ctx, t)
	users := &directory{names: map[string]string{"user-ada": "Ada Lovelace"}}
	svc := items.New(store.NewMySQL(db), users)
	proj := projects.New(store.NewProjects(db))
	left, err := proj.Create(ctx, "Left", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	right, err := proj.Create(ctx, "Right", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	created, err := svc.Create(ctx, "user-ada", item.Input{Title: "Held"})
	if err != nil {
		t.Fatal(err)
	}
	ids := []string{left.ID, right.ID}
	results := make([]error, 2)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range ids {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			_, results[i] = svc.Edit(ctx, created.ID, items.Edit{UserID: "user-ada", Revision: 1, HasProject: true, ProjectID: &ids[i]})
		}(i)
	}
	close(start)
	wg.Wait()
	if results[0] != nil || results[1] != nil {
		t.Fatalf("%v", results)
	}
	got, err := svc.Get(ctx, created.ID)
	if err != nil || got.Revision != 1 || got.Project == nil || (got.Project.ID != left.ID && got.Project.ID != right.ID) {
		t.Fatalf("%v %+v", err, got)
	}
}

func TestBD_ITEM_11_MySQLRejectedAndInboxKeepPlacement(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := migrated(ctx, t)
	users := &directory{names: map[string]string{"user-ada": "Ada Lovelace"}}
	svc := items.New(store.NewMySQL(db), users)
	proj := projects.New(store.NewProjects(db))
	createdProject, err := proj.Create(ctx, "Alpha", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	inbox, err := svc.Create(ctx, "user-ada", item.Input{Title: "Inbox"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := svc.Edit(ctx, inbox.ID, items.Edit{UserID: "user-ada", Revision: 1, HasProject: true, ProjectID: &createdProject.ID})
	if err != nil || got.StationID != nil || got.Status != items.StatusInProgress || got.Project == nil {
		t.Fatalf("inbox %v %+v", err, got)
	}
	station := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	if _, err := db.ExecContext(ctx, `UPDATE board_items SET station_id = ?, status = 'awaiting_review' WHERE id = ?`, station, inbox.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Reject(ctx, inbox.ID, "user-ada", "Later"); err != nil {
		t.Fatal(err)
	}
	got, err = svc.Edit(ctx, inbox.ID, items.Edit{UserID: "user-ada", Revision: 1, HasProject: true, ProjectID: nil})
	if err != nil || got.Status != items.StatusRejected || got.StationID == nil || *got.StationID != station || got.Project != nil {
		t.Fatalf("rejected %v %+v", err, got)
	}
}

func TestBD_ITEM_12_MySQLRenameShowsCurrentName(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := migrated(ctx, t)
	users := &directory{names: map[string]string{"user-ada": "Ada Lovelace"}}
	svc := items.New(store.NewMySQL(db), users)
	proj := projects.New(store.NewProjects(db))
	createdProject, err := proj.Create(ctx, "Alpha", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	created, err := svc.CreateIn(ctx, "user-ada", item.Input{Title: "Held"}, nil, &createdProject.ID)
	if err != nil || created.Project == nil || created.Project.Name != "Alpha" {
		t.Fatalf("%v %+v", err, created)
	}
	if _, err := proj.Update(ctx, createdProject.ID, projects.Patch{HasName: true, Name: strPtr("Renamed")}); err != nil {
		t.Fatal(err)
	}
	got, err := svc.Get(ctx, created.ID)
	if err != nil || got.Project == nil || got.Project.Name != "Renamed" || got.Project.ID != createdProject.ID {
		t.Fatalf("%v %+v", err, got)
	}
}

func TestBD_ITEM_13_MySQLNumbersStaySharedAndTextEditStillVersions(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := migrated(ctx, t)
	users := &directory{names: map[string]string{"user-ada": "Ada Lovelace"}}
	svc := items.New(store.NewMySQL(db), users)
	proj := projects.New(store.NewProjects(db))
	alpha, err := proj.Create(ctx, "Alpha", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	beta, err := proj.Create(ctx, "Beta", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	first, err := svc.CreateIn(ctx, "user-ada", item.Input{Title: "One"}, nil, &alpha.ID)
	if err != nil {
		t.Fatal(err)
	}
	second, err := svc.CreateIn(ctx, "user-ada", item.Input{Title: "Two"}, nil, &beta.ID)
	if err != nil {
		t.Fatal(err)
	}
	if first.Number == second.Number || first.Number < 1 || second.Number < 1 {
		t.Fatalf("numbers %d %d", first.Number, second.Number)
	}
	before := changeCount(ctx, t, db, first.ID, "item.changed")
	title := "Next"
	got, err := svc.Edit(ctx, first.ID, items.Edit{UserID: "user-ada", Revision: 1, Title: &title, HasProject: true, ProjectID: &beta.ID})
	if err != nil || got.Title != "Next" || got.Revision != 2 || got.Project == nil || got.Project.ID != beta.ID {
		t.Fatalf("%v %+v", err, got)
	}
	revs, err := svc.Revisions(ctx, first.ID)
	if err != nil || len(revs) != 1 || revs[0].Title != "One" {
		t.Fatalf("%v %+v", err, revs)
	}
	if changeCount(ctx, t, db, first.ID, "item.changed") != before+1 {
		t.Fatal("combined change")
	}
}

func TestBD_ITEM_08_MySQLStaleRevisionStoresNothing(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := migrated(ctx, t)
	users := &directory{names: map[string]string{"user-ada": "Ada Lovelace"}}
	svc := items.New(store.NewMySQL(db), users)
	proj := projects.New(store.NewProjects(db))
	createdProject, err := proj.Create(ctx, "Alpha", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	created, err := svc.Create(ctx, "user-ada", item.Input{Title: "Held"})
	if err != nil {
		t.Fatal(err)
	}
	title := "Next"
	if _, err := svc.Edit(ctx, created.ID, items.Edit{UserID: "user-ada", Revision: 1, Title: &title}); err != nil {
		t.Fatal(err)
	}
	_, err = svc.Edit(ctx, created.ID, items.Edit{UserID: "user-ada", Revision: 1, HasProject: true, ProjectID: &createdProject.ID})
	if !errors.Is(err, items.ErrStaleRevision) {
		t.Fatal(err)
	}
	got, err := svc.Get(ctx, created.ID)
	if err != nil || got.Title != "Next" || got.Project != nil || got.Revision != 2 {
		t.Fatalf("%v %+v", err, got)
	}
}

type itemProjectLine struct{}

func (itemProjectLine) Line(context.Context) ([]string, error) {
	return []string{"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"}, nil
}
func (itemProjectLine) Inspector(context.Context, string) (stations.Inspector, error) {
	return stations.Inspector{}, nil
}
func (itemProjectLine) SendBack(context.Context, string) (string, error) { return "any_earlier", nil }
func (itemProjectLine) Stations(context.Context) ([]stations.Station, error) {
	return []stations.Station{{ID: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", Name: "Build", Artifact: "text"}}, nil
}
func (itemProjectLine) Config(context.Context, string) (stations.Config, error) {
	return stations.Config{Guidelines: "g", BuilderInstructions: "b", InspectorInstructions: "i"}, nil
}
func (itemProjectLine) Agents(context.Context) ([]stations.Agent, error) {
	return nil, nil
}

func itemProjectMySQL(t *testing.T, db *sql.DB) http.Handler {
	t.Helper()
	users := &directory{names: map[string]string{"user-ada": "Ada Lovelace"}}
	line := itemProjectLine{}
	svc := items.New(store.NewMySQL(db), users)
	svc.SetStations(line)
	arts := artifacts.New(store.NewArtifacts(db), users)
	arts.SetDocs(&stubDocs{})
	arts.SetStations(line)
	jobs := work.New(store.NewWork(db), line, users)
	jobs.SetDocs(&stubDocs{})
	return httpapi.Router(httpapi.New(svc, messages.New(store.NewMessages(db), users), arts, review.New(store.NewReviews(db), users, line), db, nil, nil).
		WithWork(jobs).
		WithChanges(changes.New(store.NewChangeFeed(db))).
		WithProjects(projects.New(store.NewProjects(db))))
}

func serveJSON(t *testing.T, h http.Handler, method, path, body string) (int, string) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

func postProjectID(t *testing.T, h http.Handler, name string) string {
	t.Helper()
	status, raw := serveJSON(t, h, http.MethodPost, "/v1/projects", `{"name":"`+name+`"}`)
	var created struct {
		ID string `json:"id"`
	}
	if status != http.StatusCreated || json.Unmarshal([]byte(raw), &created) != nil || created.ID == "" {
		t.Fatalf("project %d %s", status, raw)
	}
	return created.ID
}

func decodeMap(t *testing.T, raw string) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal([]byte(raw), &body); err != nil {
		t.Fatalf("json %v %s", err, raw)
	}
	return body
}

func assertNamedProject(t *testing.T, body map[string]any, id, name string) {
	t.Helper()
	project, _ := body["project"].(map[string]any)
	if project == nil || project["id"] != id || project["name"] != name {
		t.Fatalf("project %+v", body)
	}
}
