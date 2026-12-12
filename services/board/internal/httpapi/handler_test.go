package httpapi_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Izmno/assemble/pkg/item"                        // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/httpapi" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items"   // pragma: allowlist secret
)

func TestCreateAndListItem(t *testing.T) {
	store := newAPIStore()
	store.users["user-ada"] = "Ada Lovelace"
	h := httpapi.Router(httpapi.New(items.New(store, store), nil, nil, nil))
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)

	resp, err := http.Post(srv.URL+"/v1/items", "application/json", strings.NewReader(`{
		"userId":"user-ada",
		"title":"  Rate-limit login  ",
		"description":"Too many tries on the login form.",
		"source":"https://example.com/x"
	}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		raw, _ := io.ReadAll(resp.Body)
		t.Fatalf("status %d %s", resp.StatusCode, raw)
	}
	var created struct {
		ID          string  `json:"id"`
		Title       string  `json:"title"`
		Description *string `json:"description"`
		Source      *string `json:"source"`
		CreatedBy   string  `json:"createdBy"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	if created.Title != "Rate-limit login" || created.CreatedBy != "Ada Lovelace" {
		t.Fatalf("%+v", created)
	}
	if created.Description == nil || created.Source == nil || *created.Source != "https://example.com/x" {
		t.Fatalf("%+v", created)
	}

	store.users["user-ada"] = "Ada King"
	listed, err := http.Get(srv.URL + "/v1/items")
	if err != nil {
		t.Fatal(err)
	}
	defer listed.Body.Close()
	var body struct {
		Items []struct {
			Title     string `json:"title"`
			CreatedBy string `json:"createdBy"`
		} `json:"items"`
	}
	if err := json.NewDecoder(listed.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if listed.StatusCode != http.StatusOK || len(body.Items) != 1 || body.Items[0].CreatedBy != "Ada King" {
		t.Fatalf("%d %+v", listed.StatusCode, body.Items)
	}
}

func TestCreateItemRejectsBadJSONAndTitle(t *testing.T) {
	store := newAPIStore()
	store.users["user-ada"] = "Ada"
	srv := httptest.NewServer(httpapi.Router(httpapi.New(items.New(store, store), nil, nil, nil)))
	t.Cleanup(srv.Close)
	for _, body := range []string{`not-json`, `{"title":"X","extra":1}`, `{"userId":"user-ada","title":"   "}`} {
		resp, err := http.Post(srv.URL+"/v1/items", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(raw), `"invalid_request"`) {
			t.Fatalf("%s -> %d %s", body, resp.StatusCode, raw)
		}
	}
	listed, err := http.Get(srv.URL + "/v1/items")
	if err != nil {
		t.Fatal(err)
	}
	defer listed.Body.Close()
	raw, _ := io.ReadAll(listed.Body)
	if !strings.Contains(string(raw), `"items":[]`) {
		t.Fatalf("list %s", raw)
	}
}

func TestCreateItemUnknownUser(t *testing.T) {
	srv := httptest.NewServer(httpapi.Router(httpapi.New(items.New(newAPIStore(), newAPIStore()), nil, nil, nil)))
	t.Cleanup(srv.Close)
	resp, err := http.Post(srv.URL+"/v1/items", "application/json", strings.NewReader(`{"userId":"missing","title":"Hello"}`))
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(raw), "unknown user") {
		t.Fatalf("%d %s", resp.StatusCode, raw)
	}
}

func TestEmptyListAndMethodNotAllowed(t *testing.T) {
	srv := httptest.NewServer(httpapi.Router(httpapi.New(items.New(newAPIStore(), newAPIStore()), nil, nil, nil)))
	t.Cleanup(srv.Close)
	resp, err := http.Get(srv.URL + "/v1/items")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"items":[]`) {
		t.Fatalf("%d %s", resp.StatusCode, raw)
	}
	req, err := http.NewRequest(http.MethodDelete, srv.URL+"/v1/items", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed || !strings.Contains(string(raw), `"method_not_allowed"`) {
		t.Fatalf("%d %s", resp.StatusCode, raw)
	}
}

// apiStore is both the item store and the accounts directory.
type apiStore struct {
	mu    sync.Mutex
	users map[string]string
	rows  []items.Record
}

func newAPIStore() *apiStore {
	return &apiStore{users: map[string]string{}}
}

func (s *apiStore) Insert(_ context.Context, rec items.Record) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rows = append(s.rows, rec)
	return nil
}

func (s *apiStore) List(context.Context) ([]items.Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]items.Record, 0, len(s.rows))
	for i := len(s.rows) - 1; i >= 0; i-- {
		out = append(out, s.rows[i])
	}
	return out, nil
}

func (s *apiStore) DisplayNames(_ context.Context, ids []string) (map[string]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]string{}
	for _, id := range ids {
		if name, ok := s.users[id]; ok {
			out[id] = name
		}
	}
	return out, nil
}

var (
	_ items.Store = (*apiStore)(nil)
	_ items.Users = (*apiStore)(nil)
)

func TestReadyWithoutDB(t *testing.T) {
	srv := httptest.NewServer(httpapi.Router(httpapi.New(items.New(newAPIStore(), newAPIStore()), nil, func() bool { return true }, nil)))
	t.Cleanup(srv.Close)
	resp, err := http.Get(srv.URL + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("health %d", resp.StatusCode)
	}
	resp, err = http.Get(srv.URL + "/readyz")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("ready %d", resp.StatusCode)
	}
}

func TestDescriptionIsNotTrimmed(t *testing.T) {
	store := newAPIStore()
	store.users["user-ada"] = "Ada"
	svc := items.New(store, store)
	desc := "  keep  "
	got, err := svc.Create(context.Background(), "user-ada", item.Input{Title: "T", Description: &desc})
	if err != nil {
		t.Fatal(err)
	}
	if got.Description == nil || *got.Description != desc {
		t.Fatalf("%#v", got.Description)
	}
	if got.CreatedAt.Location() != time.UTC {
		t.Fatal(got.CreatedAt.Location())
	}
}
