package httpapi_test

import (
	"encoding/json"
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

const workWriter = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1"

func TestWorkListBuilderWorkerJSON(t *testing.T) {
	store := newWorkRulesStore()
	store.line[0].Worker = &stations.WorkerRef{ID: workWriter, Name: "Proposal writer"}
	at := time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC)
	store.add(items.Record{ID: "held", Title: "held", UserID: workAda, CreatedAt: at, StationID: strPtr(workStation), Status: "in_progress", StatusChangedAt: at})
	store.add(items.Record{ID: "later", Title: "later", UserID: workAda, CreatedAt: at.Add(time.Minute), StationID: strPtr(workOther), Status: "changes_requested", StatusChangedAt: at.Add(time.Minute)})
	store.add(items.Record{ID: "inbox", Title: "inbox", UserID: workAda, CreatedAt: at.Add(2 * time.Minute), Status: "in_progress", StatusChangedAt: at.Add(2 * time.Minute)})

	raw := getWorkRaw(t, store, "/v1/work?role=builder")
	if !strings.Contains(raw, `"worker":{"id":"`+workWriter+`","name":"Proposal writer"}`) {
		t.Fatalf("assigned %s", raw)
	}
	entries := decodeWorkEntries(t, raw)
	if len(entries) != 3 {
		t.Fatalf("count %s", raw)
	}
	assertWorker(t, entries[0], workWriter, "Proposal writer")
	assertWorker(t, entries[1], workWriter, "Proposal writer")
	assertWorkerNull(t, entries[2], raw)
	if entries[0]["instructions"] == nil || entries[0]["feedback"] == nil {
		t.Fatalf("preserved %+v", entries[0])
	}

	store.line[0].Worker = nil
	raw = getWorkRaw(t, store, "/v1/work?role=builder")
	entries = decodeWorkEntries(t, raw)
	assertWorkerNull(t, entries[0], raw)
	assertWorkerNull(t, entries[1], raw)
}

func TestWorkListInspectorWorkerAlwaysNull(t *testing.T) {
	store := newWorkRulesStore()
	store.line[0].Worker = &stations.WorkerRef{ID: workWriter, Name: "Proposal writer"}
	at := time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC)
	store.add(items.Record{ID: "open", Title: "open", UserID: workAda, CreatedAt: at, StationID: strPtr(workStation), Status: "inspecting", StatusChangedAt: at})
	store.art["open/"+workStation] = artifacts.Record{ItemID: "open", StationID: workStation, Version: 1, Type: "text", Status: "current", Content: "v1", UserID: workAda, CreatedAt: at}

	raw := getWorkRaw(t, store, "/v1/work?role=inspector&userId="+workUma)
	entries := decodeWorkEntries(t, raw)
	if len(entries) != 1 {
		t.Fatalf("%s", raw)
	}
	assertWorkerNull(t, entries[0], raw)
}

func TestWorkListWorkerLiveAndOmittedStationsField(t *testing.T) {
	store := newWorkRulesStore()
	store.line[0].Worker = &stations.WorkerRef{ID: workWriter, Name: "Proposal writer"}
	at := time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC)
	store.add(items.Record{ID: "held", Title: "held", UserID: workAda, CreatedAt: at, StationID: strPtr(workStation), Status: "in_progress", StatusChangedAt: at})

	raw := getWorkRaw(t, store, "/v1/work?role=builder")
	assertWorker(t, decodeWorkEntries(t, raw)[0], workWriter, "Proposal writer")

	store.line[0].Worker = &stations.WorkerRef{ID: workWriter, Name: "Spec writer"}
	raw = getWorkRaw(t, store, "/v1/work?role=builder")
	assertWorker(t, decodeWorkEntries(t, raw)[0], workWriter, "Spec writer")

	stationsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/config") {
			_, _ = io.WriteString(w, `{"guidelines":"g","builder":{"instructions":"b"},"inspector":{"enabled":true,"instructions":"i"}}`)
			return
		}
		_, _ = io.WriteString(w, `{"stations":[{"id":"`+workStation+`","position":1,"name":"Spec","artifact":"Page"},{"id":"`+workOther+`","position":2,"name":"Build","artifact":"Code"}]}`)
	}))
	t.Cleanup(stationsSrv.Close)
	svc := work.New(store, stations.New(stationsSrv.URL), store)
	srv := httptest.NewServer(httpapi.Router(httpapi.New(nil, nil, nil, nil, nil, nil, nil).WithWork(svc)))
	t.Cleanup(srv.Close)
	resp, err := http.Get(srv.URL + "/v1/work?role=builder")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	raw = string(body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("%d %s", resp.StatusCode, raw)
	}
	assertWorkerNull(t, decodeWorkEntries(t, raw)[0], raw)
}

func getWorkRaw(t *testing.T, store *workRulesStore, path string) string {
	t.Helper()
	srv := workRulesServer(t, store)
	resp, err := http.Get(srv.URL + path)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("%s -> %d %s", path, resp.StatusCode, body)
	}
	return string(body)
}

func decodeWorkEntries(t *testing.T, raw string) []map[string]any {
	t.Helper()
	var listed struct {
		Work []map[string]any `json:"work"`
	}
	if err := json.Unmarshal([]byte(raw), &listed); err != nil {
		t.Fatal(err)
	}
	return listed.Work
}

func assertWorker(t *testing.T, entry map[string]any, id, name string) {
	t.Helper()
	worker, ok := entry["worker"].(map[string]any)
	if !ok || worker["id"] != id || worker["name"] != name {
		t.Fatalf("worker %+v", entry["worker"])
	}
}

func assertWorkerNull(t *testing.T, entry map[string]any, raw string) {
	t.Helper()
	if _, ok := entry["worker"]; !ok {
		t.Fatalf("worker omitted %s", raw)
	}
	if entry["worker"] != nil {
		t.Fatalf("worker %+v", entry["worker"])
	}
}
