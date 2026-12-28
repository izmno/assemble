package httpapi_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/board/internal/artifacts" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/httpapi"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items"     // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/work"      // pragma: allowlist secret
)

func TestListArtifactsIncludesStoredDocument(t *testing.T) {
	mem := newArtMem()
	mem.names[artUser] = "Ada"
	mem.add(artItem, &artStation, "in_progress")
	docs := &stubDocs{}
	svc := artifacts.New(mem, mem)
	svc.SetDocs(docs)
	when := time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC)
	svc.SetClock(func() time.Time { return when })
	h := httpapi.Router(httpapi.New(nil, nil, svc, nil, nil, nil, nil))

	status, raw := postArt(t, h, artItem, `{"userId":"user-ada","content":"# Draft"}`)
	if status != http.StatusCreated || !strings.Contains(raw, `"artifactId"`) || !strings.Contains(raw, `"mediaType":"text/markdown"`) || !strings.Contains(raw, `"type":"text"`) || !strings.Contains(raw, `"content":"# Draft"`) {
		t.Fatalf("submit %d %s", status, raw)
	}

	list := getArt(t, h, "/v1/items/"+artItem+"/artifacts")
	if list.Code != http.StatusOK {
		t.Fatalf("list %d %s", list.Code, list.Body.String())
	}
	got := decodeSummaries(t, list.Body.Bytes())
	if len(got) != 1 || got[0].Version != 1 || got[0].Type != "text" || got[0].ArtifactID == nil || *got[0].ArtifactID != "99999999-9999-4999-8999-999999999999" || got[0].ArtifactVersion == nil || *got[0].ArtifactVersion != 1 || got[0].MediaType == nil || *got[0].MediaType != "text/markdown" {
		t.Fatalf("listed %+v", got)
	}
	if docs.raws != 0 {
		t.Fatalf("list fetched content %d", docs.raws)
	}

	one := getArt(t, h, "/v1/items/"+artItem+"/artifacts/1?stationId="+artStation)
	if one.Code != http.StatusOK || strings.Contains(one.Body.String(), "artifactId") || strings.Contains(one.Body.String(), "mediaType") || !strings.Contains(one.Body.String(), `"content":"# Draft"`) || !strings.Contains(one.Body.String(), `"type":"text"`) {
		t.Fatalf("get %d %s", one.Code, one.Body.String())
	}
}

func TestListArtifactsUsesStoredDocumentVersion(t *testing.T) {
	mem := newArtMem()
	mem.names[artUser] = "Ada"
	mem.add(artItem, &artStation, "changes_requested")
	docs := &stubDocs{}
	when := time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC)
	mem.rows = []artifacts.Record{seedRef(docs, artifacts.Record{
		ItemID: artItem, StationID: artStation, Version: 1, Type: "text", Status: "superseded",
		Content: "v1", UserID: artUser, CreatedAt: when, ArtifactID: "9c2e0000-0000-4000-8000-000000000001", ArtifactVersion: 1, MediaType: "text/markdown",
	})}
	svc := artifacts.New(mem, mem)
	svc.SetDocs(docs)
	svc.SetClock(func() time.Time { return when.Add(time.Hour) })
	h := httpapi.Router(httpapi.New(nil, nil, svc, nil, nil, nil, nil))

	status, raw := postArt(t, h, artItem, `{"userId":"user-ada","content":"# Next"}`)
	if status != http.StatusCreated || !strings.Contains(raw, `"version":2`) {
		t.Fatalf("submit %d %s", status, raw)
	}
	list := getArt(t, h, "/v1/items/"+artItem+"/artifacts")
	got := decodeSummaries(t, list.Body.Bytes())
	if list.Code != http.StatusOK || len(got) != 2 {
		t.Fatalf("list %d %+v", list.Code, got)
	}
	var current *apiSummary
	for i := range got {
		if got[i].Version == 2 {
			current = &got[i]
		}
	}
	if current == nil || current.ArtifactVersion == nil || *current.ArtifactVersion != 1 || current.Version != 2 {
		t.Fatalf("version 2 %+v", got)
	}
}

func TestListArtifactsReportsMarkdownForExistingAndNew(t *testing.T) {
	mem := newArtMem()
	mem.names[artUser] = "Ada"
	mem.add(artItem, &artStation, "changes_requested")
	docs := &stubDocs{}
	when := time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC)
	mem.rows = []artifacts.Record{seedRef(docs, artifacts.Record{
		ItemID: artItem, StationID: artStation, Version: 1, Type: "text", Status: "current",
		Content: "before", UserID: artUser, CreatedAt: when, ArtifactID: "9c2e0000-0000-4000-8000-000000000002", ArtifactVersion: 1,
	})}
	svc := artifacts.New(mem, mem)
	svc.SetDocs(docs)
	h := httpapi.Router(httpapi.New(nil, nil, svc, nil, nil, nil, nil))

	status, _ := postArt(t, h, artItem, `{"userId":"user-ada","content":"after"}`)
	if status != http.StatusCreated {
		t.Fatalf("submit %d", status)
	}
	list := getArt(t, h, "/v1/items/"+artItem+"/artifacts")
	got := decodeSummaries(t, list.Body.Bytes())
	if list.Code != http.StatusOK || len(got) != 2 {
		t.Fatalf("list %d %+v", list.Code, got)
	}
	for _, row := range got {
		if row.MediaType == nil || *row.MediaType != "text/markdown" || row.ArtifactID == nil || row.ArtifactVersion == nil {
			t.Fatalf("media %+v", row)
		}
	}
}

