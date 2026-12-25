package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/board/internal/httpapi" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/work"    // pragma: allowlist secret
)

func TestPutItemProperties(t *testing.T) {
	store := newAPIStore()
	store.users["user-ada"] = "Ada Lovelace"
	srv := numberSrv(t, store)
	status, raw := callJSON(t, srv, http.MethodPost, "/v1/items", `{"userId":"user-ada","title":"Dark mode"}`)
	var created struct {
		ID string `json:"id"`
	}
	if status != http.StatusCreated || json.Unmarshal([]byte(raw), &created) != nil || !strings.Contains(raw, `"properties":{}`) {
		t.Fatalf("create %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodGet, "/v1/items", "")
	if status != http.StatusOK || !strings.Contains(raw, `"properties":{}`) {
		t.Fatalf("list %d %s", status, raw)
	}
	body := `{"userId":"user-ada","properties":{"component":"web","expectedSloc":90,"breaking":false,"pr":{"url":"https://example.com/pull/1"}}}`
	status, raw = callJSON(t, srv, http.MethodPut, "/v1/items/"+created.ID+"/properties", body)
	props := decodeProps(t, raw)
	pr, _ := props["pr"].(map[string]any)
	if status != http.StatusOK || props["component"] != "web" || props["expectedSloc"] != json.Number("90") || props["breaking"] != false || pr["url"] != "https://example.com/pull/1" {
		t.Fatalf("put %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodPut, "/v1/items/"+created.ID+"/properties", `{"userId":"user-ada","properties":{"Bad-Key":1,"ok":2}}`)
	if status != http.StatusBadRequest || !strings.Contains(raw, `"invalid_request"`) || !strings.Contains(raw, "property Bad-Key:") {
		t.Fatalf("bad key %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodGet, "/v1/items/"+created.ID, "")
	props = decodeProps(t, raw)
	if _, ok := props["ok"]; status != http.StatusOK || ok || props["component"] != "web" {
		t.Fatalf("unchanged %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodPut, "/v1/items/missing/properties", body)
	if status != http.StatusNotFound || !strings.Contains(raw, `"not_found"`) {
		t.Fatalf("missing %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodPut, "/v1/items/"+created.ID+"/properties", `{"properties":{"component":"web"}}`)
	if status != http.StatusBadRequest || !strings.Contains(raw, "user is required") {
		t.Fatalf("user %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodPut, "/v1/items/"+created.ID+"/properties", `{"userId":"missing","properties":{"component":"web"}}`)
	if status != http.StatusBadRequest || !strings.Contains(raw, "unknown user") {
		t.Fatalf("unknown user %d %s", status, raw)
	}

	when := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	entry := work.Entry{Item: items.Item{ID: created.ID, Title: "Dark mode", Status: "in_progress", CreatedAt: when, StatusChangedAt: when}}
	workSrv := httptest.NewServer(httpapi.Router(httpapi.New(items.New(store, store), nil, nil, nil, nil, nil, nil).WithWork(workBox{[]work.Entry{entry}})))
	t.Cleanup(workSrv.Close)
	status, raw = callJSON(t, workSrv, http.MethodGet, "/v1/work?role=builder", "")
	if status != http.StatusOK || !strings.Contains(raw, `"component":"web"`) {
		t.Fatalf("work %d %s", status, raw)
	}
}

func decodeProps(t *testing.T, raw string) map[string]any {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	var body struct {
		Properties map[string]any `json:"properties"`
	}
	if err := dec.Decode(&body); err != nil {
		t.Fatal(err)
	}
	return body.Properties
}

func (s *apiStore) MergeProperties(_ context.Context, id string, _ time.Time, patch map[string]*items.Value) (items.Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.rows {
		if s.rows[i].ID != id {
			continue
		}
		next, _, err := items.ApplyProperties(s.rows[i].Properties, patch)
		if err != nil {
			return items.Record{}, err
		}
		s.rows[i].Properties = next
		return s.fillProject(s.rows[i]), nil
	}
	return items.Record{}, items.ErrItemNotFound
}

func (s *apiStore) ListProperties(_ context.Context, ids []string) (map[string]items.Properties, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	want := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		want[id] = struct{}{}
	}
	out := map[string]items.Properties{}
	for _, row := range s.rows {
		if _, ok := want[row.ID]; !ok || len(row.Properties) == 0 {
			continue
		}
		copied := make(items.Properties, len(row.Properties))
		for key, value := range row.Properties {
			copied[key] = value
		}
		out[row.ID] = copied
	}
	return out, nil
}
