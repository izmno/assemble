package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/board/internal/flags"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/httpapi" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/work"    // pragma: allowlist secret
)

func TestItemFlagRoutes(t *testing.T) {
	store := newAPIStore()
	store.users["user-ada"] = "Ada Lovelace"
	mem := &flagMem{items: store, rows: map[string][]flags.Flag{}}
	svc := items.New(store, store)
	srv := httptest.NewServer(httpapi.Router(httpapi.New(svc, nil, nil, nil, nil, nil, nil).WithFlags(flags.New(mem, store))))
	t.Cleanup(srv.Close)
	read := func(method, path, body string) httpapi.Item {
		t.Helper()
		status, raw := callJSON(t, srv, method, path, body)
		var got httpapi.Item
		if status >= 300 || json.Unmarshal([]byte(raw), &got) != nil || !strings.Contains(raw, `"flags":[`) {
			t.Fatalf("%s %s %d %s", method, path, status, raw)
		}
		return got
	}
	a := read(http.MethodPost, "/v1/items", `{"userId":"user-ada","title":"Proposal"}`).Id
	b := read(http.MethodPost, "/v1/items", `{"userId":"user-ada","title":"Spec"}`).Id
	if got := read(http.MethodGet, "/v1/items/"+a, ""); len(got.Flags) != 0 {
		t.Fatalf("no flags %+v", got.Flags)
	}
	at := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	mem.rows[b] = []flags.Flag{
		{ID: "flag-1", ItemID: b, Kind: flags.KindUpstreamChanged, Message: `"Proposal" was sent back`, SourceItemID: a, Reason: flags.ReasonSentBack, At: at},
		{ID: "flag-2", ItemID: b, Kind: flags.KindUpstreamChanged, Message: `"Other" has a new version (v2)`, SourceItemID: "other", Reason: flags.ReasonNewVersion, At: at.Add(time.Minute)},
	}
	got := read(http.MethodGet, "/v1/items/"+b, "").Flags
	want := httpapi.ItemFlag{Id: "flag-1", Kind: httpapi.UpstreamChanged, Message: `"Proposal" was sent back`, SourceItemId: a, Reason: httpapi.SentBack, At: at}
	if len(got) != 2 || got[0] != want || got[1].Id != "flag-2" {
		t.Fatalf("flags %+v", got)
	}
	status, raw := callJSON(t, srv, http.MethodGet, "/v1/items", "")
	var list httpapi.ItemList
	if status != http.StatusOK || json.Unmarshal([]byte(raw), &list) != nil || len(list.Items) != 2 || mem.reads != 3 ||
		len(list.Items[0].Flags)+len(list.Items[1].Flags) != 2 || strings.Contains(raw, `"flags":null`) {
		t.Fatalf("list %d %s reads %d", status, raw, mem.reads)
	}
	status, raw = callJSON(t, srv, http.MethodGet, "/v1/items?limit=1", "")
	list = httpapi.ItemList{}
	if status != http.StatusOK || json.Unmarshal([]byte(raw), &list) != nil || len(list.Items) != 1 || list.NextCursor == nil ||
		mem.reads != 4 || len(list.Items[0].Flags) != 2 || list.Items[0].Id != b {
		t.Fatalf("page %d %s reads %d", status, raw, mem.reads)
	}
	if got := read(http.MethodPatch, "/v1/items/"+b, `{"userId":"user-ada","revision":1,"title":"Spec two"}`); len(got.Flags) != 2 {
		t.Fatalf("edit %+v", got.Flags)
	}

	cases := []struct {
		path, want string
		status     int
	}{
		{"/v1/items/" + a + "/flags/flag-1?userId=user-ada", "flag not found", http.StatusNotFound},
		{"/v1/items/" + b + "/flags/missing?userId=user-ada", "flag not found", http.StatusNotFound},
		{"/v1/items/missing/flags/flag-1?userId=user-ada", "item not found", http.StatusNotFound},
		{"/v1/items/" + b + "/flags/flag-1", "user is required", http.StatusBadRequest},
		{"/v1/items/" + b + "/flags/flag-1?userId=nobody", "unknown user", http.StatusBadRequest},
		{"/v1/items/" + b + "/flags/flag-1?userId=user-ada&userId=user-ada", "invalid request", http.StatusBadRequest},
	}
	for _, tc := range cases {
		status, raw := callJSON(t, srv, http.MethodDelete, tc.path, "")
		code := map[int]string{http.StatusNotFound: `"not_found"`, http.StatusBadRequest: `"invalid_request"`}[tc.status]
		if status != tc.status || !strings.Contains(raw, code) || !strings.Contains(raw, tc.want) {
			t.Fatalf("%s %d %s", tc.path, status, raw)
		}
	}
	status, raw = callJSON(t, srv, http.MethodDelete, "/v1/items/"+b+"/flags/flag-1?userId=user-ada", "")
	if status != http.StatusNoContent || raw != "" || len(mem.cleared) != 1 || mem.cleared[0] != b+"|flag-1|user-ada" {
		t.Fatalf("clear %d %s %v", status, raw, mem.cleared)
	}
	if got := read(http.MethodGet, "/v1/items/"+b, "").Flags; len(got) != 1 || got[0].Id != "flag-2" {
		t.Fatalf("after clear %+v", got)
	}

	entry := work.Entry{Item: items.Item{ID: b, Title: "Spec", Status: "in_progress", CreatedAt: at, StatusChangedAt: at}}
	workSrv := httptest.NewServer(httpapi.Router(httpapi.New(svc, nil, nil, nil, nil, nil, nil).WithFlags(flags.New(mem, store)).WithWork(workBox{[]work.Entry{entry}})))
	t.Cleanup(workSrv.Close)
	if status, raw := callJSON(t, workSrv, http.MethodGet, "/v1/work?role=builder", ""); status != http.StatusOK || !strings.Contains(raw, `"id":"flag-2"`) {
		t.Fatalf("work %d %s", status, raw)
	}
}

type flagMem struct {
	items   *apiStore
	rows    map[string][]flags.Flag
	reads   int
	cleared []string
}

func (m *flagMem) ForItems(_ context.Context, ids []string) (map[string][]flags.Flag, error) {
	m.reads++
	out := map[string][]flags.Flag{}
	for _, id := range ids {
		if len(m.rows[id]) > 0 {
			out[id] = m.rows[id]
		}
	}
	return out, nil
}

func (m *flagMem) Clear(_ context.Context, itemID, flagID, userID, _ string, _ time.Time) error {
	if _, err := m.items.Get(context.Background(), itemID); err != nil {
		return flags.ErrItemNotFound
	}
	for i, f := range m.rows[itemID] {
		if f.ID == flagID {
			m.rows[itemID] = append(m.rows[itemID][:i:i], m.rows[itemID][i+1:]...)
			m.cleared = append(m.cleared, itemID+"|"+flagID+"|"+userID)
			return nil
		}
	}
	return flags.ErrNotFound
}
