package stations_test

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Izmno/assemble/pkg/inproc"                         // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/stations" // pragma: allowlist secret
)

func TestClientOverInProc(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/readyz":
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, "ok\n")
		case r.Method == http.MethodGet && r.URL.Path == "/v1/stations":
			_, _ = io.WriteString(w, `{"stations":[{"id":"s1","lineId":"l1","name":"Input","artifact":"entry","position":1,"createdAt":"2026-12-11T21:00:00Z"}]}`)
		case r.Method == http.MethodPost && r.URL.Path == "/v1/stations":
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"id":"s2","lineId":"l1","name":"Spec","artifact":"page","position":2,"createdAt":"2026-12-11T21:00:00Z"}`)
		default:
			http.NotFound(w, r)
		}
	})
	c := stations.NewWithClient(inproc.BaseURL, inproc.Client(h))
	if err := c.Ready(context.Background()); err != nil {
		t.Fatal(err)
	}
	rows, err := c.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Name != "Input" || rows[0].Position != 1 || rows[0].LineID != "l1" {
		t.Fatalf("rows %+v", rows)
	}
	created, err := c.Create(context.Background(), []byte(`{"name":"Spec","artifact":"page"}`))
	if err != nil {
		t.Fatal(err)
	}
	if created.ID != "s2" || created.Position != 2 || created.LineID != "l1" {
		t.Fatalf("created %+v", created)
	}
}

func TestClientListLineSendsQuery(t *testing.T) {
	var gotQuery string
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("lineId") == "missing" {
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":{"code":"not_found","message":"line not found"}}`)
			return
		}
		_, _ = io.WriteString(w, `{"stations":[{"id":"s1","lineId":"l2","name":"Build","artifact":"Build","position":1,"createdAt":"2026-12-11T21:00:00Z"}]}`)
	})
	c := stations.NewWithClient(inproc.BaseURL, inproc.Client(h))
	rows, err := c.ListLine(context.Background(), "l2")
	if err != nil {
		t.Fatal(err)
	}
	if gotQuery != "lineId=l2" || len(rows) != 1 || rows[0].LineID != "l2" {
		t.Fatalf("query %q rows %+v", gotQuery, rows)
	}
	if _, err := c.ListLine(context.Background(), "all"); err != nil || gotQuery != "lineId=all" {
		t.Fatalf("all %q %v", gotQuery, err)
	}
	if _, err := c.List(context.Background()); err != nil || gotQuery != "" {
		t.Fatalf("first %q %v", gotQuery, err)
	}
	if _, err := c.ListLine(context.Background(), "missing"); !stations.IsStatus(err, http.StatusNotFound) {
		t.Fatal(err)
	}
}

func TestClientUpdateAndDelete(t *testing.T) {
	var method, path, rawBody string
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.EscapedPath()
		rawBody = ""
		if r.Body != nil {
			body, _ := io.ReadAll(r.Body)
			rawBody = string(body)
		}
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/missing") {
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":{"code":"not_found","message":"station not found"}}`)
			return
		}
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, `{"id":"s1","name":"Spec","artifact":"page","position":2,"createdAt":"2026-12-11T21:00:00Z","wipLimit":3}`)
	})
	c := stations.NewWithClient(inproc.BaseURL, inproc.Client(h))
	updated, err := c.Update(context.Background(), "a/b c", "user-1", []byte(`{"name":"Spec"}`))
	if err != nil {
		t.Fatal(err)
	}
	if updated.ID != "s1" || updated.Name != "Spec" || updated.Position != 2 || method != http.MethodPatch || path != "/v1/stations/a%2Fb%20c" || rawBody != `{"name":"Spec"}` {
		t.Fatalf("update %s %s %q %+v", method, path, rawBody, updated)
	}
	if err := c.Delete(context.Background(), "a/b c"); err != nil {
		t.Fatal(err)
	}
	if method != http.MethodDelete || path != "/v1/stations/a%2Fb%20c" || rawBody != "" {
		t.Fatalf("delete %s %s %q", method, path, rawBody)
	}
	if _, err := c.Update(context.Background(), "missing", "user-1", []byte(`{}`)); !stations.IsStatus(err, http.StatusNotFound) || !strings.Contains(err.Error(), "station not found") {
		t.Fatal(err)
	}
}

func TestClientMapsNameTaken(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		_, _ = io.WriteString(w, `{"error":{"code":"name_taken","message":"a station with this name already exists"}}`)
	})
	c := stations.NewWithClient(inproc.BaseURL, inproc.Client(h))
	_, err := c.Create(context.Background(), []byte(`{}`))
	if !stations.IsStatus(err, http.StatusConflict) {
		t.Fatalf("err %v", err)
	}
	if err == nil || !strings.Contains(err.Error(), "name_taken") {
		t.Fatal(err)
	}
}

func TestConfigHistoryAndPutUser(t *testing.T) {
	var method, path, user string
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path, user = r.Method, r.URL.EscapedPath(), r.Header.Get("X-User-Id")
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/config/history"):
			_, _ = io.WriteString(w, `{"revisions":[]}`)
		case r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/config/history/"):
			_, _ = io.WriteString(w, `{"revision":2}`)
		default:
			_, _ = io.WriteString(w, `{"revision":3}`)
		}
	})
	c := stations.NewWithClient(inproc.BaseURL, inproc.Client(h))
	raw, err := c.History(context.Background(), "a/b")
	if err != nil || method != http.MethodGet || path != "/v1/stations/a%2Fb/config/history" || string(raw) != `{"revisions":[]}` {
		t.Fatalf("history %s %s %s %v", method, path, raw, err)
	}
	raw, err = c.ConfigAt(context.Background(), "a/b", 2)
	if err != nil || path != "/v1/stations/a%2Fb/config/history/2" || string(raw) != `{"revision":2}` {
		t.Fatalf("at %s %s %v", path, raw, err)
	}
	if _, err = c.PutConfig(context.Background(), "a/b", "user-1", []byte(`{}`)); err != nil || user != "user-1" || method != http.MethodPut || path != "/v1/stations/a%2Fb/config" {
		t.Fatalf("put %s %s user %q err %v", method, path, user, err)
	}
	user = "stale"
	if _, err = c.PutConfig(context.Background(), "a/b", "", []byte(`{}`)); err != nil || user != "" {
		t.Fatalf("empty user %q err %v", user, err)
	}
}

