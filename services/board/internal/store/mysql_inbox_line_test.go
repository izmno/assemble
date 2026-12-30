package store_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/pkg/item"                          // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/artifacts" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/claims"    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/httpapi"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items"     // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/projects"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/stations"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/store"     // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/work"      // pragma: allowlist secret
)

func TestMySQLInboxStartsOnProjectLine(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := migrated(ctx, t)
	const ada = "user-ada"
	users := &directory{names: map[string]string{ada: "Ada"}}
	line := twoLineStations{}
	itemSvc := items.New(store.NewMySQL(db), users)
	itemSvc.SetStations(line)
	proj := projects.New(store.NewProjects(db))
	proj.SetLines(line)
	created, err := proj.Create(ctx, "Groundwork", nil, strPtr(projectLineOther))
	if err != nil {
		t.Fatal(err)
	}
	inbox, err := itemSvc.CreateIn(ctx, ada, item.Input{Title: "Smaller logs"}, nil, &created.ID)
	if err != nil {
		t.Fatal(err)
	}
	arts := artifacts.New(store.NewArtifacts(db), users)
	arts.SetDocs(&stubDocs{})
	arts.SetStations(line)
	arts.SetProjectLines(store.NewProjects(db))
	jobs := work.New(store.NewWork(db), line, users)
	jobs.SetDocs(&stubDocs{})
	claimSvc := claims.New(store.NewClaims(db), users, line)
	claimSvc.SetProjectLines(store.NewProjects(db))
	h := httpapi.Router(httpapi.New(itemSvc, nil, arts, nil, nil, nil, nil).WithWork(jobs).WithClaims(claimSvc).WithProjects(proj))

	status, raw := boardJSON(ctx, t, h, http.MethodGet, "/v1/work?role=builder", "")
	if status != http.StatusOK || !strings.Contains(raw, `"title":"Smaller logs"`) || !strings.Contains(raw, `"id":"`+inboxBuild+`"`) {
		t.Fatalf("work %d %s", status, raw)
	}
	status, raw = boardJSON(ctx, t, h, http.MethodPost, "/v1/work/"+inbox.ID+"/claim", `{"role":"builder","userId":"`+ada+`"}`)
	if status != http.StatusOK {
		t.Fatalf("claim %d %s", status, raw)
	}
	var station string
	if err := db.QueryRowContext(ctx, `SELECT station_id FROM board_claims WHERE item_id = ?`, inbox.ID).Scan(&station); err != nil || station != inboxBuild {
		t.Fatalf("claim station %v %s", err, station)
	}
	got, err := itemSvc.Get(ctx, inbox.ID)
	if err != nil || got.StationID != nil {
		t.Fatalf("inbox %+v %v", got, err)
	}
	status, raw = boardJSON(ctx, t, h, http.MethodGet, "/v1/items/"+inbox.ID, "")
	if status != http.StatusOK || !strings.Contains(raw, `"stationId":null`) || !strings.Contains(raw, `"by":"Ada"`) {
		t.Fatalf("item %d %s", status, raw)
	}
	status, raw = boardJSON(ctx, t, h, http.MethodDelete, "/v1/work/"+inbox.ID+"/claim?userId="+ada, "")
	if status != http.StatusNoContent {
		t.Fatalf("release %d %s", status, raw)
	}
	status, raw = boardJSON(ctx, t, h, http.MethodPost, "/v1/items/"+inbox.ID+"/artifacts", `{"userId":"`+ada+`","content":"draft"}`)
	if status != http.StatusCreated || !strings.Contains(raw, `"stationId":"`+inboxBuild+`"`) {
		t.Fatalf("submit %d %s", status, raw)
	}
	if itemStation(ctx, t, db, inbox.ID) != inboxBuild {
		t.Fatal("item station")
	}

	held, err := itemSvc.CreateIn(ctx, ada, item.Input{Title: "Held"}, strPtr(inboxSpec), &created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := proj.Update(ctx, created.ID, projects.Patch{HasLineID: true, LineID: nil}); err != nil {
		t.Fatal(err)
	}
	kept, err := itemSvc.Get(ctx, held.ID)
	if err != nil || kept.StationID == nil || *kept.StationID != inboxSpec {
		t.Fatalf("held %+v %v", kept, err)
	}

	empty, err := proj.Create(ctx, "Empty", nil, strPtr(inboxEmptyLine))
	if err != nil {
		t.Fatal(err)
	}
	bare, err := itemSvc.CreateIn(ctx, ada, item.Input{Title: "Bare"}, nil, &empty.ID)
	if err != nil {
		t.Fatal(err)
	}
	status, raw = boardJSON(ctx, t, h, http.MethodGet, "/v1/work?role=builder", "")
	if status != http.StatusOK || strings.Contains(raw, `"title":"Bare"`) {
		t.Fatalf("empty listed %d %s", status, raw)
	}
	status, raw = boardJSON(ctx, t, h, http.MethodPost, "/v1/work/"+bare.ID+"/claim", `{"role":"builder","userId":"`+ada+`"}`)
	if status != http.StatusConflict || !strings.Contains(raw, `"no_stations"`) {
		t.Fatalf("empty claim %d %s", status, raw)
	}
	status, raw = boardJSON(ctx, t, h, http.MethodPost, "/v1/items/"+bare.ID+"/artifacts", `{"userId":"`+ada+`","content":"draft"}`)
	if status != http.StatusConflict || !strings.Contains(raw, `"no_stations"`) {
		t.Fatalf("empty submit %d %s", status, raw)
	}
}

const (
	inboxSpec      = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1"
	inboxBuild     = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbb1"
	inboxEmptyLine = "ffffffff-ffff-4fff-8fff-ffffffffffff"
)

type twoLineStations struct{}

func (twoLineStations) Lines(context.Context) ([]string, error) {
	return []string{projectLineMain, projectLineOther, inboxEmptyLine}, nil
}
func (twoLineStations) Line(context.Context) ([]string, error) {
	return []string{inboxSpec}, nil
}
func (twoLineStations) Stations(context.Context) ([]stations.Station, error) {
	return []stations.Station{
		{ID: inboxSpec, LineID: projectLineMain, Name: "Spec", Artifact: "Page", Position: 1},
		{ID: inboxBuild, LineID: projectLineOther, Name: "Build", Artifact: "Code", Position: 1},
	}, nil
}
func (twoLineStations) Config(context.Context, string) (stations.Config, error) {
	return stations.Config{Guidelines: "g", BuilderInstructions: "b"}, nil
}
func (twoLineStations) Inspector(context.Context, string) (stations.Inspector, error) {
	return stations.Inspector{}, nil
}
func (twoLineStations) Agents(context.Context) ([]stations.Agent, error) { return nil, nil }

func boardJSON(ctx context.Context, t *testing.T, h http.Handler, method, path, body string) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	var rdr io.Reader
	if body != "" {
		rdr = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, rdr)
	h.ServeHTTP(rec, req.WithContext(ctx))
	return rec.Code, rec.Body.String()
}
