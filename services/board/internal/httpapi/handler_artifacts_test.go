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
	"github.com/Izmno/assemble/services/board/internal/stations"  // pragma: allowlist secret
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
	svc.SetDocs(&stubDocs{})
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
	if status != http.StatusCreated || !strings.Contains(raw, `"note":null`) || !strings.Contains(raw, `"type":"text"`) || !strings.Contains(raw, `"inspections":[]`) || !strings.Contains(raw, `"agent":null`) {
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
	Agent     *struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"agent"`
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
	items       map[string]artifacts.ItemState
	names       map[string]string
	userErr     error
	storeErr    error
	rows        []artifacts.Record
	inspections []artifacts.InspectionRecord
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

func (m *artMem) ItemStation(_ context.Context, id string) (bool, *string, error) {
	if m.storeErr != nil {
		return false, nil, m.storeErr
	}
	st, ok := m.items[id]
	if !ok {
		return false, nil, nil
	}
	return true, st.StationID, nil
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

func (m *artMem) ListInspections(_ context.Context, _, _ string, _ int) ([]artifacts.InspectionRecord, error) {
	if m.storeErr != nil {
		return nil, m.storeErr
	}
	if m.inspections == nil {
		return []artifacts.InspectionRecord{}, nil
	}
	return append([]artifacts.InspectionRecord{}, m.inspections...), nil
}

func (m *artMem) Submit(_ context.Context, itemID string, sub artifacts.Submission, build func(artifacts.ItemState, int) (artifacts.Record, error)) (artifacts.Record, error) {
	state, ok := m.items[itemID]
	if !ok {
		return artifacts.Record{}, artifacts.ErrItemNotFound
	}
	if state.StationID == nil && sub.StationID != nil || state.StationID != nil && (sub.StationID == nil || *state.StationID != *sub.StationID) {
		return artifacts.Record{}, artifacts.ErrNotAccepting
	}
	dest := state.StationID
	if state.StationID == nil && sub.Take != nil {
		dest = sub.Take
	}
	latest := 0
	if dest != nil {
		for _, row := range m.rows {
			if row.ItemID == state.ID && row.StationID == *dest && row.Version > latest {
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
	if state.StationID == nil && sub.Take != nil {
		id := *sub.Take
		state.StationID = &id
	}
	state.Status = sub.Status
	m.items[itemID] = state
	return rec, nil
}

func (m *artMem) Inspect(_ context.Context, itemID string, version int, build func(artifacts.Locked) (artifacts.Plan, error)) (artifacts.Record, []artifacts.InspectionRecord, error) {
	st, ok := m.items[itemID]
	if !ok {
		return artifacts.Record{}, nil, artifacts.ErrItemNotFound
	}
	locked := artifacts.Locked{ID: st.ID, StationID: st.StationID, Status: st.Status}
	for i := range m.rows {
		row := m.rows[i]
		if st.StationID != nil && row.ItemID == itemID && row.StationID == *st.StationID && row.Version == version {
			locked.Artifact = &row
			break
		}
	}
	plan, err := build(locked)
	if err != nil {
		return artifacts.Record{}, nil, err
	}
	if locked.Artifact == nil {
		return artifacts.Record{}, nil, artifacts.ErrNotFound
	}
	if locked.Artifact.ArtifactID == "" || locked.Artifact.ArtifactVersion < 1 {
		return artifacts.Record{}, nil, artifacts.ErrNotFound
	}
	if plan.NextStatus != "" {
		st.Status = plan.NextStatus
		m.items[itemID] = st
	}
	kept := m.inspections[:0]
	for _, row := range m.inspections {
		if row.UserID == plan.UserID && sameInspectionAgent(row.AgentID, plan.AgentID) {
			continue
		}
		kept = append(kept, row)
	}
	m.inspections = append(kept, artifacts.InspectionRecord{
		UserID: plan.UserID, Kind: plan.Kind, Verdict: plan.Verdict, Findings: plan.Findings, Summary: plan.Summary, At: plan.At,
		AgentID: plan.AgentID, AgentName: plan.AgentName,
	})
	return *locked.Artifact, append([]artifacts.InspectionRecord{}, m.inspections...), nil
}

func sameInspectionAgent(a, b *string) bool {
	if a == nil || *a == "" {
		return b == nil || *b == ""
	}
	return b != nil && *a == *b
}

func TestRecordInspectionHTTP(t *testing.T) {
	mem := newArtMem()
	mem.names[artUser] = "Ada"
	mem.add(artItem, &artStation, "inspecting")
	when := time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC)
	docs := &stubDocs{}
	mem.rows = []artifacts.Record{seedRef(docs, artifacts.Record{
		ItemID: artItem, StationID: artStation, Version: 1, Type: "text", Status: "current",
		Content: "v1", UserID: artUser, CreatedAt: when,
	})}
	doneItem := "33333333-3333-4333-8333-333333333333"
	mem.add(doneItem, &artStation, "done")
	mem.rows = append(mem.rows, seedRef(docs, artifacts.Record{
		ItemID: doneItem, StationID: artStation, Version: 1, Type: "text", Status: "current", Content: "old", UserID: artUser,
	}))
	old := "44444444-4444-4444-8444-444444444444"
	mem.add(old, &artStation, "awaiting_review")
	mem.rows = append(mem.rows, seedRef(docs, artifacts.Record{
		ItemID: old, StationID: artStation, Version: 1, Type: "text", Status: "superseded", Content: "was", UserID: artUser,
	}))
	svc := artifacts.New(mem, mem)
	svc.SetDocs(docs)
	h := httpapi.Router(httpapi.New(nil, nil, svc, nil, nil, nil, nil))
	call := func(method, url, body string) (int, string) {
		t.Helper()
		rec := httptest.NewRecorder()
		var reader io.Reader
		if body != "" {
			reader = strings.NewReader(body)
		}
		h.ServeHTTP(rec, httptest.NewRequest(method, url, reader))
		return rec.Code, rec.Body.String()
	}
	base := "/v1/items/" + artItem + "/artifacts/1/inspection"
	okBody := `{"userId":"user-ada","kind":"human","verdict":"findings","findings":[{"text":" leak ","severity":"major"}],"summary":" ship "}`
	cases := []struct {
		name, method, url, body string
		status                  int
		want                    string
	}{
		{"json", http.MethodPost, base, `not-json`, 400, "invalid JSON body"},
		{"version", http.MethodPost, "/v1/items/" + artItem + "/artifacts/0/inspection", okBody, 400, "version must be a positive integer"},
		{"missing item", http.MethodPost, "/v1/items/55555555-5555-4555-8555-555555555555/artifacts/1/inspection", okBody, 404, "item not found"},
		{"missing artifact", http.MethodPost, "/v1/items/" + artItem + "/artifacts/9/inspection", okBody, 404, "artifact not found"},
		{"not open", http.MethodPost, "/v1/items/" + doneItem + "/artifacts/1/inspection", okBody, 409, "item is not open for inspection"},
		{"not current", http.MethodPost, "/v1/items/" + old + "/artifacts/1/inspection", okBody, 409, `"not_inspectable"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, raw := call(tc.method, tc.url, tc.body)
			if status != tc.status || !strings.Contains(raw, tc.want) {
				t.Fatalf("%d %s", status, raw)
			}
		})
	}
	status, raw := call(http.MethodPost, "/v1/items/"+artItem+"/artifacts/nope/inspection", okBody)
	if status != http.StatusBadRequest || !strings.Contains(raw, "invalid request") || len(mem.inspections) != 0 {
		t.Fatalf("router %d %s", status, raw)
	}
	status, raw = call(http.MethodPost, base, okBody)
	if status != http.StatusOK || !strings.Contains(raw, `"by":"Ada"`) || !strings.Contains(raw, `"text":"leak"`) || !strings.Contains(raw, `"summary":"ship"`) || mem.items[artItem].Status != "awaiting_review" {
		t.Fatalf("%d %s status %s", status, raw, mem.items[artItem].Status)
	}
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

