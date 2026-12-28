package work_test

import (
	"context"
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

const writer = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1"

func TestWorkBuilderNamesStationWorker(t *testing.T) {
	b := workerBox()
	b.line[0].Worker = &stations.WorkerRef{ID: writer, Name: "Proposal writer"}
	at := time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC)
	b.add(items.Record{ID: "held", Title: "held", UserID: ada, CreatedAt: at, StationID: p(s1), Status: "in_progress", StatusChangedAt: at})
	b.add(items.Record{ID: "later", Title: "later", UserID: ada, CreatedAt: at.Add(time.Minute), StationID: p(s2), Status: "in_progress", StatusChangedAt: at.Add(time.Minute)})
	got, err := work.New(b, b, b).List(context.Background(), work.RoleBuilder, "", "", nil, nil)
	if err != nil || join(got) != "held,later" || b.stations != 1 {
		t.Fatalf("list %v %s stations %d", err, join(got), b.stations)
	}
	held := find(got, "held")
	if held.Worker == nil || held.Worker.ID != writer || held.Worker.Name != "Proposal writer" {
		t.Fatalf("held %+v", held.Worker)
	}
	if held.Instructions.Role != "Write" || held.Station.Name != "Spec" || held.Feedback == nil {
		t.Fatalf("preserved %+v", held)
	}
	later := find(got, "later")
	if later.Worker != nil {
		t.Fatalf("later %+v", later.Worker)
	}
}

func TestWorkBuilderInboxUsesFirstStationWorker(t *testing.T) {
	b := workerBox()
	b.line[0].Worker = &stations.WorkerRef{ID: writer, Name: "Proposal writer"}
	at := time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC)
	b.add(items.Record{ID: "inbox", Title: "inbox", UserID: ada, CreatedAt: at, Status: "in_progress", StatusChangedAt: at})
	got, err := work.New(b, b, b).List(context.Background(), work.RoleBuilder, "", "", nil, nil)
	if err != nil || join(got) != "inbox" {
		t.Fatalf("inbox %v %s", err, join(got))
	}
	entry := find(got, "inbox")
	if entry.Worker == nil || entry.Worker.ID != writer || entry.Worker.Name != "Proposal writer" || entry.Station.ID != s1 {
		t.Fatalf("inbox worker %+v station %+v", entry.Worker, entry.Station)
	}

	b.line[0].Worker = nil
	got, err = work.New(b, b, b).List(context.Background(), work.RoleBuilder, "", "", nil, nil)
	if err != nil || find(got, "inbox").Worker != nil {
		t.Fatalf("inbox none %v %+v", err, find(got, "inbox").Worker)
	}
}

func TestWorkInspectorAlwaysNullWorker(t *testing.T) {
	b := workerBox()
	b.line[0].Worker = &stations.WorkerRef{ID: writer, Name: "Proposal writer"}
	at := time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC)
	b.add(items.Record{ID: "open", Title: "open", UserID: ada, CreatedAt: at, StationID: p(s1), Status: "inspecting", StatusChangedAt: at})
	b.art["open/"+s1] = artifacts.Record{ItemID: "open", StationID: s1, Version: 1, Type: "text", Status: "current", Content: "v1", UserID: ada, CreatedAt: at}
	got, err := work.New(b, b, b).List(context.Background(), work.RoleInspector, "", uma, nil, nil)
	if err != nil || join(got) != "open" {
		t.Fatalf("inspector %v %s", err, join(got))
	}
	if find(got, "open").Worker != nil {
		t.Fatalf("inspector worker %+v", find(got, "open").Worker)
	}
}

