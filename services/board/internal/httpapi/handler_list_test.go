package httpapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/pkg/item"                        // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/httpapi" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items"   // pragma: allowlist secret
)

func TestListItemsSearch(t *testing.T) {
	srv, svc, _ := newListServer(t)
	at := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	createListed(t, svc, "Inbox flow", "", at)
	createListed(t, svc, "Edit items", "revision", at.Add(time.Second))
	eqHTTP(t, getPage(t, srv.URL+"/v1/items?q=REVISION"), false, "Edit items")
}

func TestListItemsStatusFilter(t *testing.T) {
	srv, svc, store := newListServer(t)
	at := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	build := createListed(t, svc, "Build", "", at)
	review := createListed(t, svc, "Review", "", at.Add(time.Second))
	ship := createListed(t, svc, "Ship", "", at.Add(2*time.Second))
	placeListed(store, build, nil, items.StatusInProgress)
	placeListed(store, review, nil, "awaiting_review")
	placeListed(store, ship, nil, "done")
	eqHTTP(t, getPage(t, srv.URL+"/v1/items?status=awaiting_review,done"), false, "Ship", "Review")
}

func TestListItemsFiltersCombine(t *testing.T) {
	srv, svc, store := newListServer(t)
	at := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	s1 := "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee"
	s2 := "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	flow := createListed(t, svc, "Inbox flow", "", at)
	other := createListed(t, svc, "Edit items", "", at.Add(time.Second))
	done := createListed(t, svc, "flow done", "", at.Add(2*time.Second))
	west := createListed(t, svc, "flow west", "", at.Add(3*time.Second))
	notes := createListed(t, svc, "Notes", "the flow chart", at.Add(4*time.Second))
	placeListed(store, flow, &s1, items.StatusInProgress)
	placeListed(store, other, &s1, items.StatusInProgress)
	placeListed(store, done, &s1, "done")
	placeListed(store, west, &s2, items.StatusInProgress)
	placeListed(store, notes, &s1, items.StatusInProgress)
	eqHTTP(t, getPage(t, srv.URL+"/v1/items?q=flow&status=in_progress&stationId="+s1), false, "Notes", "Inbox flow")
}

func TestListItemsLimit(t *testing.T) {
	srv, svc, _ := newListServer(t)
	seedHTTP(t, svc, 5)
	eqHTTP(t, getPage(t, srv.URL+"/v1/items?limit=2"), true, "item-5", "item-4")
}

func TestListItemsNextPage(t *testing.T) {
	srv, svc, _ := newListServer(t)
	seedHTTP(t, svc, 5)
	first := getPage(t, srv.URL+"/v1/items?limit=2")
	if first.next == nil {
		t.Fatal(first.raw)
	}
	createListed(t, svc, "item-6", "", time.Date(2026, 12, 11, 12, 0, 6, 0, time.UTC))
	second := getPage(t, srv.URL+"/v1/items?limit=2&cursor="+url.QueryEscape(*first.next))
	if second.next == nil {
		t.Fatalf("second %s", second.raw)
	}
	third := getPage(t, srv.URL+"/v1/items?limit=2&cursor="+url.QueryEscape(*second.next))
	eqHTTP(t, second, true, "item-3", "item-2")
	eqHTTP(t, third, false, "item-1")
}

func TestListItemsDefault(t *testing.T) {
	srv, svc, _ := newListServer(t)
	at := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	for i := 0; i < items.MaxList+50; i++ {
		createListed(t, svc, fmt.Sprintf("n-%03d", i), "", at.Add(time.Duration(i)*time.Millisecond))
	}
	page := getPage(t, srv.URL+"/v1/items")
	if page.status != http.StatusOK || len(page.titles) != items.MaxList || page.next != nil || page.titles[0] != "n-249" || page.titles[items.MaxList-1] != "n-050" || !strings.Contains(page.raw, `"nextCursor":null`) {
		t.Fatalf("len %d status %d %s", len(page.titles), page.status, page.raw)
	}
}

