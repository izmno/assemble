package httpapi_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/board/internal/artifacts" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/httpapi"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items"     // pragma: allowlist secret
)

func TestReadRoutes(t *testing.T) {
	const (
		readItem  = "11111111-1111-4111-8111-111111111111"
		emptyID   = "22222222-2222-4222-8222-222222222222"
		missingID = "55555555-5555-4555-8555-555555555555"
		otherItem = "44444444-4444-4444-8444-444444444444"
	)
	other := "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	when := time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC)
	desc := "notes"
	source := "https://example.com/board"
	station := artStation
	itemStore := newAPIStore()
	itemStore.users[artUser] = "Ada Lovelace"
	itemStore.rows = append(itemStore.rows, items.Record{
		ID: readItem, Title: "Dark mode", Description: &desc, Source: &source,
		UserID: artUser, CreatedAt: when, StationID: &station,
		Status: "in_progress", StatusChangedAt: when,
	})
	mem := newArtMem()
	mem.names[artUser] = "Ada Lovelace"
	mem.names["user-grace"] = "Grace Hopper"
	mem.add(readItem, &station, "in_progress")
	mem.add(emptyID, &station, "in_progress")
	mem.add(otherItem, &station, "in_progress")
	note := "keep"
	docs := &stubDocs{}
	mem.rows = []artifacts.Record{
		seedRef(docs, artifacts.Record{ItemID: readItem, StationID: other, Version: 2, Type: "text", Status: "superseded", Content: "secret-body", Note: &note, UserID: "user-grace", CreatedAt: when}),
		seedRef(docs, artifacts.Record{ItemID: readItem, StationID: station, Version: 1, Type: "text", Status: "outdated", Content: "first", UserID: artUser, CreatedAt: when.Add(-time.Hour)}),
		seedRef(docs, artifacts.Record{ItemID: otherItem, StationID: station, Version: 9, Type: "text", Status: "current", Content: "elsewhere", UserID: artUser, CreatedAt: when}),
	}
	arts := artifacts.New(mem, mem)
	arts.SetDocs(docs)
	h := httpapi.New(items.New(itemStore, itemStore), nil, arts, nil, nil, nil, nil)
	srv := httptest.NewServer(httpapi.Router(h))
	t.Cleanup(srv.Close)
	base := srv.URL + "/v1/items/" + readItem

	status, raw := callRaw(t, http.MethodGet, base)
	var got struct {
		ID          string    `json:"id"`
		Title       string    `json:"title"`
		Description *string   `json:"description"`
		Source      *string   `json:"source"`
		CreatedBy   string    `json:"createdBy"`
		StationID   *string   `json:"stationId"`
		Status      string    `json:"status"`
		CreatedAt   time.Time `json:"createdAt"`
	}
	if err := json.Unmarshal([]byte(raw), &got); err != nil || status != http.StatusOK || got.ID != readItem || got.Title != "Dark mode" || got.Description == nil || *got.Description != desc || got.Source == nil || *got.Source != source || got.CreatedBy != "Ada Lovelace" || got.StationID == nil || *got.StationID != station || got.Status != "in_progress" || !got.CreatedAt.Equal(when) {
		t.Fatalf("%d %s %v", status, raw, err)
	}
	itemStore.mu.Lock()
	delete(itemStore.users, artUser)
	itemStore.mu.Unlock()
	status, raw = callRaw(t, http.MethodGet, base)
	if status != http.StatusOK || !strings.Contains(raw, `"createdBy":""`) || !strings.Contains(raw, `"title":"Dark mode"`) {
		t.Fatalf("name %d %s", status, raw)
	}

	status, raw = callRaw(t, http.MethodGet, base+"/artifacts")
	if status != http.StatusOK || strings.Contains(raw, `"content"`) || strings.Contains(raw, "secret-body") || !strings.Contains(raw, `"note":null`) {
		t.Fatalf("list %d %s", status, raw)
	}
	var listed struct {
		Artifacts []struct {
			Version   int       `json:"version"`
			StationID string    `json:"stationId"`
			Status    string    `json:"status"`
			Note      *string   `json:"note"`
			CreatedBy string    `json:"createdBy"`
			CreatedAt time.Time `json:"createdAt"`
		} `json:"artifacts"`
	}
	if err := json.Unmarshal([]byte(raw), &listed); err != nil || len(listed.Artifacts) != 2 {
		t.Fatalf("%v %+v", err, listed)
	}
	if listed.Artifacts[0].Version != 2 || listed.Artifacts[0].StationID != other || listed.Artifacts[0].Status != "superseded" || listed.Artifacts[0].Note == nil || *listed.Artifacts[0].Note != note || listed.Artifacts[0].CreatedBy != "Grace Hopper" || !listed.Artifacts[0].CreatedAt.Equal(when) {
		t.Fatalf("newest %+v", listed.Artifacts[0])
	}
	if listed.Artifacts[1].Version != 1 || listed.Artifacts[1].StationID != station || listed.Artifacts[1].Status != "outdated" || listed.Artifacts[1].CreatedBy != "Ada Lovelace" || listed.Artifacts[1].Note != nil {
		t.Fatalf("older %+v", listed.Artifacts[1])
	}
	status, raw = callRaw(t, http.MethodGet, srv.URL+"/v1/items/"+emptyID+"/artifacts")
	if status != http.StatusOK || !strings.Contains(raw, `"artifacts":[]`) || strings.Contains(raw, "null") {
		t.Fatalf("empty %d %s", status, raw)
	}

	status, raw = callRaw(t, http.MethodGet, base+"/artifacts/1?stationId="+strings.ToUpper(station))
	var one apiArtifact
	if err := json.Unmarshal([]byte(raw), &one); err != nil || status != http.StatusOK || one.Content != "first" || one.Status != "outdated" || one.StationID != station || one.CreatedBy != "Ada Lovelace" || one.Note != nil || one.Version != 1 || !strings.Contains(raw, `"inspections":[]`) {
		t.Fatalf("%d %s %v", status, raw, err)
	}
	status, raw = callRaw(t, http.MethodGet, base+"/artifacts/2?stationId="+other)
	if err := json.Unmarshal([]byte(raw), &one); err != nil || status != http.StatusOK || one.Content != "secret-body" || one.Status != "superseded" || one.Note == nil || *one.Note != note || one.CreatedBy != "Grace Hopper" {
		t.Fatalf("full %d %s %v", status, raw, err)
	}

	unknown := srv.URL + "/v1/items/not-a-uuid"
	missing := srv.URL + "/v1/items/" + missingID
	cases := []struct {
		method string
		url    string
		status int
		want   string
	}{
		{http.MethodGet, missing, 404, "item not found"},
		{http.MethodGet, unknown, 404, "item not found"},
		{http.MethodGet, missing + "/artifacts", 404, "item not found"},
		{http.MethodGet, unknown + "/artifacts", 404, "item not found"},
		{http.MethodGet, missing + "/artifacts/1?stationId=" + station, 404, "item not found"},
		{http.MethodGet, unknown + "/artifacts/4294967295?stationId=" + station, 404, "item not found"},
		{http.MethodGet, unknown + "/artifacts/0?stationId=" + station, 400, "version must be a positive integer"},
		{http.MethodGet, unknown + "/artifacts/-1?stationId=" + station, 400, "version must be a positive integer"},
		{http.MethodGet, unknown + "/artifacts/4294967296?stationId=" + station, 400, "version must be a positive integer"},
		{http.MethodGet, base + "/artifacts/nope?stationId=" + station, 400, "invalid request"},
		{http.MethodGet, base + "/artifacts/1", 400, "invalid request"},
		{http.MethodGet, base + "/artifacts/1?stationId=", 400, "stationId must be a station id"},
		{http.MethodGet, base + "/artifacts/1?stationId=inbox", 400, "stationId must be a station id"},
		{http.MethodGet, base + "/artifacts/1?stationId=first", 400, "stationId must be a station id"},
		{http.MethodGet, base + "/artifacts/1?stationId=" + station + "&stationId=" + station, 400, "invalid request"},
		{http.MethodGet, base + "/artifacts/1?stationId=cccccccc-cccc-4ccc-8ccc-cccccccccccc", 404, "artifact not found"},
		{http.MethodGet, base + "/artifacts/2?stationId=" + station, 404, "artifact not found"},
		{http.MethodGet, base + "/artifacts/9?stationId=" + station, 404, "artifact not found"},
		{http.MethodPut, base, 405, "method not allowed"},
		{http.MethodDelete, base + "/artifacts", 405, "method not allowed"},
		{http.MethodPut, base + "/artifacts/1?stationId=" + station, 405, "method not allowed"},
	}
	codes := map[int]string{400: "invalid_request", 404: "not_found", 405: "method_not_allowed"}
	for _, tc := range cases {
		status, raw = callRaw(t, tc.method, tc.url)
		if status != tc.status || !strings.Contains(raw, tc.want) || !strings.Contains(raw, `"`+codes[tc.status]+`"`) {
			t.Fatalf("%s %s -> %d %s", tc.method, tc.url, status, raw)
		}
	}
	req := httptest.NewRequest(http.MethodGet, "/v1/items/"+readItem+"/artifacts/1?stationId="+station+"&stationId="+other, nil)
	rec := httptest.NewRecorder()
	h.GetArtifact(rec, req, readItem, 1, httpapi.GetArtifactParams{StationId: station})
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"invalid_request"`) {
		t.Fatalf("repeated %d %s", rec.Code, rec.Body.String())
	}

	mem.userErr = errors.New("accounts down")
	for _, url := range []string{base + "/artifacts", base + "/artifacts/1?stationId=" + station} {
		status, raw = callRaw(t, http.MethodGet, url)
		if status != http.StatusInternalServerError || !strings.Contains(raw, `"internal"`) || !strings.Contains(raw, "internal error") || strings.Contains(raw, "accounts") {
			t.Fatalf("accounts %d %s", status, raw)
		}
	}
	itemStore.mu.Lock()
	itemStore.userErr = errors.New("accounts down")
	itemStore.mu.Unlock()
	status, raw = callRaw(t, http.MethodGet, base)
	if status != http.StatusInternalServerError || strings.Contains(raw, "accounts") || !strings.Contains(raw, "internal error") {
		t.Fatalf("item accounts %d %s", status, raw)
	}
	mem.userErr = nil
	mem.storeErr = errors.New("db down")
	status, raw = callRaw(t, http.MethodGet, base+"/artifacts")
	if status != http.StatusInternalServerError || strings.Contains(raw, "db down") || !strings.Contains(raw, "internal error") {
		t.Fatalf("db %d %s", status, raw)
	}
	itemStore.mu.Lock()
	itemStore.userErr = nil
	itemStore.getErr = errors.New("db down")
	itemStore.mu.Unlock()
	status, raw = callRaw(t, http.MethodGet, base)
	if status != http.StatusInternalServerError || strings.Contains(raw, "db down") || !strings.Contains(raw, "internal error") {
		t.Fatalf("item db %d %s", status, raw)
	}
}
