package board_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/Izmno/assemble/pkg/inproc"                      // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/board" // pragma: allowlist secret
)

func TestRejectReopenDeleteClient(t *testing.T) {
	var method, path, query, raw, contentType string
	var status int
	var reply string
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path, query = r.Method, r.URL.EscapedPath(), r.URL.RawQuery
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
	when := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	status = http.StatusOK
	reply = `{"id":"item-1","title":"Rate limit","description":null,"source":null,"createdBy":"Ada","createdAt":"2026-12-15T12:00:00Z","status":"rejected","statusChangedAt":"2026-12-15T12:00:00Z","rejectedAt":"2026-12-15T12:00:00Z"}`
	got, err := c.RejectItem(context.Background(), "a/b", board.ItemReject{UserID: "user-ada", Reason: "Out of scope"})
	if err != nil || method != http.MethodPost || path != "/v1/items/a%2Fb/reject" || contentType != "application/json" {
		t.Fatalf("%s %s type %q err %v", method, path, contentType, err)
	}
	var sent map[string]any
	if err = json.Unmarshal([]byte(raw), &sent); err != nil || sent["userId"] != "user-ada" || sent["reason"] != "Out of scope" || len(sent) != 2 {
		t.Fatalf("body %s err %v", raw, err)
	}
	if got.ID != "item-1" || got.Status != "rejected" || got.RejectedAt == nil || !got.RejectedAt.Equal(when) {
		t.Fatalf("%+v", got)
	}

	reply = `{"id":"item-1","title":"Rate limit","description":null,"source":null,"createdBy":"Ada","createdAt":"2026-12-14T08:00:00Z","status":"changes_requested","statusChangedAt":"2026-12-14T08:00:00Z","rejectedAt":null}`
	got, err = c.ReopenItem(context.Background(), "item-1", "user-ada")
	if err != nil || method != http.MethodPost || path != "/v1/items/item-1/reopen" || got.Status != "changes_requested" || got.RejectedAt != nil {
		t.Fatalf("%s %s %+v %v", method, path, got, err)
	}
	sent = map[string]any{}
	if err = json.Unmarshal([]byte(raw), &sent); err != nil || sent["userId"] != "user-ada" || len(sent) != 1 {
		t.Fatalf("reopen %s %v", raw, err)
	}

	status = http.StatusNoContent
	reply = ""
	if err = c.DeleteItem(context.Background(), "a/b", "user-ada"); err != nil || method != http.MethodDelete || path != "/v1/items/a%2Fb" || query != "userId=user-ada" || raw != "" || contentType != "" {
		t.Fatalf("%s %s?%s type %q body %q err %v", method, path, query, contentType, raw, err)
	}
}
