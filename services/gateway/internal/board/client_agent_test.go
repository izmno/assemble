package board_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"github.com/Izmno/assemble/pkg/inproc"                      // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/board" // pragma: allowlist secret
)

func TestSubmitArtifactClientAgent(t *testing.T) {
	var raw string
	reply := `{
		"version":1,"stationId":"s","type":"text","status":"current","content":"# Draft","note":null,
		"createdBy":"Ada","createdAt":"2026-12-28T08:00:00Z","inspections":[],
		"agent":{"id":"7a10aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","name":"Proposal writer"}
	}`
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		buf, _ := io.ReadAll(r.Body)
		raw = string(buf)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, reply)
	})
	c := board.NewWithClient(inproc.BaseURL, inproc.Client(h))
	agent := "Proposal writer"
	got, err := c.SubmitArtifact(context.Background(), "item-1", board.NewArtifact{UserID: "user-ada", Content: "# Draft", ContentSet: true, Agent: &agent})
	if err != nil {
		t.Fatal(err)
	}
	var sent map[string]any
	if json.Unmarshal([]byte(raw), &sent) != nil || sent["agent"] != "Proposal writer" || sent["userId"] != "user-ada" {
		t.Fatalf("body %s", raw)
	}
	if got.Agent == nil || got.Agent.ID != "7a10aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa" || got.Agent.Name != "Proposal writer" {
		t.Fatalf("agent %+v", got.Agent)
	}

	_, err = c.SubmitArtifact(context.Background(), "item-1", board.NewArtifact{UserID: "user-ada", Content: "# Draft", ContentSet: true})
	if err != nil {
		t.Fatal(err)
	}
	sent = map[string]any{}
	if json.Unmarshal([]byte(raw), &sent) != nil {
		t.Fatal(raw)
	}
	if _, ok := sent["agent"]; ok {
		t.Fatalf("omitted agent %s", raw)
	}
}

func TestRecordInspectionClientAgent(t *testing.T) {
	var raw string
	reply := `{
		"version":2,"stationId":"s","type":"text","status":"current","content":"# spec","note":null,
		"createdBy":"Ada","createdAt":"2026-12-28T08:00:00Z","agent":null,
		"inspections":[{"by":"Ada","userId":"user-ada","kind":"agent","verdict":"pass","findings":[],"summary":null,"at":"2026-12-28T08:00:00Z","agent":{"id":"51d0aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","name":"Size checker"}}]
	}`
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		buf, _ := io.ReadAll(r.Body)
		raw = string(buf)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, reply)
	})
	c := board.NewWithClient(inproc.BaseURL, inproc.Client(h))
	agent := "Size checker"
	got, err := c.RecordInspection(context.Background(), "item-1", 2, board.NewInspection{UserID: "user-ada", Kind: "agent", Verdict: "pass", Agent: &agent})
	if err != nil {
		t.Fatal(err)
	}
	var sent map[string]any
	if json.Unmarshal([]byte(raw), &sent) != nil || sent["agent"] != "Size checker" || sent["kind"] != "agent" {
		t.Fatalf("body %s", raw)
	}
	if got.Agent != nil || len(got.Inspections) != 1 || got.Inspections[0].Agent == nil || got.Inspections[0].Agent.Name != "Size checker" {
		t.Fatalf("decoded %+v", got)
	}

	_, err = c.RecordInspection(context.Background(), "item-1", 2, board.NewInspection{UserID: "user-ada", Kind: "agent", Verdict: "pass"})
	if err != nil {
		t.Fatal(err)
	}
	sent = map[string]any{}
	if json.Unmarshal([]byte(raw), &sent) != nil {
		t.Fatal(raw)
	}
	if _, ok := sent["agent"]; ok {
		t.Fatalf("omitted agent %s", raw)
	}
}

func TestListWorkClientAgent(t *testing.T) {
	var rawQuery string
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rawQuery = r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, `{"work":[],"projects":[]}`)
	})
	c := board.NewWithClient(inproc.BaseURL, inproc.Client(h))
	agent := "Size checker"
	if _, err := c.ListWork(context.Background(), "inspector", "", "user-ada", "", &agent); err != nil {
		t.Fatal(err)
	}
	if rawQuery != "agent=Size+checker&role=inspector&userId=user-ada" {
		t.Fatalf("query %s", rawQuery)
	}
	if _, err := c.ListWork(context.Background(), "inspector", "", "user-ada", "", nil); err != nil {
		t.Fatal(err)
	}
	if rawQuery != "role=inspector&userId=user-ada" {
		t.Fatalf("omitted %s", rawQuery)
	}
}

func TestReadClientAgent(t *testing.T) {
	reply := `{"artifacts":[
		{"version":2,"stationId":"s","type":"text","status":"current","note":null,"createdBy":"Ada","createdAt":"2026-12-28T08:00:00Z","agent":{"id":"7a10aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","name":"Proposal writer"}},
		{"version":1,"stationId":"s","type":"text","status":"superseded","note":null,"createdBy":"Ada","createdAt":"2026-12-28T08:00:00Z","agent":null}
	]}`
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		if r.URL.Path == "/v1/items/item-1/artifacts" {
			_, _ = io.WriteString(w, reply)
			return
		}
		_, _ = io.WriteString(w, `{
			"version":2,"stationId":"s","type":"text","status":"current","content":"# Draft","note":null,
			"createdBy":"Ada","createdAt":"2026-12-28T08:00:00Z","agent":{"id":"7a10aaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","name":"Proposal writer"},
			"inspections":[{"by":"Ada","userId":"user-ada","kind":"agent","verdict":"pass","findings":[],"summary":null,"at":"2026-12-28T08:00:00Z","agent":null}]
		}`)
	})
	c := board.NewWithClient(inproc.BaseURL, inproc.Client(h))
	list, err := c.ListArtifacts(context.Background(), "item-1")
	if err != nil || len(list) != 2 || list[0].Agent == nil || list[0].Agent.Name != "Proposal writer" || list[1].Agent != nil {
		t.Fatalf("list %v %+v", err, list)
	}
	got, err := c.GetArtifact(context.Background(), "item-1", 2, "s")
	if err != nil || got.Agent == nil || got.Agent.Name != "Proposal writer" || len(got.Inspections) != 1 || got.Inspections[0].Agent != nil {
		t.Fatalf("get %v %+v", err, got)
	}
}
