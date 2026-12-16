package board_test

import (
	"context"
	"io"
	"net/http"
	"testing"

	"github.com/Izmno/assemble/pkg/inproc"                      // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/board" // pragma: allowlist secret
)

func TestLinksAndFlagsClient(t *testing.T) {
	var method, path, query, raw string
	status, reply := http.StatusOK, ""
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path, query = r.Method, r.URL.EscapedPath(), r.URL.RawQuery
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
	ctx := context.Background()

	reply = `{"id":"a","title":"A","createdBy":"Ada","createdAt":"2026-12-15T12:00:00Z","links":{"dependsOn":["b"],"dependedOnBy":[],"derivedFrom":[],"derivedInto":["c"]},"flags":[{"id":"f1","kind":"some_new_kind","message":"m","sourceItemId":"b","reason":"other","at":"2026-12-15T12:00:00Z"}]}`
	got, err := c.GetItem(ctx, "a")
	if err != nil || got.Links == nil || len(got.Links.DependsOn) != 1 || got.Links.DependsOn[0] != "b" || got.Links.DerivedInto[0] != "c" || len(got.Flags) != 1 || got.Flags[0].Kind != "some_new_kind" || got.Flags[0].SourceItemID != "b" || got.Flags[0].Reason != "other" {
		t.Fatalf("%+v err %v", got, err)
	}

	status = http.StatusCreated
	reply = `{"type":"depends_on","targetId":"b","createdAt":"2026-12-15T12:00:00Z"}`
	link, err := c.CreateLink(ctx, "a/x", board.NewLink{UserID: "user-ada", Type: "depends_on", TargetID: "b"})
	if err != nil || method != http.MethodPost || path != "/v1/items/a%2Fx/links" || link.TargetID != "b" || link.Type != "depends_on" || link.CreatedAt.IsZero() {
		t.Fatalf("%s %s %+v err %v", method, path, link, err)
	}
	if raw != `{"targetId":"b","type":"depends_on","userId":"user-ada"}` {
		t.Fatalf("body %s", raw)
	}

	status, reply = http.StatusNoContent, ""
	if err := c.DeleteLink(ctx, "a", "depends_on", "b/y", "user-ada"); err != nil || method != http.MethodDelete || path != "/v1/items/a/links/depends_on/b%2Fy" || query != "userId=user-ada" {
		t.Fatalf("%s %s?%s err %v", method, path, query, err)
	}
	if err := c.ClearFlag(ctx, "b", "f1", "user-ada"); err != nil || method != http.MethodDelete || path != "/v1/items/b/flags/f1" || query != "userId=user-ada" {
		t.Fatalf("%s %s?%s err %v", method, path, query, err)
	}
}
