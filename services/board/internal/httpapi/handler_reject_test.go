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
)

func TestRejectReopenDeleteHTTP(t *testing.T) {
	store := newAPIStore()
	store.users["user-ada"] = "Ada Lovelace"
	store.history = map[string]bool{}
	h := httpapi.Router(httpapi.New(items.New(store, store), nil, nil, nil, nil, nil, nil))
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	station := "11111111-1111-4111-8111-111111111111"

	status, raw := postRaw(t, srv.URL+"/v1/items", `{"userId":"user-ada","title":"Dark mode"}`)
	if status != http.StatusCreated {
		t.Fatalf("create %d %s", status, raw)
	}
	var created struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(raw), &created); err != nil || created.ID == "" {
		t.Fatal(err)
	}
	store.mu.Lock()
	store.rows[0].StationID = &station
	store.rows[0].Status = "awaiting_review"
	store.mu.Unlock()

	status, raw = postRaw(t, srv.URL+"/v1/items/"+created.ID+"/reject", `{"userId":"user-ada","reason":"  "}`)
	if status != http.StatusBadRequest || !strings.Contains(raw, `"invalid_request"`) {
		t.Fatalf("blank %d %s", status, raw)
	}
	status, raw = postRaw(t, srv.URL+"/v1/items/"+created.ID+"/reject", `{"userId":"user-missing","reason":"Out of scope"}`)
	if status != http.StatusBadRequest || !strings.Contains(raw, `"unknown user"`) {
		t.Fatalf("user %d %s", status, raw)
	}
	status, raw = postRaw(t, srv.URL+"/v1/items/"+created.ID+"/reject", `{"userId":"user-ada","reason":"Out of scope"}`)
	var rejected struct {
		Status     string     `json:"status"`
		StationID  *string    `json:"stationId"`
		RejectedAt *time.Time `json:"rejectedAt"`
	}
	if status != http.StatusOK || json.Unmarshal([]byte(raw), &rejected) != nil || rejected.Status != "rejected" || rejected.StationID == nil || *rejected.StationID != station || rejected.RejectedAt == nil {
		t.Fatalf("reject %d %s", status, raw)
	}
	status, raw = postRaw(t, srv.URL+"/v1/items/"+created.ID+"/reject", `{"userId":"user-ada","reason":"Again"}`)
	if status != http.StatusConflict || !strings.Contains(raw, `"already_rejected"`) || !strings.Contains(raw, "item is already rejected") {
		t.Fatalf("again %d %s", status, raw)
	}
	status, raw = postRaw(t, srv.URL+"/v1/items/"+created.ID+"/reopen", `{"userId":"user-ada"}`)
	var opened struct {
		Status     string     `json:"status"`
		StationID  *string    `json:"stationId"`
		RejectedAt *time.Time `json:"rejectedAt"`
	}
	if status != http.StatusOK || json.Unmarshal([]byte(raw), &opened) != nil || opened.Status != "awaiting_review" || opened.StationID == nil || *opened.StationID != station || !strings.Contains(raw, `"rejectedAt":null`) {
		t.Fatalf("reopen %d %s", status, raw)
	}
	status, raw = postRaw(t, srv.URL+"/v1/items/"+created.ID+"/reopen", `{"userId":"user-ada"}`)
	if status != http.StatusConflict || !strings.Contains(raw, `"not_rejected"`) {
		t.Fatalf("not rejected %d %s", status, raw)
	}

	kept := postItem(t, srv)
	store.mu.Lock()
	store.history[kept] = true
	store.mu.Unlock()
	status, raw = callRaw(t, http.MethodDelete, srv.URL+"/v1/items/"+kept+"?userId=user-ada")
	if status != http.StatusConflict || !strings.Contains(raw, `"has_history"`) || !strings.Contains(raw, "item has history; reject it instead") {
		t.Fatalf("history %d %s", status, raw)
	}
	status, raw = getRaw(t, srv.URL+"/v1/items/"+kept)
	if status != http.StatusOK {
		t.Fatalf("kept %d %s", status, raw)
	}

	gone := postItem(t, srv)
	status, raw = callRaw(t, http.MethodDelete, srv.URL+"/v1/items/"+gone+"?userId=user-ada")
	if status != http.StatusNoContent || raw != "" {
		t.Fatalf("delete %d %q", status, raw)
	}
	status, raw = getRaw(t, srv.URL+"/v1/items/"+gone)
	if status != http.StatusNotFound || !strings.Contains(raw, `"not_found"`) {
		t.Fatalf("gone %d %s", status, raw)
	}
	status, raw = callRaw(t, http.MethodDelete, srv.URL+"/v1/items/missing?userId=user-ada")
	if status != http.StatusNotFound || !strings.Contains(raw, `"not_found"`) {
		t.Fatalf("missing %d %s", status, raw)
	}
	for _, url := range []string{"/v1/items/" + created.ID + "?userId=", "/v1/items/" + created.ID} {
		status, raw = callRaw(t, http.MethodDelete, srv.URL+url)
		if status != http.StatusBadRequest || !strings.Contains(raw, `"invalid_request"`) {
			t.Fatalf("%s %d %s", url, status, raw)
		}
	}
}

func postItem(t *testing.T, srv *httptest.Server) string {
	t.Helper()
	status, raw := postRaw(t, srv.URL+"/v1/items", `{"userId":"user-ada","title":"Other"}`)
	if status != http.StatusCreated {
		t.Fatalf("create %d %s", status, raw)
	}
	var created struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(raw), &created); err != nil || created.ID == "" {
		t.Fatal(err)
	}
	return created.ID
}

func (s *apiStore) Reject(_ context.Context, id string, note items.Note) (items.Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := apiIndex(s.rows, id)
	if idx < 0 {
		return items.Record{}, items.ErrItemNotFound
	}
	cur := s.rows[idx]
	if cur.Status == items.StatusRejected {
		return items.Record{}, items.ErrAlreadyRejected
	}
	if s.prior == nil {
		s.prior = map[string]string{}
	}
	s.prior[id] = cur.Status
	at := note.At.UTC()
	cur.Status = items.StatusRejected
	cur.StatusChangedAt = at
	cur.RejectedAt = &at
	s.rows[idx] = cur
	return s.fillProject(cur), nil
}

func (s *apiStore) Reopen(_ context.Context, id string, at time.Time) (items.Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := apiIndex(s.rows, id)
	if idx < 0 {
		return items.Record{}, items.ErrItemNotFound
	}
	cur := s.rows[idx]
	if cur.Status != items.StatusRejected {
		return items.Record{}, items.ErrNotRejected
	}
	cur.Status = s.prior[id]
	cur.RejectedAt = nil
	cur.StatusChangedAt = at.UTC()
	delete(s.prior, id)
	s.rows[idx] = cur
	return s.fillProject(cur), nil
}

func (s *apiStore) Delete(_ context.Context, id string, _ time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := apiIndex(s.rows, id)
	if idx < 0 {
		return items.ErrItemNotFound
	}
	if s.history[id] {
		return items.ErrHasHistory
	}
	s.rows = append(s.rows[:idx], s.rows[idx+1:]...)
	delete(s.prior, id)
	return nil
}

func apiIndex(rows []items.Record, id string) int {
	for i := range rows {
		if rows[i].ID == id {
			return i
		}
	}
	return -1
}
