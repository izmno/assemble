package httpapi_test

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Izmno/assemble/services/board/internal/httpapi" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items"   // pragma: allowlist secret
)

func TestEditItemHTTP(t *testing.T) {
	store := newAPIStore()
	store.users["user-ada"] = "Ada Lovelace"
	var logs bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logs, nil))
	srv := httptest.NewServer(httpapi.Router(httpapi.New(items.New(store, store), nil, nil, nil, nil, nil, log)))
	t.Cleanup(srv.Close)

	status, raw := callJSON(t, srv, http.MethodPost, "/v1/items", `{"userId":"user-ada","title":"A","description":"d","source":"https://example.com/a"}`)
	var created struct {
		ID string `json:"id"`
	}
	if status != http.StatusCreated || json.Unmarshal([]byte(raw), &created) != nil || created.ID == "" || !strings.Contains(raw, `"revision":1`) {
		t.Fatalf("create %d %s", status, raw)
	}
	itemURL := "/v1/items/" + created.ID

	status, raw = callJSON(t, srv, http.MethodPatch, itemURL, `{"userId":"user-ada","revision":1,"title":"B"}`)
	var legacy struct {
		Title       string  `json:"title"`
		Description *string `json:"description"`
	}
	if status != http.StatusOK || json.Unmarshal([]byte(raw), &legacy) != nil || legacy.Title != "B" || legacy.Description == nil || *legacy.Description != "d" || !strings.Contains(raw, `"revision":2`) || !strings.Contains(raw, `"source":"https://example.com/a"`) {
		t.Fatalf("edit %d %s", status, raw)
	}

	status, raw = callJSON(t, srv, http.MethodGet, itemURL+"/revisions", "")
	if status != http.StatusOK || !strings.Contains(raw, `"revision":1`) || !strings.Contains(raw, `"title":"A"`) || !strings.Contains(raw, `"description":"d"`) || !strings.Contains(raw, `"editedBy":"Ada Lovelace"`) {
		t.Fatalf("revisions %d %s", status, raw)
	}

	logs.Reset()
	status, raw = callJSON(t, srv, http.MethodPatch, itemURL, `{"userId":"user-ada","revision":1,"title":"QuietTitle"}`)
	if status != http.StatusConflict || !strings.Contains(raw, `"stale_revision"`) || !strings.Contains(raw, "item was changed by someone else") || strings.Contains(logs.String(), "QuietTitle") || strings.Contains(raw, "QuietTitle") {
		t.Fatalf("stale %d %s log %s", status, raw, logs.String())
	}
	status, raw = callJSON(t, srv, http.MethodGet, itemURL, "")
	if status != http.StatusOK || !strings.Contains(raw, `"title":"B"`) || !strings.Contains(raw, `"revision":2`) {
		t.Fatalf("kept %d %s", status, raw)
	}

	for _, tc := range []struct {
		body, want string
		status     int
	}{
		{`{"userId":"user-ada","revision":2,"title":""}`, "title is required", http.StatusBadRequest},
		{`{"userId":"user-ada","title":"C"}`, "revision is required", http.StatusBadRequest},
		{`{"revision":2,"title":"C"}`, "user is required", http.StatusBadRequest},
		{`{"userId":"missing","revision":2,"title":"C"}`, "unknown user", http.StatusBadRequest},
		{`{"userId":"user-ada","revision":2,"title":"C","extra":1}`, "invalid JSON body", http.StatusBadRequest},
		{`{"userId":"user-ada","revision":2,"description":"` + strings.Repeat("d", 50001) + `"}`, "description must be at most 50000 characters", http.StatusBadRequest},
	} {
		status, raw = callJSON(t, srv, http.MethodPatch, itemURL, tc.body)
		if status != tc.status || !strings.Contains(raw, `"invalid_request"`) || !strings.Contains(raw, tc.want) {
			t.Fatalf("%s -> %d %s", tc.want, status, raw)
		}
	}
	status, raw = callJSON(t, srv, http.MethodGet, itemURL, "")
	if status != http.StatusOK || !strings.Contains(raw, `"title":"B"`) || !strings.Contains(raw, `"revision":2`) {
		t.Fatalf("unchanged %d %s", status, raw)
	}

	status, raw = callJSON(t, srv, http.MethodPatch, itemURL, `{"userId":"user-ada","revision":2,"description":null}`)
	if status != http.StatusOK || !strings.Contains(raw, `"description":null`) || !strings.Contains(raw, `"revision":3`) {
		t.Fatalf("clear %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodPatch, itemURL, `{"userId":"user-ada","revision":3,"title":" B "}`)
	if status != http.StatusOK || !strings.Contains(raw, `"revision":3`) || !strings.Contains(raw, `"title":"B"`) {
		t.Fatalf("noop %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodGet, itemURL+"/revisions", "")
	if status != http.StatusOK || strings.Count(raw, `"editedBy"`) != 2 {
		t.Fatalf("revisions after noop %d %s", status, raw)
	}

	missing := "/v1/items/55555555-5555-4555-8555-555555555555"
	status, raw = callJSON(t, srv, http.MethodPatch, missing, `{"userId":"user-ada","revision":1,"title":"C"}`)
	if status != http.StatusNotFound || !strings.Contains(raw, `"not_found"`) {
		t.Fatalf("missing patch %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodGet, missing+"/revisions", "")
	if status != http.StatusNotFound || !strings.Contains(raw, `"not_found"`) {
		t.Fatalf("missing revisions %d %s", status, raw)
	}
}

func callJSON(t *testing.T, srv *httptest.Server, method, path, body string) (int, string) {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, srv.URL+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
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
