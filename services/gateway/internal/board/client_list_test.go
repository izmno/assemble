package board_test

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Izmno/assemble/pkg/inproc"                      // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/board" // pragma: allowlist secret
)

func TestListPageClient(t *testing.T) {
	var path, raw string
	var status int
	var reply string
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, raw = r.URL.Path, r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, reply)
	})
	c := board.NewWithClient(inproc.BaseURL, inproc.Client(h))
	text := func(s string) *string { return &s }

	status = http.StatusOK
	reply = `{"items":[{"id":"i1","title":"Flow","description":null,"source":null,"createdBy":"Ada","createdAt":"2026-12-15T12:00:00Z","status":"done"}],"nextCursor":"abc"}`
	page, err := c.ListPage(context.Background(), board.ItemQuery{Q: text("flow"), Limit: text("2")})
	if err != nil || path != "/v1/items" || raw != "limit=2&q=flow" || len(page.Items) != 1 || page.Items[0].Title != "Flow" || page.NextCursor == nil || *page.NextCursor != "abc" {
		t.Fatalf("path %s query %q page %+v err %v", path, raw, page, err)
	}

	reply = `{"items":null,"nextCursor":null}`
	page, err = c.ListPage(context.Background(), board.ItemQuery{})
	if err != nil || raw != "" || page.Items == nil || len(page.Items) != 0 || page.NextCursor != nil {
		t.Fatalf("query %q page %+v err %v", raw, page, err)
	}

	page, err = c.ListPage(context.Background(), board.ItemQuery{StationID: text("inbox"), Q: text(""), Status: text("in_progress,done"), Cursor: text("a+b/c=")})
	if err != nil || raw != "cursor=a%2Bb%2Fc%3D&q=&stationId=inbox&status=in_progress%2Cdone" {
		t.Fatalf("query %q err %v", raw, err)
	}

	status = http.StatusBadRequest
	reply = `{"error":{"code":"invalid_request","message":"unknown status finished"}}`
	_, err = c.ListPage(context.Background(), board.ItemQuery{Status: text("finished")})
	if !board.IsStatus(err, http.StatusBadRequest) || !strings.Contains(err.Error(), "unknown status finished") {
		t.Fatalf("err %v", err)
	}
}
