package stations_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/pkg/inproc"                         // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/stations" // pragma: allowlist secret
)

func TestClientAgents(t *testing.T) {
	var method, path, rawBody, user string
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path, user = r.Method, r.URL.EscapedPath(), r.Header.Get("X-User-Id")
		rawBody = ""
		if r.Body != nil {
			body, _ := io.ReadAll(r.Body)
			rawBody = string(body)
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/agents":
			_, _ = io.WriteString(w, `{"agents":[]}`)
		case r.Method == http.MethodPost && r.URL.Path == "/v1/agents":
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"id":"a1","name":"Writer","instructions":"go","revision":1,"updatedAt":"2026-12-11T21:00:00Z"}`)
		case r.Method == http.MethodPatch && strings.HasSuffix(r.URL.Path, "/missing"):
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":{"code":"not_found","message":"agent not found"}}`)
		case r.Method == http.MethodPatch:
			_, _ = io.WriteString(w, `{"id":"a1","name":"Lead","instructions":"go","revision":2,"updatedAt":"2026-12-11T21:00:00Z"}`)
		default:
			http.NotFound(w, r)
		}
	})
	c := stations.NewWithClient(inproc.BaseURL, inproc.Client(h))
	rows, err := c.ListAgents(context.Background())
	if err != nil || len(rows) != 0 || method != http.MethodGet || path != "/v1/agents" {
		t.Fatalf("list %s %s %#v %v", method, path, rows, err)
	}
	created, err := c.CreateAgent(context.Background(), []byte(`{"name":"Writer","instructions":"go"}`))
	if err != nil || created.ID != "a1" || created.Name != "Writer" || created.Revision != 1 || rawBody != `{"name":"Writer","instructions":"go"}` {
		t.Fatalf("create %#v %q %v", created, rawBody, err)
	}
	updated, err := c.UpdateAgent(context.Background(), "a/b c", "user-1", []byte(`{"revision":1,"name":"Lead"}`))
	if err != nil || updated.Name != "Lead" || updated.Revision != 2 || method != http.MethodPatch || path != "/v1/agents/a%2Fb%20c" || user != "user-1" || rawBody != `{"revision":1,"name":"Lead"}` {
		t.Fatalf("update %s %s user %q %#v %v", method, path, user, updated, err)
	}
	user = "stale"
	if _, err = c.UpdateAgent(context.Background(), "a1", "", []byte(`{"revision":2}`)); err != nil || user != "" {
		t.Fatalf("empty user %q err %v", user, err)
	}
	if _, err := c.UpdateAgent(context.Background(), "missing", "user-1", []byte(`{"revision":1}`)); !stations.IsStatus(err, http.StatusNotFound) || !strings.Contains(err.Error(), "agent not found") {
		t.Fatal(err)
	}
}

func TestClientAgentErrors(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.Method {
		case http.MethodPost:
			w.WriteHeader(http.StatusConflict)
			_, _ = io.WriteString(w, `{"error":{"code":"name_taken","message":"an agent with this name already exists"}}`)
		case http.MethodPatch:
			w.WriteHeader(http.StatusConflict)
			_, _ = io.WriteString(w, `{"error":{"code":"revision_conflict","message":"the agent was changed"}}`)
		default:
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":{"code":"invalid_request","message":"invalid request"}}`)
		}
	})
	c := stations.NewWithClient(inproc.BaseURL, inproc.Client(h))
	if _, err := c.CreateAgent(context.Background(), []byte(`{"name":"Writer"}`)); !stations.IsStatus(err, http.StatusConflict) || !strings.Contains(err.Error(), "name_taken") {
		t.Fatal(err)
	}
	if _, err := c.UpdateAgent(context.Background(), "a1", "user-1", []byte(`{"revision":1}`)); !stations.IsStatus(err, http.StatusConflict) || !strings.Contains(err.Error(), "revision_conflict") {
		t.Fatal(err)
	}
	if _, err := c.ListAgents(context.Background()); !stations.IsStatus(err, http.StatusBadRequest) {
		t.Fatal(err)
	}
}

func TestClientListAgentsLargePayload(t *testing.T) {
	instructions := strings.Repeat("é", 9990) + strings.Repeat(`"`, 10)
	type row struct {
		ID           string `json:"id"`
		Name         string `json:"name"`
		Instructions string `json:"instructions"`
		Revision     int    `json:"revision"`
		UpdatedAt    string `json:"updatedAt"`
	}
	payload := struct {
		Agents []row `json:"agents"`
	}{}
	now := time.Date(2026, 12, 11, 21, 0, 0, 0, time.UTC).Format(time.RFC3339)
	for i := 0; i < 100; i++ {
		payload.Agents = append(payload.Agents, row{
			ID:           "00000000-0000-4000-8000-0000000000" + pad2(i),
			Name:         "Agent-" + pad2(i),
			Instructions: instructions,
			Revision:     1,
			UpdatedAt:    now,
		})
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) <= 1<<20 {
		t.Fatalf("payload %d should exceed the default 1 MiB cap", len(raw))
	}
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/agents" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(raw)
	})
	c := stations.NewWithClient(inproc.BaseURL, inproc.Client(h))
	rows, err := c.ListAgents(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 100 {
		t.Fatalf("len %d", len(rows))
	}
	for i, got := range rows {
		if got.Instructions != instructions || got.Name != payload.Agents[i].Name || len([]rune(got.Instructions)) != 10000 {
			t.Fatalf("row %d truncated", i)
		}
	}
}

func pad2(n int) string {
	if n < 10 {
		return "0" + string(rune('0'+n))
	}
	return string(rune('0'+n/10)) + string(rune('0'+n%10))
}
