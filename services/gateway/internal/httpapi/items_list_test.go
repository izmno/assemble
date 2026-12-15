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
	"time"

	"github.com/Izmno/assemble/services/gateway/internal/board"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/httpapi" // pragma: allowlist secret
)

type itemPageJSON struct {
	Items      []itemJSON `json:"items"`
	NextCursor *string    `json:"nextCursor"`
}

func queryString(p *string) string {
	if p == nil {
		return "<nil>"
	}
	return *p
}

func TestListItemsPassesSearchAndPagingThrough(t *testing.T) {
	next := "opaque-next"
	items := &fakeBoard{pageNext: &next}
	at := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	items.add(board.Item{ID: "flow-1", Title: "Flow chart", CreatedAt: at, Status: "in_progress", StatusChangedAt: at})
	srv := httptest.NewServer(httpapi.Router(newItemsHandler(t, adaUser(), items, nil)))
	t.Cleanup(srv.Close)

	resp := doItemQuery(t, srv.URL, http.MethodGet, "sess", "q=flow&limit=2", false, "")
	var page itemPageJSON
	if resp.status != http.StatusOK || json.Unmarshal(resp.body, &page) != nil {
		t.Fatalf("page %d %s", resp.status, resp.body)
	}
	if page.NextCursor == nil || *page.NextCursor != next || len(page.Items) != 1 || page.Items[0].ID != "flow-1" {
		t.Fatalf("page %s", resp.body)
	}
	got := items.pageQueries[0]
	if queryString(got.Q) != "flow" || queryString(got.Limit) != "2" || got.Status != nil || got.Cursor != nil || got.StationID != nil {
		t.Fatalf("query q %s limit %s status %s cursor %s station %s", queryString(got.Q), queryString(got.Limit), queryString(got.Status), queryString(got.Cursor), queryString(got.StationID))
	}

	items.pageNext = nil
	raw := "stationId=inbox&q=%20a%26b%20&status=in_progress,done&limit=abc&cursor=" + next
	last := doItemQuery(t, srv.URL, http.MethodGet, "sess", raw, false, "")
	if last.status != http.StatusOK || !bytes.Contains(last.body, []byte(`"nextCursor":null`)) {
		t.Fatalf("last %d %s", last.status, last.body)
	}
	got = items.pageQueries[1]
	if queryString(got.StationID) != "inbox" || queryString(got.Q) != " a&b " || queryString(got.Status) != "in_progress,done" || queryString(got.Limit) != "abc" || queryString(got.Cursor) != next {
		t.Fatalf("query q %q limit %s status %s cursor %s station %s", queryString(got.Q), queryString(got.Limit), queryString(got.Status), queryString(got.Cursor), queryString(got.StationID))
	}

	empty := doItemQuery(t, srv.URL, http.MethodGet, "sess", "q=", false, "")
	if empty.status != http.StatusOK || queryString(items.pageQueries[2].Q) != "" || items.pageQueries[2].Q == nil {
		t.Fatalf("empty q %d %s %+v", empty.status, empty.body, items.pageQueries[2])
	}
}

func TestListItemsDefaultIsNewestWithNullCursor(t *testing.T) {
	items := &fakeBoard{}
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 201; i++ {
		at := start.Add(time.Duration(i) * time.Minute)
		items.add(board.Item{ID: "item", Title: "older", CreatedAt: at, Status: "in_progress", StatusChangedAt: at})
	}
	items.items[200].Title = "newest"
	srv := httptest.NewServer(httpapi.Router(newItemsHandler(t, adaUser(), items, nil)))
	t.Cleanup(srv.Close)

	resp := doItem(t, srv.URL, http.MethodGet, "sess", false, "")
	var page itemPageJSON
	if resp.status != http.StatusOK || json.Unmarshal(resp.body, &page) != nil || !bytes.Contains(resp.body, []byte(`"nextCursor":null`)) {
		t.Fatalf("default %d %.200s", resp.status, resp.body)
	}
	if len(page.Items) != 200 || page.Items[0].Title != "newest" || page.NextCursor != nil {
		t.Fatalf("len %d first %+v next %v", len(page.Items), page.Items[0], page.NextCursor)
	}
	got := items.pageQueries[0]
	if got.StationID != nil || got.Q != nil || got.Status != nil || got.Limit != nil || got.Cursor != nil {
		t.Fatalf("default query %+v", got)
	}
}

func TestListItemsBoardErrors(t *testing.T) {
	var logs bytes.Buffer
	items := &fakeBoard{}
	srv := httptest.NewServer(httpapi.Router(newItemsHandler(t, adaUser(), items, slog.New(slog.NewTextHandler(&logs, nil)))))
	t.Cleanup(srv.Close)

	for _, tc := range []struct{ query, message string }{
		{"status=finished", "unknown status finished"},
		{"limit=0", "limit must be an integer from 1 to 200"},
		{"cursor=%25%25", "invalid cursor"},
	} {
		items.pageErr = &board.APIError{Status: http.StatusBadRequest, Code: "invalid_request", Message: tc.message}
		resp := doItemQuery(t, srv.URL, http.MethodGet, "sess", tc.query, false, "")
		var body struct {
			Error struct{ Code, Message string } `json:"error"`
		}
		if resp.status != http.StatusBadRequest || json.Unmarshal(resp.body, &body) != nil || body.Error.Code != "invalid_request" || body.Error.Message != tc.message {
			t.Fatalf("%s -> %d %s", tc.query, resp.status, resp.body)
		}
	}

	items.pageErr = io.ErrUnexpectedEOF
	down := doItemQuery(t, srv.URL, http.MethodGet, "sess", "q=secret-text", false, "")
	if down.status != http.StatusInternalServerError || !strings.Contains(string(down.body), `"internal"`) {
		t.Fatalf("down %d %s", down.status, down.body)
	}
	if !strings.Contains(logs.String(), "list items") || strings.Contains(logs.String(), "secret-text") {
		t.Fatalf("logs %s", logs.String())
	}
}

func TestListItemsAuthentication(t *testing.T) {
	items := &fakeBoard{}
	srv := keyGateway(t, keyAccounts(), nil, items, nil)

	none := keyCall(t, srv, http.MethodGet, "/api/items?q=flow&limit=2", "", "", "", "")
	defer none.Body.Close()
	raw, _ := io.ReadAll(none.Body)
	if none.StatusCode != http.StatusUnauthorized || !strings.Contains(string(raw), `"unauthenticated"`) || len(items.pageQueries) != 0 {
		t.Fatalf("no credentials %d %s calls %d", none.StatusCode, raw, len(items.pageQueries))
	}

	key := keyCall(t, srv, http.MethodGet, "/api/items?q=flow&limit=2", "", bearer(apiKeySecret), "", "")
	defer key.Body.Close()
	raw, _ = io.ReadAll(key.Body)
	if key.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"nextCursor":null`) || len(items.pageQueries) != 1 || queryString(items.pageQueries[0].Q) != "flow" {
		t.Fatalf("api key %d %s calls %d", key.StatusCode, raw, len(items.pageQueries))
	}

	cookie := keyCall(t, srv, http.MethodGet, "/api/items?status=done", "", "", "", "sess")
	defer cookie.Body.Close()
	raw, _ = io.ReadAll(cookie.Body)
	if cookie.StatusCode != http.StatusOK || len(items.pageQueries) != 2 || queryString(items.pageQueries[1].Status) != "done" {
		t.Fatalf("cookie %d %s calls %d", cookie.StatusCode, raw, len(items.pageQueries))
	}
}
