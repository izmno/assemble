package board_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Izmno/assemble/pkg/inproc"                      // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/board" // pragma: allowlist secret
)

func TestCreateAndUpdateForwardProjectID(t *testing.T) {
	var method, path, raw string
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		body, _ := io.ReadAll(r.Body)
		raw = string(body)
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusCreated)
		}
		_, _ = io.WriteString(w, `{"id":"item-1","title":"Pan the map","description":null,"source":null,"createdBy":"Ada","createdAt":"2026-12-15T12:00:00Z","status":"in_progress","statusChangedAt":"2026-12-15T12:00:00Z","project":{"id":"7a310000-0000-4000-8000-000000000001","name":"Goblinery"}}`)
	})
	c := board.NewWithClient(inproc.BaseURL, inproc.Client(h))
	projectID := "7a310000-0000-4000-8000-000000000001"
	created, err := c.Create(context.Background(), board.NewItem{UserID: "user-ada", Title: "Pan the map", ProjectID: &projectID})
	if err != nil || method != http.MethodPost || path != "/v1/items" || created.Project == nil || created.Project.Name != "Goblinery" {
		t.Fatalf("create %s %s item %+v err %v", method, path, created, err)
	}
	var sent map[string]any
	if json.Unmarshal([]byte(raw), &sent) != nil || sent["projectId"] != projectID {
		t.Fatalf("create body %s", raw)
	}

	_, err = c.Create(context.Background(), board.NewItem{UserID: "user-ada", Title: "Pan the map"})
	if err != nil || strings.Contains(raw, "projectId") {
		t.Fatalf("omit create body %s err %v", raw, err)
	}

	got, err := c.UpdateItem(context.Background(), "item-1", board.ItemEdit{UserID: "user-ada", Revision: 1, HasProjectID: true, ProjectID: &projectID})
	if err != nil || method != http.MethodPatch || got.Project == nil || got.Project.ID != projectID {
		t.Fatalf("update %+v err %v", got, err)
	}
	sent = map[string]any{}
	if json.Unmarshal([]byte(raw), &sent) != nil || sent["projectId"] != projectID {
		t.Fatalf("update body %s", raw)
	}

	_, err = c.UpdateItem(context.Background(), "item-1", board.ItemEdit{UserID: "user-ada", Revision: 1, HasProjectID: true})
	if err != nil {
		t.Fatal(err)
	}
	sent = map[string]any{}
	if json.Unmarshal([]byte(raw), &sent) != nil {
		t.Fatal(raw)
	}
	if _, ok := sent["projectId"]; !ok || sent["projectId"] != nil {
		t.Fatalf("clear body %s", raw)
	}

	_, err = c.UpdateItem(context.Background(), "item-1", board.ItemEdit{UserID: "user-ada", Revision: 1})
	if err != nil || strings.Contains(raw, "projectId") {
		t.Fatalf("keep body %s err %v", raw, err)
	}
}

func TestListPageForwardsProjectID(t *testing.T) {
	var rawQuery string
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rawQuery = r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"items":[{"id":"i1","title":"Flow","description":null,"source":null,"createdBy":"Ada","createdAt":"2026-12-15T12:00:00Z","status":"in_progress","project":null}],"nextCursor":null}`)
	})
	c := board.NewWithClient(inproc.BaseURL, inproc.Client(h))
	text := func(s string) *string { return &s }
	page, err := c.ListPage(context.Background(), board.ItemQuery{
		ProjectID: text("none"), Status: text("in_progress"), Limit: text("5"),
	})
	if err != nil || rawQuery != "limit=5&projectId=none&status=in_progress" || len(page.Items) != 1 || page.Items[0].Project != nil {
		t.Fatalf("query %q page %+v err %v", rawQuery, page, err)
	}
}

func TestGetItemDecodesProject(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"item-1","title":"Rate limit","description":null,"source":null,"createdBy":"Ada","createdAt":"2026-12-12T08:00:00Z","status":"in_progress","statusChangedAt":"2026-12-12T08:00:00Z","project":{"id":"7a310000-0000-4000-8000-000000000001","name":"Goblinery"}}`)
	})
	c := board.NewWithClient(inproc.BaseURL, inproc.Client(h))
	got, err := c.GetItem(context.Background(), "item-1")
	if err != nil || got.Project == nil || got.Project.ID != "7a310000-0000-4000-8000-000000000001" || got.Project.Name != "Goblinery" {
		t.Fatalf("%+v err %v", got, err)
	}
}
