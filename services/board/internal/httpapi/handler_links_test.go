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
	"github.com/Izmno/assemble/services/board/internal/links"   // pragma: allowlist secret
)

func TestItemLinkRoutes(t *testing.T) {
	store := newAPIStore()
	store.users["user-ada"] = "Ada Lovelace"
	mem := &linkMem{items: store}
	srv := httptest.NewServer(httpapi.Router(httpapi.New(items.New(store, store), nil, nil, nil, nil, nil, nil).WithLinks(links.New(mem, store))))
	t.Cleanup(srv.Close)
	create := func(title string) string {
		t.Helper()
		status, raw := callJSON(t, srv, http.MethodPost, "/v1/items", `{"userId":"user-ada","title":"`+title+`"}`)
		var body struct {
			ID string `json:"id"`
		}
		if status != http.StatusCreated || json.Unmarshal([]byte(raw), &body) != nil || body.ID == "" || strings.Contains(raw, `"links"`) {
			t.Fatalf("create %s %d %s", title, status, raw)
		}
		return body.ID
	}
	a, b, c := create("Proposal"), create("Spec"), create("Follow-up")
	status, raw := callJSON(t, srv, http.MethodGet, "/v1/items/"+a, "")
	if status != http.StatusOK || !emptyLinks(t, raw) {
		t.Fatalf("empty %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodPost, "/v1/items/"+a+"/links", `{"userId":"user-ada","type":"depends_on","targetId":"`+b+`"}`)
	var made struct {
		Type     string `json:"type"`
		TargetID string `json:"targetId"`
	}
	if status != http.StatusCreated || json.Unmarshal([]byte(raw), &made) != nil || made.Type != "depends_on" || made.TargetID != b || !strings.Contains(raw, `"createdAt"`) {
		t.Fatalf("add %d %s", status, raw)
	}
	if from, to := readLinks(t, srv, a), readLinks(t, srv, b); !sameIDs(from.DependsOn, b) || !sameIDs(to.DependedOnBy, a) {
		t.Fatalf("depends %+v %+v", from, to)
	}
	status, raw = callJSON(t, srv, http.MethodPost, "/v1/items/"+a+"/links", `{"userId":"user-ada","type":"derived_from","targetId":"`+b+`"}`)
	if status != http.StatusCreated {
		t.Fatalf("derived %d %s", status, raw)
	}
	if from, to := readLinks(t, srv, a), readLinks(t, srv, b); !sameIDs(from.DerivedFrom, b) || !sameIDs(to.DerivedInto, a) {
		t.Fatalf("derived %+v %+v", from, to)
	}
	status, raw = callJSON(t, srv, http.MethodPost, "/v1/items/"+a+"/links", `{"userId":"user-ada","type":"derived_from","targetId":"`+b+`"}`)
	if status != http.StatusConflict || !strings.Contains(raw, `"link_exists"`) || !strings.Contains(raw, "link exists") {
		t.Fatalf("derived dup %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodPost, "/v1/items/"+b+"/links", `{"userId":"user-ada","type":"depends_on","targetId":"`+c+`"}`)
	if status != http.StatusCreated {
		t.Fatalf("chain %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodPost, "/v1/items/"+c+"/links", `{"userId":"user-ada","type":"depends_on","targetId":"`+a+`"}`)
	if status != http.StatusConflict || !strings.Contains(raw, `"link_cycle"`) || !strings.Contains(raw, "link would create a cycle") {
		t.Fatalf("cycle %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodPost, "/v1/items/"+a+"/links", `{"userId":"user-ada","type":"depends_on","targetId":"`+a+`"}`)
	if status != http.StatusBadRequest || !strings.Contains(raw, `"invalid_request"`) {
		t.Fatalf("self %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodPost, "/v1/items/"+a+"/links", `{"userId":"user-ada","type":"derived_from","targetId":"`+c+`"}`)
	if status != http.StatusConflict || !strings.Contains(raw, `"link_exists"`) || !strings.Contains(raw, "item already derives from another item") {
		t.Fatalf("parent %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodPost, "/v1/items/"+a+"/links", `{"userId":"user-ada","type":"depends_on","targetId":"`+b+`"}`)
	if status != http.StatusConflict || !strings.Contains(raw, `"link_exists"`) || !strings.Contains(raw, "link exists") {
		t.Fatalf("dup %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodDelete, "/v1/items/"+a+"/links/depends_on/"+b+"?userId=user-ada", "")
	if status != http.StatusNoContent || raw != "" {
		t.Fatalf("delete %d %s", status, raw)
	}
	if from, to := readLinks(t, srv, a), readLinks(t, srv, b); len(from.DependsOn) != 0 || len(to.DependedOnBy) != 0 {
		t.Fatalf("cleared %+v %+v", from, to)
	}
	status, raw = callJSON(t, srv, http.MethodDelete, "/v1/items/"+a+"/links/depends_on/"+b+"?userId=user-ada", "")
	if status != http.StatusNotFound || !strings.Contains(raw, `"not_found"`) {
		t.Fatalf("missing link %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodPost, "/v1/items/"+a+"/links", `{"userId":"user-ada","type":"blocks","targetId":"`+c+`"}`)
	if status != http.StatusBadRequest || !strings.Contains(raw, `"invalid_request"`) {
		t.Fatalf("type %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodPost, "/v1/items/"+a+"/links", `{"type":"depends_on","targetId":"`+c+`"}`)
	if status != http.StatusBadRequest || !strings.Contains(raw, "user is required") {
		t.Fatalf("user %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodPost, "/v1/items/"+a+"/links", `{"userId":"user-ada","type":"depends_on"}`)
	if status != http.StatusBadRequest || !strings.Contains(raw, "target is required") {
		t.Fatalf("target %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodPost, "/v1/items/missing/links", `{"userId":"user-ada","type":"depends_on","targetId":"`+b+`"}`)
	if status != http.StatusNotFound || !strings.Contains(raw, `"not_found"`) {
		t.Fatalf("item %d %s", status, raw)
	}
	status, raw = callJSON(t, srv, http.MethodPost, "/v1/items/"+a+"/links", `{"userId":"user-ada","type":"depends_on","targetId":"missing"}`)
	if status != http.StatusNotFound || !strings.Contains(raw, `"not_found"`) {
		t.Fatalf("missing target %d %s", status, raw)
	}
	if !sameIDs(mem.changes[:2], a, b) {
		t.Fatalf("changes %v", mem.changes)
	}
	status, raw = callJSON(t, srv, http.MethodGet, "/v1/items", "")
	if status != http.StatusOK || strings.Contains(raw, `"links"`) {
		t.Fatalf("list %d %s", status, raw)
	}
}

func emptyLinks(t *testing.T, raw string) bool {
	t.Helper()
	got := decodeLinks(t, raw)
	return got.DependsOn != nil && got.DependedOnBy != nil && got.DerivedFrom != nil && got.DerivedInto != nil && len(got.DependsOn)+len(got.DependedOnBy)+len(got.DerivedFrom)+len(got.DerivedInto) == 0
}

func readLinks(t *testing.T, srv *httptest.Server, id string) linkLists {
	t.Helper()
	status, raw := callJSON(t, srv, http.MethodGet, "/v1/items/"+id, "")
	if status != http.StatusOK {
		t.Fatalf("read %d %s", status, raw)
	}
	return decodeLinks(t, raw)
}

type linkLists struct {
	DependsOn    []string `json:"dependsOn"`
	DependedOnBy []string `json:"dependedOnBy"`
	DerivedFrom  []string `json:"derivedFrom"`
	DerivedInto  []string `json:"derivedInto"`
}

func decodeLinks(t *testing.T, raw string) linkLists {
	t.Helper()
	var body struct {
		Links linkLists `json:"links"`
	}
	if err := json.Unmarshal([]byte(raw), &body); err != nil {
		t.Fatal(err)
	}
	return body.Links
}

func sameIDs(got []string, want ...string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range want {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

type linkMem struct {
	items   *apiStore
	edges   []links.Edge
	changes []string
}

func (m *linkMem) Add(_ context.Context, itemID, targetID, typ, _ string, at time.Time) (links.Link, error) {
	if _, err := m.items.Get(context.Background(), itemID); err != nil {
		return links.Link{}, links.ErrItemNotFound
	}
	if _, err := m.items.Get(context.Background(), targetID); err != nil {
		return links.Link{}, links.ErrTargetNotFound
	}
	if err := links.Check(m.edges, itemID, typ, targetID); err != nil {
		return links.Link{}, err
	}
	m.edges = append(m.edges, links.Edge{ItemID: itemID, Type: typ, TargetID: targetID, CreatedAt: at})
	m.changes = append(m.changes, itemID, targetID)
	return links.Link{Type: typ, TargetID: targetID, CreatedAt: at}, nil
}

func (m *linkMem) Remove(_ context.Context, itemID, typ, targetID string, _ time.Time) error {
	if _, err := m.items.Get(context.Background(), itemID); err != nil {
		return links.ErrItemNotFound
	}
	if _, err := m.items.Get(context.Background(), targetID); err != nil {
		return links.ErrTargetNotFound
	}
	for i, edge := range m.edges {
		if edge.ItemID == itemID && edge.Type == typ && edge.TargetID == targetID {
			m.edges = append(m.edges[:i], m.edges[i+1:]...)
			m.changes = append(m.changes, itemID, targetID)
			return nil
		}
	}
	return links.ErrMissing
}

func (m *linkMem) Lists(_ context.Context, itemID string) (links.Lists, error) {
	var touching []links.Edge
	for _, edge := range m.edges {
		if edge.ItemID == itemID || edge.TargetID == itemID {
			touching = append(touching, edge)
		}
	}
	return links.Group(itemID, touching), nil
}
