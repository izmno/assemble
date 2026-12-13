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
)

const (
	artUser = "user-ada"
	artItem = "11111111-1111-4111-8111-111111111111"
)

var artStation = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"

func TestCreateArtifactHTTP(t *testing.T) {
	mem := newArtMem()
	mem.names[artUser] = "Ada"
	mem.add(artItem, &artStation, "in_progress")
	inboxItem := "22222222-2222-4222-8222-222222222222"
	doneItem := "33333333-3333-4333-8333-333333333333"
	reviewItem := "44444444-4444-4444-8444-444444444444"
	mem.add(inboxItem, nil, "in_progress")
	mem.add(doneItem, &artStation, "done")
	mem.add(reviewItem, &artStation, "awaiting_review")
	svc := artifacts.New(mem, mem)
	when := time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC)
	svc.SetClock(func() time.Time { return when })
	srv := httptest.NewServer(httpapi.Router(httpapi.New(items.New(newAPIStore(), newAPIStore()), nil, svc, nil, nil, nil, nil)))
	t.Cleanup(srv.Close)
	url := srv.URL + "/v1/items/" + artItem + "/artifacts"
	missing := srv.URL + "/v1/items/55555555-5555-4555-8555-555555555555/artifacts"

	cases := []struct {
		name   string
		url    string
		body   string
		status int
		want   string
	}{
		{"json", url, `not-json`, 400, `"invalid_request"`},
		{"extra", url, `{"userId":"user-ada","content":"Hi","extra":1}`, 400, "invalid JSON body"},
		{"user", url, `{"content":"Hi"}`, 400, "user is required"},
		{"content", url, `{"userId":"user-ada","content":"  "}`, 400, "content is required"},
		{"empty type", url, `{"userId":"user-ada","content":"Hi","type":""}`, 400, "type must be text"},
		{"Text", url, `{"userId":"user-ada","content":"Hi","type":"Text"}`, 400, "type must be text"},
		{"link", url, `{"userId":"user-ada","content":"Hi","type":"link"}`, 400, "type must be text"},
		{"unknown user", url, `{"userId":"user-grace","content":"Hi"}`, 400, "unknown user"},
		{"missing", missing, `{"userId":"user-ada","content":"Hi"}`, 404, "item not found"},
		{"inbox", srv.URL + "/v1/items/" + inboxItem + "/artifacts", `{"userId":"user-ada","content":"Hi"}`, 409, "not_accepting_artifact"},
		{"done", srv.URL + "/v1/items/" + doneItem + "/artifacts", `{"userId":"user-ada","content":"Hi"}`, 409, "item is not accepting an artifact"},
		{"awaiting", srv.URL + "/v1/items/" + reviewItem + "/artifacts", `{"userId":"user-ada","content":"Hi"}`, 409, "not_accepting_artifact"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, raw := postRaw(t, tc.url, tc.body)
			if status != tc.status || !strings.Contains(raw, tc.want) || !strings.Contains(raw, `"code"`) {
				t.Fatalf("%d %s", status, raw)
			}
		})
	}
	mem.userErr = errors.New("accounts down")
	status, raw := postRaw(t, url, `{"userId":"user-ada","content":"Hi"}`)
	if status != http.StatusInternalServerError || !strings.Contains(raw, `"internal"`) || !strings.Contains(raw, "internal error") || strings.Contains(raw, "accounts") {
		t.Fatalf("internal %d %s", status, raw)
	}
	mem.userErr = nil

	status, raw = postRaw(t, url, `{"userId":"user-ada","content":"Hello"}`)
	if status != http.StatusCreated || !strings.Contains(raw, `"note":null`) || !strings.Contains(raw, `"type":"text"`) {
		t.Fatalf("create %d %s", status, raw)
	}
	var created apiArtifact
	if err := json.Unmarshal([]byte(raw), &created); err != nil {
		t.Fatal(err)
	}
	if created.Version != 1 || created.StationID != artStation || created.Type != "text" || created.Status != "current" || created.Content != "Hello" || created.Note != nil || created.CreatedBy != "Ada" || !created.CreatedAt.Equal(when) {
		t.Fatalf("%+v", created)
	}
	status, raw = postRaw(t, url, `{"userId":"user-ada","content":"Again"}`)
	if status != http.StatusConflict || !strings.Contains(raw, `"not_accepting_artifact"`) {
		t.Fatalf("second %d %s", status, raw)
	}
	mem.set(artItem, &artStation, "changes_requested")
	status, raw = postRaw(t, url, `{"userId":"user-ada","content":"v2","type":"text","note":"  keep  "}`)
	if status != http.StatusCreated || !strings.Contains(raw, `"note":"keep"`) || !strings.Contains(raw, `"version":2`) {
		t.Fatalf("note %d %s", status, raw)
	}
	for _, method := range []string{http.MethodPut, http.MethodPatch, http.MethodDelete} {
		status, raw = callRaw(t, method, url)
		if status != http.StatusMethodNotAllowed || !strings.Contains(raw, `"method_not_allowed"`) {
			t.Fatalf("%s %d %s", method, status, raw)
		}
	}
}