func TestWorkWorkerLiveOnNextCall(t *testing.T) {
	b := workerBox()
	b.line[0].Worker = &stations.WorkerRef{ID: writer, Name: "Proposal writer"}
	at := time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC)
	b.add(items.Record{ID: "held", Title: "held", UserID: ada, CreatedAt: at, StationID: p(s1), Status: "in_progress", StatusChangedAt: at})
	svc := work.New(b, b, b)
	got, err := svc.List(context.Background(), work.RoleBuilder, "", "", nil, nil)
	if err != nil || find(got, "held").Worker == nil || find(got, "held").Worker.Name != "Proposal writer" {
		t.Fatalf("first %v %+v", err, find(got, "held").Worker)
	}
	b.line[0].Worker = &stations.WorkerRef{ID: writer, Name: "Spec writer"}
	got, err = svc.List(context.Background(), work.RoleBuilder, "", "", nil, nil)
	if err != nil || find(got, "held").Worker == nil || find(got, "held").Worker.Name != "Spec writer" || b.stations != 2 {
		t.Fatalf("rename %v %+v stations %d", err, find(got, "held").Worker, b.stations)
	}
	other := "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbb2"
	b.line[0].Worker = &stations.WorkerRef{ID: other, Name: "Other writer"}
	got, err = svc.List(context.Background(), work.RoleBuilder, "", "", nil, nil)
	if err != nil || find(got, "held").Worker == nil || find(got, "held").Worker.ID != other || find(got, "held").Worker.Name != "Other writer" {
		t.Fatalf("reassign %v %+v", err, find(got, "held").Worker)
	}
}

func TestWorkWorkerJSONAndOmittedStationsField(t *testing.T) {
	b := workerBox()
	b.line[0].Worker = &stations.WorkerRef{ID: writer, Name: "Proposal writer"}
	at := time.Date(2026, 12, 13, 8, 0, 0, 0, time.UTC)
	b.add(items.Record{ID: "held", Title: "held", UserID: ada, CreatedAt: at, StationID: p(s1), Status: "in_progress", StatusChangedAt: at})
	b.add(items.Record{ID: "later", Title: "later", UserID: ada, CreatedAt: at.Add(time.Minute), StationID: p(s2), Status: "in_progress", StatusChangedAt: at.Add(time.Minute)})
	status, raw := workGET(t, httpapi.Router(httpapi.New(nil, nil, nil, nil, nil, nil, nil).WithWork(work.New(b, b, b))), "/v1/work?role=builder")
	if status != http.StatusOK || !strings.Contains(raw, `"worker":{"id":"`+writer+`","name":"Proposal writer"}`) || !strings.Contains(raw, `"worker":null`) {
		t.Fatalf("json %d %s", status, raw)
	}
	listed := decodeWork(t, raw)
	if listed.Work[0]["instructions"] == nil || listed.Work[0]["currentArtifact"] != nil || listed.Work[0]["claim"] != nil {
		t.Fatalf("shape %+v", listed.Work[0])
	}

	stationsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/config") {
			_, _ = io.WriteString(w, `{"guidelines":"g","builder":{"instructions":"Write"},"inspector":{"enabled":false,"instructions":""}}`)
			return
		}
		_, _ = io.WriteString(w, `{"stations":[{"id":"`+s1+`","position":1,"name":"Spec","artifact":"Page"},{"id":"`+s2+`","position":2,"name":"Build","artifact":"Code"}]}`)
	}))
	t.Cleanup(stationsSrv.Close)
	line := stations.New(stationsSrv.URL)
	status, raw = workGET(t, httpapi.Router(httpapi.New(nil, nil, nil, nil, nil, nil, nil).WithWork(work.New(b, line, b))), "/v1/work?role=builder")
	if status != http.StatusOK || strings.Count(raw, `"worker":null`) != 2 || strings.Contains(raw, `"name":"Proposal writer"`) {
		t.Fatalf("omitted %d %s", status, raw)
	}
}

func workerBox() *box {
	return &box{
		names: map[string]string{ada: "Ada", uma: "Uma"},
		line:  []stations.Station{{ID: s1, Name: "Spec", Artifact: "Page"}, {ID: s2, Name: "Build", Artifact: "Code"}},
		cfg: map[string]stations.Config{
			s1: {Guidelines: "Be clear", BuilderInstructions: "Write", InspectorInstructions: "Check", InspectorEnabled: true},
			s2: {Guidelines: "Build it", BuilderInstructions: "Implement"},
		},
	}
}
