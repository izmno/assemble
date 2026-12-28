package artifactstore

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestVersionAndOpenPlain(t *testing.T) {
	id := "9c2e0000-0000-4000-8000-0000000000aa"
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		switch r.URL.Path {
		case "/v1/artifacts/" + id + "/versions/1":
			_, _ = io.WriteString(w, `{"mediaType":"text/html"}`)
		case "/v1/artifacts/" + id + "/versions/1/text":
			_, _ = io.WriteString(w, "Pan the map")
		case "/v1/artifacts/" + id + "/versions/1/raw":
			_, _ = io.WriteString(w, "<p>Pan the map</p>")
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	c := New(srv.URL, nil)
	media, err := c.Version(context.Background(), id, 1)
	if err != nil || media != "text/html" {
		t.Fatalf("%v %s", err, media)
	}
	body, err := c.OpenPlain(context.Background(), id, 1, media)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(body)
	body.Close()
	if string(got) != "Pan the map" {
		t.Fatalf("%q paths %v", got, paths)
	}
	md, err := c.OpenPlain(context.Background(), id, 1, "text/markdown")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(md)
	md.Close()
	if string(raw) != "<p>Pan the map</p>" {
		t.Fatalf("markdown path %q", raw)
	}
}

func TestVersionMissingAndUnavailable(t *testing.T) {
	id := "9c2e0000-0000-4000-8000-0000000000aa"
	missing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(missing.Close)
	if _, err := New(missing.URL, nil).Version(context.Background(), id, 1); !errors.Is(err, ErrMissing) {
		t.Fatalf("missing %v", err)
	}
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(down.Close)
	if _, err := New(down.URL, nil).Version(context.Background(), id, 1); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("down %v", err)
	}
	if _, err := New("http://127.0.0.1:1", nil).Version(context.Background(), id, 1); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("unreachable %v", err)
	}
}

func TestOpenPlainStreamsPastRawCeiling(t *testing.T) {
	id := "9c2e0000-0000-4000-8000-0000000000aa"
	payload := strings.Repeat("z", (8<<20)+1024)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/raw") {
			_, _ = io.WriteString(w, payload)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	body, err := New(srv.URL, nil).OpenPlain(context.Background(), id, 1, "text/markdown")
	if err != nil {
		t.Fatal(err)
	}
	n, err := io.Copy(io.Discard, body)
	body.Close()
	if err != nil || n != int64(len(payload)) {
		t.Fatalf("%v %d", err, n)
	}
	if _, err := New(srv.URL, nil).Raw(context.Background(), id, 1); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("raw ceiling %v", err)
	}
}