type apiArtifact struct {
	Version   int       `json:"version"`
	StationID string    `json:"stationId"`
	Type      string    `json:"type"`
	Status    string    `json:"status"`
	Content   string    `json:"content"`
	Note      *string   `json:"note"`
	CreatedBy string    `json:"createdBy"`
	CreatedAt time.Time `json:"createdAt"`
}

func callRaw(t *testing.T, method, url string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(method, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, string(raw)
}

type artMem struct {
	items    map[string]artifacts.ItemState
	names    map[string]string
	userErr  error
	storeErr error
	rows     []artifacts.Record
}

func newArtMem() *artMem {
	return &artMem{items: map[string]artifacts.ItemState{}, names: map[string]string{}}
}

func (m *artMem) add(id string, stationID *string, status string) {
	m.items[id] = artifacts.ItemState{ID: id, StationID: stationID, Status: status}
}

func (m *artMem) set(id string, stationID *string, status string) {
	m.add(id, stationID, status)
}

func (m *artMem) ItemExists(_ context.Context, id string) (bool, error) {
	if m.storeErr != nil {
		return false, m.storeErr
	}
	_, ok := m.items[id]
	return ok, nil
}

func (m *artMem) List(_ context.Context, itemID string) ([]artifacts.Record, error) {
	if m.storeErr != nil {
		return nil, m.storeErr
	}
	out := make([]artifacts.Record, 0)
	for _, row := range m.rows {
		if row.ItemID == itemID {
			row.Content = ""
			out = append(out, row)
		}
	}
	return out, nil
}

func (m *artMem) Get(_ context.Context, itemID, stationID string, version int) (artifacts.Record, error) {
	if m.storeErr != nil {
		return artifacts.Record{}, m.storeErr
	}
	for _, row := range m.rows {
		if row.ItemID == itemID && row.StationID == stationID && row.Version == version {
			return row, nil
		}
	}
	return artifacts.Record{}, artifacts.ErrNotFound
}

func (m *artMem) Submit(_ context.Context, itemID string, build func(artifacts.ItemState, int) (artifacts.Record, error)) (artifacts.Record, error) {
	state, ok := m.items[itemID]
	if !ok {
		return artifacts.Record{}, artifacts.ErrItemNotFound
	}
	latest := 0
	if state.StationID != nil {
		for _, row := range m.rows {
			if row.ItemID == state.ID && row.StationID == *state.StationID && row.Version > latest {
				latest = row.Version
			}
		}
	}
	rec, err := build(state, latest)
	if err != nil {
		return artifacts.Record{}, err
	}
	for i := range m.rows {
		if m.rows[i].ItemID == rec.ItemID && m.rows[i].StationID == rec.StationID && m.rows[i].Status == artifacts.StatusCurrent {
			m.rows[i].Status = artifacts.StatusSuperseded
		}
	}
	m.rows = append(m.rows, rec)
	state.Status = "awaiting_review"
	m.items[itemID] = state
	return rec, nil
}

func (m *artMem) DisplayNames(_ context.Context, ids []string) (map[string]string, error) {
	if m.userErr != nil {
		return nil, m.userErr
	}
	out := map[string]string{}
	for _, id := range ids {
		if name, ok := m.names[id]; ok {
			out[id] = name
		}
	}
	return out, nil
}
