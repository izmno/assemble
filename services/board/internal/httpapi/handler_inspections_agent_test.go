package httpapi_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/board/internal/artifacts" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/httpapi"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/stations"  // pragma: allowlist secret
)

func TestRecordInspectionAgentHTTP(t *testing.T) {
	mem := newArtMem()
	mem.names[artUser] = "Ada"
	mem.add(artItem, &artStation, "inspecting")
	docs := &stubDocs{}
	when := time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC)
	mem.rows = []artifacts.Record{seedRef(docs, artifacts.Record{
		ItemID: artItem, StationID: artStation, Version: 1, Type: "text", Status: "current",
		Content: "v1", UserID: artUser, CreatedAt: when,
	})}
	svc := artifacts.New(mem, mem)
	svc.SetDocs(docs)
	svc.SetStations(artLine{ids: []string{artStation}, agents: []stations.Agent{
		{ID: "51d0aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", Name: "Size checker"},
		{ID: "c3f8bbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb", Name: "Fact checker"},
	}})
	h := httpapi.Router(httpapi.New(nil, nil, svc, nil, nil, nil, nil))
	call := func(body string) (int, string) {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/items/"+artItem+"/artifacts/1/inspection", strings.NewReader(body)))
		return rec.Code, rec.Body.String()
	}

	status, raw := call(`{"userId":"user-ada","kind":"agent","verdict":"pass","agent":"  size checker  "}`)
	if status != http.StatusOK || !strings.Contains(raw, `"agent":{"id":"51d0aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","name":"Size checker"}`) || mem.items[artItem].Status != "awaiting_review" {
		t.Fatalf("named %d %s status %s", status, raw, mem.items[artItem].Status)
	}
	if !strings.Contains(raw, `"by":"Ada"`) {
		t.Fatalf("by %s", raw)
	}

	status, raw = call(`{"userId":"user-ada","kind":"agent","verdict":"pass","agent":"Fact checker"}`)
	if status != http.StatusOK || !strings.Contains(raw, `"name":"Size checker"`) || !strings.Contains(raw, `"name":"Fact checker"`) {
		t.Fatalf("second %d %s", status, raw)
	}

	status, raw = call(`{"userId":"user-ada","kind":"human","verdict":"pass","agent":"Size checker"}`)
	if status != http.StatusBadRequest || !strings.Contains(raw, `"invalid_request"`) {
		t.Fatalf("human %d %s", status, raw)
	}
	status, raw = call(`{"userId":"user-ada","kind":"agent","verdict":"pass","agent":"Ghost"}`)
	if status != http.StatusBadRequest || !strings.Contains(raw, `"invalid_request"`) || !strings.Contains(raw, "unknown agent") {
		t.Fatalf("unknown %d %s", status, raw)
	}
	status, raw = call(`{"userId":"user-ada","kind":"agent","verdict":"pass","agent":"  "}`)
	if status != http.StatusBadRequest || !strings.Contains(raw, "agent name is empty") {
		t.Fatalf("empty %d %s", status, raw)
	}
	status, raw = call(`{"userId":"user-ada","kind":"human","verdict":"pass"}`)
	if status != http.StatusOK || !strings.Contains(raw, `"agent":null`) {
		t.Fatalf("agentless %d %s", status, raw)
	}

	got := httptest.NewRecorder()
	h.ServeHTTP(got, httptest.NewRequest(http.MethodGet, "/v1/items/"+artItem+"/artifacts/1?stationId="+artStation, nil))
	if got.Code != http.StatusOK || !strings.Contains(got.Body.String(), `"name":"Size checker"`) || !strings.Contains(got.Body.String(), `"agent":null`) {
		t.Fatalf("get %d %s", got.Code, got.Body.String())
	}
}
