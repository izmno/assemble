package httpapi_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/board/internal/artifacts" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/httpapi"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items"     // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/stations"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/work"      // pragma: allowlist secret
)

func TestInboxLineHTTP(t *testing.T) {
	const (
		spec   = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1"
		build  = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbb1"
		ground = "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
		proj   = "dddddddd-dddd-4ddd-8ddd-dddddddddddd"
	)
	store := newWorkRulesStore()
	store.line = []stations.Station{
		{ID: spec, LineID: "main", Name: "Spec", Artifact: "Page", Position: 1},
		{ID: build, LineID: ground, Name: "Build", Artifact: "Code", Position: 1},
	}
	store.cfg[spec] = stations.Config{Guidelines: "g", BuilderInstructions: "Write"}
	store.cfg[build] = stations.Config{Guidelines: "g", BuilderInstructions: "Implement"}
	at := time.Date(2026, 12, 28, 8, 0, 0, 0, time.UTC)
	line := ground
	pid := proj
	store.add(items.Record{
		ID: "logs", Title: "Smaller logs", UserID: workAda, CreatedAt: at, Status: "in_progress", StatusChangedAt: at,
		ProjectID: &pid, Project: &items.ProjectRef{ID: proj, Name: "Groundwork"}, ProjectLineID: &line,
	})
	svc := work.New(store, store, store)
	srv := httptest.NewServer(httpapi.Router(httpapi.New(nil, nil, nil, nil, nil, nil, nil).WithWork(svc)))
	t.Cleanup(srv.Close)

	raw := getWorkRaw(t, store, "/v1/work?role=builder")
	if !strings.Contains(raw, `"title":"Smaller logs"`) || !strings.Contains(raw, `"id":"`+build+`"`) || strings.Contains(raw, `"name":"Spec"`) {
		t.Fatalf("builder %s", raw)
	}
	only := getPath(t, srv.URL+"/v1/work?role=builder&stationId="+build)
	if !strings.Contains(only, `"title":"Smaller logs"`) {
		t.Fatalf("build %s", only)
	}
	other := getPath(t, srv.URL+"/v1/work?role=builder&stationId="+spec)
	if strings.Contains(other, `"title":"Smaller logs"`) {
		t.Fatalf("spec %s", other)
	}

	mem := newArtMem()
	mem.names[artUser] = "Ada"
	id := "22222222-2222-4222-8222-222222222222"
	mem.add(id, nil, "in_progress")
	arts := artifacts.New(mem, mem)
	arts.SetDocs(&stubDocs{})
	arts.SetStations(artLine{ids: []string{spec}})
	h := httpapi.Router(httpapi.New(nil, nil, arts, nil, nil, nil, nil))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/items/"+id+"/artifacts", strings.NewReader(`{"userId":"user-ada","content":"draft"}`)))
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), `"stationId":"`+spec+`"`) {
		t.Fatalf("submit %d %s", rec.Code, rec.Body.String())
	}
}

func getPath(t *testing.T, url string) string {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("%s -> %d %s", url, resp.StatusCode, body)
	}
	return string(body)
}