func TestClientDecodesAndForwardsWipLimit(t *testing.T) {
	const (
		withLimit = "8c2e1a7b-3d4f-4e5a-9b6c-7d8e9f0a1b2c"
		withNull  = "9d3f2b8c-4e50-4f6b-8c7d-8e9f0a1b2c3d"
		omitted   = "ae403c9d-5f61-407c-9d8e-9f0a1b2c3d4e"
	)
	var gotBody string
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/stations":
			_, _ = io.WriteString(w, `{"stations":[`+
				`{"id":"`+withLimit+`","name":"Review","artifact":"notes","position":1,"createdAt":"2026-12-11T21:00:00Z","wipLimit":3},`+
				`{"id":"`+withNull+`","name":"Spec","artifact":"page","position":2,"createdAt":"2026-12-11T21:00:00Z","wipLimit":null},`+
				`{"id":"`+omitted+`","name":"Input","artifact":"entry","position":3,"createdAt":"2026-12-11T21:00:00Z"}]}`)
		case r.Method == http.MethodPatch:
			body, _ := io.ReadAll(r.Body)
			gotBody = string(body)
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, `{"id":"`+withLimit+`","name":"Review","artifact":"notes","position":1,"createdAt":"2026-12-11T21:00:00Z","wipLimit":null}`)
		default:
			http.NotFound(w, r)
		}
	})
	c := stations.NewWithClient(inproc.BaseURL, inproc.Client(h))
	rows, err := c.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 || rows[0].ID != withLimit || rows[0].WipLimit == nil || *rows[0].WipLimit != 3 || rows[1].WipLimit != nil || rows[2].WipLimit != nil {
		t.Fatalf("rows %+v", rows)
	}
	updated, err := c.Update(context.Background(), withLimit, "user-1", []byte(`{"wipLimit":null}`))
	if err != nil {
		t.Fatal(err)
	}
	if gotBody != `{"wipLimit":null}` || updated.WipLimit != nil || updated.ID != withLimit {
		t.Fatalf("forward %q %+v", gotBody, updated)
	}
}

func TestClientDecodesWorkerAndForwardsUser(t *testing.T) {
	const (
		assigned = "8c2e1a7b-3d4f-4e5a-9b6c-7d8e9f0a1b2c"
		empty    = "9d3f2b8c-4e50-4f6b-8c7d-8e9f0a1b2c3d"
		workerID = "ae403c9d-5f61-407c-9d8e-9f0a1b2c3d4e"
	)
	var gotBody, user string
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user = r.Header.Get("X-User-Id")
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/stations":
			_, _ = io.WriteString(w, `{"stations":[`+
				`{"id":"`+assigned+`","name":"Review","artifact":"notes","position":1,"createdAt":"2026-12-11T21:00:00Z","wipLimit":null,"worker":{"id":"`+workerID+`","name":"Writer"}},`+
				`{"id":"`+empty+`","name":"Spec","artifact":"page","position":2,"createdAt":"2026-12-11T21:00:00Z","wipLimit":null,"worker":null}]}`)
		case r.Method == http.MethodPost && r.URL.Path == "/v1/stations":
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"id":"`+empty+`","name":"Spec","artifact":"page","position":2,"createdAt":"2026-12-11T21:00:00Z","wipLimit":null,"worker":null}`)
		case r.Method == http.MethodPatch:
			body, _ := io.ReadAll(r.Body)
			gotBody = string(body)
			_, _ = io.WriteString(w, `{"id":"`+assigned+`","name":"Review","artifact":"notes","position":1,"createdAt":"2026-12-11T21:00:00Z","wipLimit":null,"worker":{"id":"`+workerID+`","name":"Writer"}}`)
		default:
			http.NotFound(w, r)
		}
	})
	c := stations.NewWithClient(inproc.BaseURL, inproc.Client(h))
	rows, err := c.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].Worker == nil || rows[0].Worker.ID != workerID || rows[0].Worker.Name != "Writer" || rows[1].Worker != nil {
		t.Fatalf("rows %+v", rows)
	}
	created, err := c.Create(context.Background(), []byte(`{"name":"Spec","artifact":"page"}`))
	if err != nil || created.Worker != nil {
		t.Fatalf("create %+v %v", created, err)
	}
	updated, err := c.Update(context.Background(), assigned, "user-1", []byte(`{"workerId":"`+workerID+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	if gotBody != `{"workerId":"`+workerID+`"}` || user != "user-1" || updated.Worker == nil || updated.Worker.ID != workerID || updated.Worker.Name != "Writer" {
		t.Fatalf("update body %q user %q %+v", gotBody, user, updated)
	}
	user = "stale"
	if _, err = c.Update(context.Background(), assigned, "", []byte(`{}`)); err != nil || user != "" {
		t.Fatalf("empty user %q err %v", user, err)
	}
}
