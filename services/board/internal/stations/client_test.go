package stations_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Izmno/assemble/services/board/internal/stations" // pragma: allowlist secret
)

func TestLineSortsAndRejects(t *testing.T) {
	var mode string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/stations" || r.Method != http.MethodGet {
			http.NotFound(w, r)
			return
		}
		switch mode {
		case "bad":
			_, _ = io.WriteString(w, `{`)
		case "status":
			w.WriteHeader(http.StatusBadGateway)
			_, _ = io.WriteString(w, `{"error":{"code":"internal","message":"down"}}`)
		default:
			_, _ = io.WriteString(w, `{"stations":[{"id":"b","position":2,"name":"Build"},{"id":"a","position":1},{"id":"c","position":2}]}`)
		}
	}))
	t.Cleanup(srv.Close)
	c := stations.New(srv.URL + "/")
	ids, err := c.Line(context.Background())
	if err != nil || len(ids) != 3 || ids[0] != "a" || ids[1] != "b" || ids[2] != "c" {
		t.Fatalf("%v %v", err, ids)
	}
	mode = "status"
	if _, err = stations.NewWithClient(srv.URL, nil).Line(context.Background()); err == nil || !strings.Contains(err.Error(), "502") {
		t.Fatal(err)
	}
	mode = "bad"
	if _, err = c.Line(context.Background()); err == nil || !strings.Contains(err.Error(), "decode") {
		t.Fatal(err)
	}
}
