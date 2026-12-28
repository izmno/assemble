package httpapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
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

func TestHTTPReadReferencedAndLegacyVersions(t *testing.T) {
	mem := newArtMem()
	mem.names[artUser] = "Ada"
	mem.add(artItem, &artStation, "in_progress")
	docs := &stubDocs{}
	when := time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC)
	mem.rows = []artifacts.Record{
		seedRef(docs, artifacts.Record{ItemID: artItem, StationID: artStation, Version: 1, Type: "text", Status: "superseded", Content: "from-store", UserID: artUser, CreatedAt: when}),
		{ItemID: artItem, StationID: artStation, Version: 2, Type: "text", Status: "current", Content: "legacy", UserID: artUser, CreatedAt: when},
	}
	svc := artifacts.New(mem, mem)
	svc.SetDocs(docs)
	h := httpapi.Router(httpapi.New(nil, nil, svc, nil, nil, nil, nil))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/items/"+artItem+"/artifacts/1?stationId="+artStation, nil))
	var got apiArtifact
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &got) != nil || got.Content != "from-store" || strings.Contains(rec.Body.String(), "artifactId") {
		t.Fatalf("ref %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/items/"+artItem+"/artifacts/2?stationId="+artStation, nil))
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `"not_found"`) || docs.raws != 1 {
		t.Fatalf("legacy %d %s raws %d", rec.Code, rec.Body.String(), docs.raws)
	}

	docs.rawErr = errors.New("down")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/items/"+artItem+"/artifacts/1?stationId="+artStation, nil))
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), `"storage_unavailable"`) || strings.Contains(rec.Body.String(), "from-store") {
		t.Fatalf("down %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/items/"+artItem+"/artifacts", nil))
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), `"content"`) || strings.Contains(rec.Body.String(), "from-store") {
		t.Fatalf("list %d %s", rec.Code, rec.Body.String())
	}
}

func TestHTTPInspectLegacyAndReferenced(t *testing.T) {
	mem := newArtMem()
	mem.names[artUser] = "Ada"
	docs := &stubDocs{}
	when := time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC)
	legacy := "22222222-2222-4222-8222-222222222222"
	legacyOld := "33333333-3333-4333-8333-333333333333"
	mem.add(artItem, &artStation, "inspecting")
	mem.add(legacy, &artStation, "inspecting")
	mem.add(legacyOld, &artStation, "awaiting_review")
	mem.rows = []artifacts.Record{
		seedRef(docs, artifacts.Record{ItemID: artItem, StationID: artStation, Version: 1, Type: "text", Status: "current", Content: "pinned", UserID: artUser, CreatedAt: when}),
		{ItemID: legacy, StationID: artStation, Version: 1, Type: "text", Status: "current", Content: "legacy", UserID: artUser, CreatedAt: when},
		{ItemID: legacyOld, StationID: artStation, Version: 1, Type: "text", Status: "superseded", Content: "legacy", UserID: artUser, CreatedAt: when},
	}
	svc := artifacts.New(mem, mem)
	svc.SetDocs(docs)
	h := httpapi.Router(httpapi.New(nil, nil, svc, nil, nil, nil, nil))
	body := `{"userId":"user-ada","kind":"human","verdict":"pass"}`

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/items/"+legacyOld+"/artifacts/1/inspection", strings.NewReader(body)))
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"not_inspectable"`) || docs.raws != 0 || len(mem.inspections) != 0 {
		t.Fatalf("legacy old %d %s raws %d", rec.Code, rec.Body.String(), docs.raws)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/items/"+legacy+"/artifacts/1/inspection", strings.NewReader(body)))
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `"not_found"`) || docs.raws != 0 || len(mem.inspections) != 0 {
		t.Fatalf("legacy current %d %s raws %d insp %d", rec.Code, rec.Body.String(), docs.raws, len(mem.inspections))
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/items/"+artItem+"/artifacts/1/inspection", strings.NewReader(body)))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"content":"pinned"`) || docs.raws != 1 {
		t.Fatalf("ref %d %s raws %d", rec.Code, rec.Body.String(), docs.raws)
	}

	docs.rawErr = errors.New("down")
	mem.add(artItem, &artStation, "awaiting_review")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/items/"+artItem+"/artifacts/1/inspection", strings.NewReader(body)))
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), `"storage_unavailable"`) {
		t.Fatalf("down %d %s", rec.Code, rec.Body.String())
	}
}

func TestHTTPWorkReadsReferencedContent(t *testing.T) {
	at := time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC)
	store := newWorkRulesStore()
	store.add(items.Record{ID: "held", Title: "held", UserID: workAda, CreatedAt: at, StationID: strPtr(workStation), Status: "in_progress", StatusChangedAt: at})
	store.add(items.Record{ID: "legacy", Title: "legacy", UserID: workAda, CreatedAt: at.Add(time.Minute), StationID: strPtr(workStation), Status: "in_progress", StatusChangedAt: at.Add(time.Minute)})
	docs := &workListDocs{body: map[string]string{"held-art": "from-artifacts"}}
	store.art["held/"+workStation] = artifacts.Record{ItemID: "held", StationID: workStation, Version: 1, Type: "text", Status: "current", Content: "inline", UserID: workAda, CreatedAt: at, ArtifactID: "held-art", ArtifactVersion: 1}
	store.art["legacy/"+workStation] = artifacts.Record{ItemID: "legacy", StationID: workStation, Version: 1, Type: "text", Status: "current", Content: "legacy", UserID: workAda, CreatedAt: at}
	svc := work.New(store, store, store)
	svc.SetDocs(docs)
	h := httpapi.Router(httpapi.New(nil, nil, nil, nil, nil, nil, nil).WithWork(svc))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/work?role=builder", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"content":"from-artifacts"`) || strings.Contains(rec.Body.String(), `"content":"legacy"`) || strings.Contains(rec.Body.String(), `"content":"inline"`) {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	var listed struct {
		Work []struct {
			Item struct {
				ID string `json:"id"`
			} `json:"item"`
			Current *apiArtifact `json:"currentArtifact"`
		} `json:"work"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil || len(listed.Work) != 2 {
		t.Fatalf("%v %s", err, rec.Body.String())
	}
	byID := map[string]*apiArtifact{}
	for _, entry := range listed.Work {
		byID[entry.Item.ID] = entry.Current
	}
	if byID["held"] == nil || byID["held"].Content != "from-artifacts" || byID["legacy"] != nil {
		t.Fatalf("%+v", byID)
	}

	docs.err = errors.New("down")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/work?role=builder", nil))
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), `"storage_unavailable"`) || strings.Contains(rec.Body.String(), "from-artifacts") {
		t.Fatalf("down %d %s", rec.Code, rec.Body.String())
	}
}

type workListDocs struct {
	body map[string]string
	err  error
}

func (d *workListDocs) StoreMarkdown(context.Context, string, string) (string, int, error) {
	return "99999999-9999-4999-8999-999999999999", 1, nil
}

func (d *workListDocs) Raw(_ context.Context, artifactID string, _ int) (string, error) {
	if d.err != nil {
		return "", d.err
	}
	return d.body[artifactID], nil
}

func (d *workListDocs) Version(context.Context, string, int) (string, error) {
	return "text/markdown", nil
}

func (d *workListDocs) OpenPlain(_ context.Context, artifactID string, _ int, _ string) (io.ReadCloser, error) {
	if d.err != nil {
		return nil, d.err
	}
	return io.NopCloser(strings.NewReader(d.body[artifactID])), nil
}
