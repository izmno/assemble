package httpsvc_test

import (
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/Izmno/groundwork/app"         // pragma: allowlist secret
	"github.com/Izmno/groundwork/app/apptest" // pragma: allowlist secret

	"github.com/Izmno/assemble/pkg/httpsvc" // pragma: allowlist secret
)

func TestServerServesUntilStop(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "ok\n")
	})

	srv := httpsvc.New("http", "127.0.0.1:0", mux)
	a := app.New(app.WithoutSignals(), app.WithStopTimeout(2*time.Second))
	a.Add(srv)
	stop := apptest.Start(t, a)

	if srv.Addr() == "" {
		t.Fatal("address not set after start")
	}
	resp, err := http.Get("http://" + srv.Addr() + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("status %d", resp.StatusCode)
	}
	if err := httpsvc.Probe(srv.Addr()); err != nil {
		t.Fatal(err)
	}
	stop()
}
