package board_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/pkg/inproc"                      // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/board" // pragma: allowlist secret
)

func TestUpdateAndRevisionsClient(t *testing.T) {
	var method, path, contentType, raw string
	var status int
	var reply string
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.EscapedPath()
		contentType = r.Header.Get("Content-Type")
		raw = ""
		if r.Body != nil {
			buf, _ := io.ReadAll(r.Body)
			raw = string(buf)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, reply)
	})
	c := board.NewWithClient(inproc.BaseURL, inproc.Client(h))
	status = http.StatusOK
	reply = `{"id":"item-1","title":"B","description":null,"source":null,"createdBy":"Ada","createdAt":"2026-12-15T12:00:00Z","status":"in_progress","statusChangedAt":"2026-12-15T12:00:00Z","revision":2}`
	title := "B"
	got, err := c.UpdateItem(context.Background(), "a/b", board.ItemEdit{UserID: "user-ada", Revision: 1, Title: &title, HasTitle: true})
	if err != nil || method != http.MethodPatch || path != "/v1/items/a%2Fb" || contentType != "application/json" || got.Revision != 2 || got.Title != "B" {
		t.Fatalf("%s %s type %q item %+v err %v", method, path, contentType, got, err)
	}
	var sent map[string]any
	if json.Unmarshal([]byte(raw), &sent) != nil || sent["userId"] != "user-ada" || sent["revision"] != float64(1) || sent["title"] != "B" || len(sent) != 3 {
		t.Fatalf("body %s", raw)
	}

	_, err = c.UpdateItem(context.Background(), "item-1", board.ItemEdit{
		UserID: "user-ada", Revision: 2, HasDescription: true, HasSource: true, Source: strPtr("https://example.com/spec"),
	})
	if err != nil {
		t.Fatal(err)
	}
	sent = map[string]any{}
	if json.Unmarshal([]byte(raw), &sent) != nil || sent["description"] != nil || sent["source"] != "https://example.com/spec" || sent["userId"] != "user-ada" {
		t.Fatalf("clear %s", raw)
	}
	if _, ok := sent["title"]; ok || len(sent) != 4 {
		t.Fatalf("keys %s", raw)
	}

	when := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	reply = `{"revisions":[{"revision":1,"title":"A","description":"Earlier","source":null,"editedBy":"Ada Lovelace","editedAt":"2026-12-15T12:00:00Z"}]}`
	list, err := c.ListItemRevisions(context.Background(), "a/b")
	if err != nil || method != http.MethodGet || path != "/v1/items/a%2Fb/revisions" || contentType != "" || len(list) != 1 {
		t.Fatalf("%s %s type %q len %d err %v", method, path, contentType, len(list), err)
	}
	if list[0].Revision != 1 || list[0].Title != "A" || list[0].EditedBy != "Ada Lovelace" || list[0].Description == nil || *list[0].Description != "Earlier" || !list[0].EditedAt.Equal(when) {
		t.Fatalf("%+v", list[0])
	}
	reply = `{"revisions":null}`
	list, err = c.ListItemRevisions(context.Background(), "item-1")
	if err != nil || list == nil || len(list) != 0 {
		t.Fatalf("empty %#v err %v", list, err)
	}

	status = http.StatusConflict
	reply = `{"error":{"code":"stale_revision","message":"item was changed by someone else"}}`
	_, err = c.UpdateItem(context.Background(), "item-1", board.ItemEdit{UserID: "user-ada", Revision: 1})
	var api *board.APIError
	if !errors.As(err, &api) || api.Status != http.StatusConflict || api.Code != "stale_revision" || api.Message != "item was changed by someone else" {
		t.Fatalf("%v", err)
	}
}

func TestListItemRevisionsOverOneMiB(t *testing.T) {
	desc := strings.Repeat("é", 1<<20)
	reply := `{"revisions":[{"revision":1,"title":"A","description":"` + desc + `","source":null,"editedBy":"Ada","editedAt":"2026-12-15T12:00:00Z"}]}`
	if len(reply) <= 1<<20 {
		t.Fatalf("fixture %d", len(reply))
	}
	h := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, reply)
	})
	c := board.NewWithClient(inproc.BaseURL, inproc.Client(h))
	list, err := c.ListItemRevisions(context.Background(), "item-1")
	if err != nil || len(list) != 1 || list[0].Revision != 1 || list[0].Title != "A" || list[0].Description == nil || *list[0].Description != desc {
		n := 0
		if len(list) == 1 && list[0].Description != nil {
			n = len(*list[0].Description)
		}
		t.Fatalf("len %d desc %d err %v", len(list), n, err)
	}
}

func strPtr(s string) *string { return &s }
