package board_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"testing"

	"github.com/Izmno/assemble/pkg/inproc"                      // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/board" // pragma: allowlist secret
)

func TestPropertiesClient(t *testing.T) {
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
	reply = `{"id":"11111111-1111-4111-8111-111111111111","number":22,"title":"Web","description":null,"source":null,"createdBy":"Ada","createdAt":"2026-12-15T12:00:00Z","status":"in_progress","statusChangedAt":"2026-12-15T12:00:00Z","properties":{"component":"web"}}`
	got, err := c.GetItem(context.Background(), "22")
	if err != nil || method != http.MethodGet || path != "/v1/items/22" || contentType != "" || got.Number != 22 || got.ID != "11111111-1111-4111-8111-111111111111" || string(got.Properties["component"]) != `"web"` {
		t.Fatalf("%s %s type %q item %+v err %v", method, path, contentType, got, err)
	}
	for _, ref := range []string{"007", "0"} {
		if _, err = c.GetItem(context.Background(), ref); err != nil || path != "/v1/items/"+ref {
			t.Fatalf("%s path %s err %v", ref, path, err)
		}
	}

	reply = `{"id":"11111111-1111-4111-8111-111111111111","number":22,"title":"Web","description":null,"source":null,"createdBy":"Ada","createdAt":"2026-12-15T12:00:00Z","properties":{"breaking":false}}`
	props := map[string]json.RawMessage{
		"breaking": json.RawMessage("false"),
		"ratio":    json.RawMessage("1.0"),
		"gone":     json.RawMessage("null"),
		"pr":       json.RawMessage(`{"url":"https://example.com/pull/1"}`),
	}
	got, err = c.SetProperties(context.Background(), "a/b", board.ItemProperties{UserID: "user-ada", Properties: props})
	if err != nil || method != http.MethodPut || path != "/v1/items/a%2Fb/properties" || contentType != "application/json" || got.Number != 22 || string(got.Properties["breaking"]) != "false" {
		t.Fatalf("%s %s type %q item %+v err %v", method, path, contentType, got, err)
	}
	var sent struct {
		UserID     string                     `json:"userId"`
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if json.Unmarshal([]byte(raw), &sent) != nil || sent.UserID != "user-ada" || len(sent.Properties) != 4 || string(sent.Properties["breaking"]) != "false" || string(sent.Properties["ratio"]) != "1.0" || string(sent.Properties["gone"]) != "null" || string(sent.Properties["pr"]) != `{"url":"https://example.com/pull/1"}` {
		t.Fatalf("body %s", raw)
	}

	status = http.StatusBadRequest
	reply = `{"error":{"code":"invalid_request","message":"property Bad-Key: invalid key"}}`
	_, err = c.SetProperties(context.Background(), "item-1", board.ItemProperties{UserID: "user-ada", Properties: props})
	var api *board.APIError
	if !errors.As(err, &api) || api.Status != http.StatusBadRequest || api.Code != "invalid_request" || api.Message != "property Bad-Key: invalid key" {
		t.Fatalf("%v", err)
	}
	status = http.StatusNotFound
	reply = `{"error":{"code":"not_found","message":"item not found"}}`
	_, err = c.SetProperties(context.Background(), "missing", board.ItemProperties{UserID: "user-ada", Properties: props})
	if !errors.As(err, &api) || api.Status != http.StatusNotFound || api.Code != "not_found" || api.Message != "item not found" {
		t.Fatalf("%v", err)
	}
}
