package board_test

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/pkg/inproc"                      // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/board" // pragma: allowlist secret
)

func TestListChanges(t *testing.T) {
	var method, path, rawQuery, contentType string
	var status int
	var reply string
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method = r.Method
		path = r.URL.EscapedPath()
		rawQuery = r.URL.RawQuery
		contentType = r.Header.Get("Content-Type")
		if r.Body != nil {
			buf, _ := io.ReadAll(r.Body)
			if len(buf) != 0 {
				t.Errorf("body %q", buf)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, reply)
	})
	c := board.NewWithClient(inproc.BaseURL, inproc.Client(h))
	when := time.Date(2026, 12, 13, 15, 4, 5, 0, time.UTC)
	station := "33333333-3333-4333-8333-333333333333"
	status = http.StatusOK
	reply = `{"changes":[
		{"seq":8,"kind":"item.changed","itemId":"11111111-1111-4111-8111-111111111111","stationId":null,"at":"2026-12-13T15:04:05Z"},
		{"seq":9,"kind":"message.created","itemId":"11111111-1111-4111-8111-111111111111","stationId":"33333333-3333-4333-8333-333333333333","at":"2026-12-13T15:04:05Z"}
	],"next":9}`

	for _, tc := range []struct {
		after string
		limit int
		query string
	}{
		{"latest", 0, "after=latest"},
		{"0007", 0, "after=0007"},
		{"12", 500, "after=12&limit=500"},
	} {
		page, err := c.ListChanges(context.Background(), tc.after, tc.limit)
		if err != nil {
			t.Fatal(err)
		}
		if method != http.MethodGet || path != "/v1/changes" || rawQuery != tc.query || contentType != "" {
			t.Fatalf("after %s limit %d %s %s %q type %q", tc.after, tc.limit, method, path, rawQuery, contentType)
		}
		if page.Next != 9 || len(page.Changes) != 2 {
			t.Fatalf("page %+v", page)
		}
		if page.Changes[0].Seq != 8 || page.Changes[0].Kind != "item.changed" || page.Changes[0].StationID != nil || page.Changes[0].ItemID != "11111111-1111-4111-8111-111111111111" || !page.Changes[0].At.Equal(when) {
			t.Fatalf("inbox %+v", page.Changes[0])
		}
		if page.Changes[1].Seq != 9 || page.Changes[1].Kind != "message.created" || page.Changes[1].StationID == nil || *page.Changes[1].StationID != station {
			t.Fatalf("station %+v", page.Changes[1])
		}
	}

	for _, body := range []string{`{"changes":null,"next":4}`, `{"next":4}`} {
		reply = body
		page, err := c.ListChanges(context.Background(), "latest", 0)
		if err != nil || page.Changes == nil || len(page.Changes) != 0 || page.Next != 4 || rawQuery != "after=latest" {
			t.Fatalf("body %s page %#v err %v query %s", body, page, err, rawQuery)
		}
	}

	status = http.StatusGone
	reply = `{"error":{"code":"cursor_expired","message":"cursor expired"}}`
	_, err := c.ListChanges(context.Background(), "2", 500)
	if !board.IsStatus(err, http.StatusGone) || !strings.Contains(err.Error(), "cursor expired") {
		t.Fatalf("gone %v", err)
	}
	status = http.StatusInternalServerError
	reply = `{"error":{"code":"internal","message":"board unavailable"}}`
	_, err = c.ListChanges(context.Background(), "2", 1)
	if board.IsStatus(err, http.StatusGone) || !board.IsStatus(err, http.StatusInternalServerError) || !strings.Contains(err.Error(), "board unavailable") {
		t.Fatalf("500 %v", err)
	}
}
