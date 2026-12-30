package artifactstore

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestOpenPlainPDFUsesTextAndUnreadable(t *testing.T) {
	id := "b81f0000-0000-4000-8000-0000000000cc"
	var sawRaw, sawText bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/artifacts/" + id + "/versions/1":
			_, _ = io.WriteString(w, `{"mediaType":"application/pdf"}`)
		case "/v1/artifacts/" + id + "/versions/1/text":
			sawText = true
			_, _ = io.WriteString(w, "Pan the map")
		case "/v1/artifacts/" + id + "/versions/1/raw":
			sawRaw = true
			_, _ = io.WriteString(w, "%PDF")
		case "/v1/artifacts/" + id + "/versions/2/text":
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = io.WriteString(w, `{"error":{"code":"unreadable","message":"pdf text cannot be read"}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	c := New(srv.URL, nil)
	media, err := c.Version(context.Background(), id, 1)
	if err != nil || media != "application/pdf" {
		t.Fatalf("%v %s", err, media)
	}
	body, err := c.OpenPlain(context.Background(), id, 1, media)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(body)
	body.Close()
	if string(got) != "Pan the map" || !sawText || sawRaw {
		t.Fatalf("%q text %v raw %v", got, sawText, sawRaw)
	}
	if _, err := c.OpenPlain(context.Background(), id, 2, "application/pdf"); !errors.Is(err, ErrUnreadable) {
		t.Fatalf("unreadable %v", err)
	}
}

func TestOpenPlainPDFUnavailable(t *testing.T) {
	id := "b81f0000-0000-4000-8000-0000000000cc"
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(down.Close)
	if _, err := New(down.URL, nil).OpenPlain(context.Background(), id, 1, "application/pdf"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("down %v", err)
	}
	if _, err := New("http://127.0.0.1:1", nil).OpenPlain(context.Background(), id, 1, "application/pdf"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("unreachable %v", err)
	}
}