func TestNoStationsHTTP(t *testing.T) {
	mem := newArtMem()
	mem.names[artUser] = "Ada"
	id := "22222222-2222-4222-8222-222222222222"
	mem.add(id, nil, "in_progress")
	svc := artifacts.New(mem, mem)
	svc.SetDocs(&stubDocs{})
	svc.SetStations(artLine{})
	h := httpapi.Router(httpapi.New(nil, nil, svc, nil, nil, nil, nil))
	call := func() (int, string) {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/items/"+id+"/artifacts", strings.NewReader(`{"userId":"user-ada","content":"draft"}`)))
		return rec.Code, rec.Body.String()
	}
	status, raw := call()
	if status != http.StatusConflict || !strings.Contains(raw, `"no_stations"`) || !strings.Contains(raw, "the line has no stations") || mem.items[id].StationID != nil || len(mem.rows) != 0 {
		t.Fatalf("%d %s", status, raw)
	}
	svc.SetStations(artLine{ids: []string{artStation}})
	status, raw = call()
	if status != http.StatusCreated || !strings.Contains(raw, `"version":1`) || !strings.Contains(raw, `"stationId":"`+artStation+`"`) || mem.items[id].StationID == nil || *mem.items[id].StationID != artStation || mem.items[id].Status != "awaiting_review" {
		t.Fatalf("%d %s item %+v", status, raw, mem.items[id])
	}
}

type artLine struct {
	ids    []string
	agents []stations.Agent
}

func (artLine) Inspector(context.Context, string) (stations.Inspector, error) {
	return stations.Inspector{}, nil
}

func (a artLine) Line(context.Context) ([]string, error) { return a.ids, nil }

func (a artLine) Stations(context.Context) ([]stations.Station, error) {
	out := make([]stations.Station, len(a.ids))
	for i, id := range a.ids {
		out[i] = stations.Station{ID: id, Position: i + 1}
	}
	return out, nil
}
