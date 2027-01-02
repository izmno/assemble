package stations

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestNew(t *testing.T) {
	c := New("http://stations.example/stations/")
	if c.base != "http://stations.example/stations" || c.http == nil || c.http.Timeout != requestTimeout {
		t.Fatalf("base %s timeout %s", c.base, c.http.Timeout)
	}
	custom := &http.Client{Timeout: time.Second}
	c = NewWithClient("http://stations.example", custom)
	if c.http != custom {
		t.Fatal("custom client was replaced")
	}
	c = NewWithClient("http://stations.example", nil)
	if c.http.Timeout != requestTimeout {
		t.Fatal(c.http.Timeout)
	}
}

func TestListLines(t *testing.T) {
	var method, path string
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		method, path = r.Method, r.URL.EscapedPath()
		if r.Body != nil {
			buf, _ := io.ReadAll(r.Body)
			if len(buf) != 0 {
				t.Errorf("body %q", buf)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"lines":[{"id":"1b7eaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","name":"Main line","createdAt":"2026-12-13T12:00:00Z"},{"id":"90aaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","name":"Research","createdAt":"2026-12-14T12:00:00Z"}]}`)
	}))
	defer srv.Close()

	got, err := New(srv.URL + "/").ListLines(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if method != http.MethodGet || path != "/v1/lines" || hits != 1 {
		t.Fatalf("%s %s hits %d", method, path, hits)
	}
	if len(got) != 2 || got[0].Name != "Main line" || got[1].Name != "Research" || got[0].ID != "1b7eaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa" || got[0].CreatedAt != "2026-12-13T12:00:00Z" {
		t.Fatalf("%+v", got)
	}
}

func TestListLinesEmpty(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"lines":null}`)
	}))
	defer srv.Close()
	got, err := New(srv.URL).ListLines(context.Background())
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("%v %+v", err, got)
	}
}

func TestListLinesErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"error":{"code":"internal","message":"stations request failed"}}`)
	}))
	defer srv.Close()
	_, err := New(srv.URL).ListLines(context.Background())
	var api *APIError
	if !errors.As(err, &api) || api.Status != http.StatusInternalServerError || api.Message != "stations request failed" {
		t.Fatalf("%v", err)
	}

	_, err = New("http://127.0.0.1:1").ListLines(context.Background())
	if err == nil || strings.Contains(err.Error(), "http://127.0.0.1:1") {
		t.Fatalf("url leaked: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = New(srv.URL).ListLines(ctx)
	if err == nil {
		t.Fatal("canceled context succeeded")
	}
}