func TestListItemsBadParameters(t *testing.T) {
	srv, _, _ := newListServer(t)
	long := url.QueryEscape(strings.Repeat("a", 201))
	cases := []struct{ query, msg string }{
		{"status=finished", "unknown status finished"},
		{"limit=0", "limit must be an integer from 1 to 200"},
		{"limit=201", "limit must be an integer from 1 to 200"},
		{"limit=abc", "limit must be an integer from 1 to 200"},
		{"cursor=" + url.QueryEscape("@@@"), "invalid cursor"},
		{"q=" + long, "q must be at most 200 characters"},
		{"projectId=", "projectId must be a project id or none"},
		{"projectId=NONE", "projectId must be a project id or none"},
		{"projectId=bad", "projectId must be a project id or none"},
		{"projectId=not-a-uuid", "projectId must be a project id or none"},
	}
	for _, tc := range cases {
		resp, err := http.Get(srv.URL + "/v1/items?" + tc.query)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(raw), `"invalid_request"`) || !strings.Contains(string(raw), tc.msg) {
			t.Fatalf("%s -> %d %s", tc.query, resp.StatusCode, raw)
		}
	}
}

func TestListItemsBlankQuery(t *testing.T) {
	srv, svc, _ := newListServer(t)
	at := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	for i, title := range []string{"One", "Two", "Three"} {
		createListed(t, svc, title, "", at.Add(time.Duration(i)*time.Second))
	}
	eqHTTP(t, getPage(t, srv.URL+"/v1/items?q=%20"), false, "Three", "Two", "One")
}

func newListServer(t *testing.T) (*httptest.Server, *items.Service, *apiStore) {
	t.Helper()
	store := newAPIStore()
	store.users["user-ada"] = "Ada Lovelace"
	svc := items.New(store, store)
	srv := httptest.NewServer(httpapi.Router(httpapi.New(svc, nil, nil, nil, nil, nil, nil)))
	t.Cleanup(srv.Close)
	return srv, svc, store
}

func seedHTTP(t *testing.T, svc *items.Service, n int) {
	t.Helper()
	at := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	for i := 1; i <= n; i++ {
		createListed(t, svc, fmt.Sprintf("item-%d", i), "", at.Add(time.Duration(i)*time.Second))
	}
}

func createListed(t *testing.T, svc *items.Service, title, description string, at time.Time) string {
	t.Helper()
	svc.SetClock(func() time.Time { return at })
	var desc *string
	if description != "" {
		desc = &description
	}
	got, err := svc.Create(context.Background(), "user-ada", item.Input{Title: title, Description: desc})
	if err != nil {
		t.Fatal(err)
	}
	return got.ID
}

func placeListed(store *apiStore, id string, station *string, status string) {
	store.mu.Lock()
	defer store.mu.Unlock()
	for i := range store.rows {
		if store.rows[i].ID == id {
			store.rows[i].StationID = station
			store.rows[i].Status = status
		}
	}
}

type listedPage struct {
	status int
	raw    string
	titles []string
	next   *string
}

func getPage(t *testing.T, rawURL string) listedPage {
	t.Helper()
	resp, err := http.Get(rawURL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	var body struct {
		Items []struct {
			Title string `json:"title"`
		} `json:"items"`
		Next *string `json:"nextCursor"`
	}
	if resp.StatusCode == http.StatusOK {
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
	}
	titles := make([]string, len(body.Items))
	for i := range body.Items {
		titles[i] = body.Items[i].Title
	}
	return listedPage{status: resp.StatusCode, raw: string(raw), titles: titles, next: body.Next}
}

func eqHTTP(t *testing.T, page listedPage, more bool, want ...string) {
	t.Helper()
	if page.status != http.StatusOK || (page.next != nil) != more || len(page.titles) != len(want) {
		t.Fatalf("%d more %v %s", page.status, page.next != nil, page.raw)
	}
	for i, title := range want {
		if page.titles[i] != title {
			t.Fatalf("got %v", page.titles)
		}
	}
}