func TestListArtifactsLegacyVersionIsNull(t *testing.T) {
	mem := newArtMem()
	mem.names[artUser] = "Ada"
	mem.add(artItem, &artStation, "in_progress")
	when := time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC)
	mem.rows = []artifacts.Record{{
		ItemID: artItem, StationID: artStation, Version: 1, Type: "text", Status: "current",
		Content: "legacy", UserID: artUser, CreatedAt: when,
	}}
	svc := artifacts.New(mem, mem)
	svc.SetDocs(&stubDocs{})
	h := httpapi.Router(httpapi.New(nil, nil, svc, nil, nil, nil, nil))

	list := getArt(t, h, "/v1/items/"+artItem+"/artifacts")
	if list.Code != http.StatusOK || !strings.Contains(list.Body.String(), `"artifactId":null`) || !strings.Contains(list.Body.String(), `"artifactVersion":null`) || !strings.Contains(list.Body.String(), `"mediaType":null`) {
		t.Fatalf("list %d %s", list.Code, list.Body.String())
	}
	got := decodeSummaries(t, list.Body.Bytes())
	if len(got) != 1 || got[0].Version != 1 || got[0].Type != "text" || got[0].ArtifactID != nil || got[0].ArtifactVersion != nil || got[0].MediaType != nil {
		t.Fatalf("%+v", got)
	}
}

func TestListArtifactsEmptyAndUnknownItem(t *testing.T) {
	mem := newArtMem()
	empty := "22222222-2222-4222-8222-222222222222"
	mem.add(empty, &artStation, "in_progress")
	svc := artifacts.New(mem, mem)
	svc.SetDocs(&stubDocs{})
	h := httpapi.Router(httpapi.New(nil, nil, svc, nil, nil, nil, nil))

	list := getArt(t, h, "/v1/items/"+empty+"/artifacts")
	if list.Code != http.StatusOK || !strings.Contains(list.Body.String(), `"artifacts":[]`) || strings.Contains(list.Body.String(), "null") {
		t.Fatalf("empty %d %s", list.Code, list.Body.String())
	}
	missing := getArt(t, h, "/v1/items/55555555-5555-4555-8555-555555555555/artifacts")
	if missing.Code != http.StatusNotFound || !strings.Contains(missing.Body.String(), `"not_found"`) {
		t.Fatalf("missing %d %s", missing.Code, missing.Body.String())
	}
}

func TestWorkListOmitsStoredDocumentFields(t *testing.T) {
	at := time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC)
	store := newWorkRulesStore()
	store.add(items.Record{ID: "held", Title: "held", UserID: workAda, CreatedAt: at, StationID: strPtr(workStation), Status: "in_progress", StatusChangedAt: at})
	docs := &workListDocs{body: map[string]string{"held-art": "from-artifacts"}}
	store.art["held/"+workStation] = artifacts.Record{ItemID: "held", StationID: workStation, Version: 1, Type: "text", Status: "current", Content: "inline", UserID: workAda, CreatedAt: at, ArtifactID: "held-art", ArtifactVersion: 1, MediaType: "text/markdown"}
	svc := work.New(store, store, store)
	svc.SetDocs(docs)
	h := httpapi.Router(httpapi.New(nil, nil, nil, nil, nil, nil, nil).WithWork(svc))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/work?role=builder", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"content":"from-artifacts"`) || strings.Contains(rec.Body.String(), "artifactId") || strings.Contains(rec.Body.String(), "mediaType") {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
}

type apiSummary struct {
	Version         int     `json:"version"`
	Type            string  `json:"type"`
	ArtifactID      *string `json:"artifactId"`
	ArtifactVersion *int    `json:"artifactVersion"`
	MediaType       *string `json:"mediaType"`
}

func decodeSummaries(t *testing.T, raw []byte) []apiSummary {
	t.Helper()
	var listed struct {
		Artifacts []apiSummary `json:"artifacts"`
	}
	if err := json.Unmarshal(raw, &listed); err != nil {
		t.Fatal(err)
	}
	return listed.Artifacts
}

func postArt(t *testing.T, h http.Handler, itemID, body string) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/items/"+itemID+"/artifacts", strings.NewReader(body)))
	return rec.Code, rec.Body.String()
}

func getArt(t *testing.T, h http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}
