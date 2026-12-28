package artifacts_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Izmno/assemble/pkg/inproc"                          // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/artifacts" // pragma: allowlist secret
)

func TestClientListCreateGet(t *testing.T) {
	var gotUser string
	var gotBody []byte
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/types":
			_, _ = io.WriteString(w, `{"types":[{"id":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","name":"markdown","kind":"markdown","version":1,"mediaType":"text/markdown","maxBytes":null,"createdBy":null,"createdAt":"2026-12-08T12:00:00Z"},{"id":"bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb","name":"notes","kind":"markdown","version":1,"mediaType":"text/markdown","maxBytes":100,"createdBy":"user-ada","createdAt":"2026-12-08T12:00:00Z"}]}`)
		case r.Method == http.MethodPost && r.URL.Path == "/v1/types":
			gotUser = r.Header.Get("X-User-Id")
			gotBody, _ = io.ReadAll(r.Body)
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"id":"bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb","name":"notes","kind":"markdown","version":1,"mediaType":"text/markdown","maxBytes":100,"createdBy":"user-ada","createdAt":"2026-12-08T12:00:00Z"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/types/bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb":
			_, _ = io.WriteString(w, `{"id":"bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb","name":"notes","kind":"markdown","version":1,"mediaType":"text/markdown","maxBytes":100,"createdBy":"user-ada","createdAt":"2026-12-08T12:00:00Z"}`)
		default:
			http.NotFound(w, r)
		}
	})
	c := artifacts.NewWithClient(inproc.BaseURL, inproc.Client(h))
	rows, err := c.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].Name != "markdown" || rows[1].Name != "notes" {
		t.Fatalf("list %+v", rows)
	}
	created, err := c.Create(context.Background(), "user-ada", []byte(`{"name":"notes","kind":"markdown","maxBytes":100}`))
	if err != nil {
		t.Fatal(err)
	}
	if created.Name != "notes" || gotUser != "user-ada" {
		t.Fatalf("created %+v user %q", created, gotUser)
	}
	if string(gotBody) != `{"name":"notes","kind":"markdown","maxBytes":100}` {
		t.Fatalf("body %s", gotBody)
	}
	got, err := c.Get(context.Background(), "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != created.ID || got.CreatedBy == nil || *got.CreatedBy != "user-ada" {
		t.Fatalf("get %+v", got)
	}
}

func TestClientAddAndGetTypeVersion(t *testing.T) {
	var gotUser string
	var gotBody []byte
	var gotPath string
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/types/bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb/versions":
			gotUser = r.Header.Get("X-User-Id")
			gotBody, _ = io.ReadAll(r.Body)
			gotPath = r.URL.Path
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"id":"bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb","name":"notes","kind":"markdown","version":2,"mediaType":"text/markdown","maxBytes":50,"createdBy":"user-ada","createdAt":"2026-12-08T12:00:00Z"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/types/bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb/versions/1":
			gotPath = r.URL.Path
			_, _ = io.WriteString(w, `{"id":"bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb","name":"notes","kind":"markdown","version":1,"mediaType":"text/markdown","maxBytes":100,"createdBy":"user-ada","createdAt":"2026-12-08T12:00:00Z"}`)
		default:
			http.NotFound(w, r)
		}
	})
	c := artifacts.NewWithClient(inproc.BaseURL, inproc.Client(h))
	created, err := c.AddTypeVersion(context.Background(), "user-ada", "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb", []byte(`{"baseVersion":1,"maxBytes":50}`))
	if err != nil {
		t.Fatal(err)
	}
	if created.Version != 2 || gotUser != "user-ada" || string(gotBody) != `{"baseVersion":1,"maxBytes":50}` {
		t.Fatalf("created %+v user %q body %s", created, gotUser, gotBody)
	}
	if gotPath != "/v1/types/bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb/versions" {
		t.Fatalf("path %q", gotPath)
	}
	got, err := c.GetTypeVersion(context.Background(), "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb", 1)
	if err != nil {
		t.Fatal(err)
	}
	if got.Version != 1 || got.MaxBytes == nil || *got.MaxBytes != 100 {
		t.Fatalf("get %+v", got)
	}
}

func TestClientCreateGetRawArtifact(t *testing.T) {
	content := bytes.Repeat([]byte("a"), (1<<20)+50)
	var gotUser string
	var gotBody []byte
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/artifacts":
			gotUser = r.Header.Get("X-User-Id")
			gotBody, _ = io.ReadAll(r.Body)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"id":"dddddddd-dddd-4ddd-8ddd-dddddddddddd","version":1,"typeId":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","typeVersion":1,"mediaType":"text/markdown","sizeBytes":1048626,"sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","createdBy":"user-ada","createdAt":"2026-12-08T12:00:00Z"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/artifacts/dddddddd-dddd-4ddd-8ddd-dddddddddddd/versions/1":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"id":"dddddddd-dddd-4ddd-8ddd-dddddddddddd","version":1,"typeId":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","typeVersion":1,"mediaType":"text/markdown","sizeBytes":1048626,"sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","createdBy":"user-ada","createdAt":"2026-12-08T12:00:00Z"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/artifacts/dddddddd-dddd-4ddd-8ddd-dddddddddddd/versions/1/raw":
			w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
			_, _ = w.Write(content)
		default:
			http.NotFound(w, r)
		}
	})
	c := artifacts.NewWithClient(inproc.BaseURL, inproc.Client(h))
	created, err := c.CreateArtifact(context.Background(), "user-ada", []byte(`{"content":"hello"}`))
	if err != nil {
		t.Fatal(err)
	}
	if created.CreatedBy != "user-ada" || gotUser != "user-ada" || string(gotBody) != `{"content":"hello"}` {
		t.Fatalf("created %+v user %q body %s", created, gotUser, gotBody)
	}
	got, err := c.GetArtifactVersion(context.Background(), created.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != created.ID || got.SizeBytes != 1048626 {
		t.Fatalf("get %+v", got)
	}
	raw, err := c.GetArtifactVersionRaw(context.Background(), created.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) != len(content) {
		t.Fatalf("raw %d", len(raw))
	}
}

func TestClientAddGetListArtifactVersions(t *testing.T) {
	var gotUser string
	var gotBody []byte
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/artifacts/dddddddd-dddd-4ddd-8ddd-dddddddddddd/versions":
			gotUser = r.Header.Get("X-User-Id")
			gotBody, _ = io.ReadAll(r.Body)
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"id":"dddddddd-dddd-4ddd-8ddd-dddddddddddd","version":2,"typeId":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","typeVersion":1,"mediaType":"text/markdown","sizeBytes":5,"sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","createdBy":"user-ada","createdAt":"2026-12-08T12:00:00Z"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/artifacts/dddddddd-dddd-4ddd-8ddd-dddddddddddd":
			_, _ = io.WriteString(w, `{"id":"dddddddd-dddd-4ddd-8ddd-dddddddddddd","version":2,"typeId":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","typeVersion":1,"mediaType":"text/markdown","sizeBytes":5,"sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","createdBy":"user-ada","createdAt":"2026-12-08T12:00:00Z"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/artifacts/dddddddd-dddd-4ddd-8ddd-dddddddddddd/versions":
			_, _ = io.WriteString(w, `{"versions":[{"id":"dddddddd-dddd-4ddd-8ddd-dddddddddddd","version":2,"typeId":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","typeVersion":1,"mediaType":"text/markdown","sizeBytes":5,"sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","createdBy":"user-ada","createdAt":"2026-12-08T12:00:00Z"},{"id":"dddddddd-dddd-4ddd-8ddd-dddddddddddd","version":1,"typeId":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","typeVersion":1,"mediaType":"text/markdown","sizeBytes":5,"sha256":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","createdBy":"user-ada","createdAt":"2026-12-08T12:00:00Z"}]}`)
		default:
			http.NotFound(w, r)
		}
	})
	c := artifacts.NewWithClient(inproc.BaseURL, inproc.Client(h))
	created, err := c.AddArtifactVersion(context.Background(), "user-ada", "dddddddd-dddd-4ddd-8ddd-dddddddddddd", []byte(`{"content":"hello"}`))
	if err != nil {
		t.Fatal(err)
	}
	if created.Version != 2 || created.CreatedBy != "user-ada" || gotUser != "user-ada" || string(gotBody) != `{"content":"hello"}` {
		t.Fatalf("created %+v user %q body %s", created, gotUser, gotBody)
	}
	latest, err := c.GetArtifact(context.Background(), created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if latest.Version != 2 {
		t.Fatalf("latest %+v", latest)
	}
	rows, err := c.ListArtifactVersions(context.Background(), created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].Version != 2 || rows[1].Version != 1 {
		t.Fatalf("list %+v", rows)
	}
}

func TestClientRenderedAndText(t *testing.T) {
	page := []byte("<!DOCTYPE html><p>hello</p>")
	plain := []byte("hello\n")
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/artifacts/dddddddd-dddd-4ddd-8ddd-dddddddddddd/versions/1/rendered":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write(page)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/artifacts/dddddddd-dddd-4ddd-8ddd-dddddddddddd/versions/1/text":
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = w.Write(plain)
		default:
			http.NotFound(w, r)
		}
	})
	c := artifacts.NewWithClient(inproc.BaseURL, inproc.Client(h))
	gotPage, err := c.GetArtifactVersionRendered(context.Background(), "dddddddd-dddd-4ddd-8ddd-dddddddddddd", 1)
	if err != nil {
		t.Fatal(err)
	}
	if string(gotPage) != string(page) {
		t.Fatalf("rendered %q", gotPage)
	}
	gotText, err := c.GetArtifactVersionText(context.Background(), "dddddddd-dddd-4ddd-8ddd-dddddddddddd", 1)
	if err != nil {
		t.Fatal(err)
	}
	if string(gotText) != string(plain) {
		t.Fatalf("text %q", gotText)
	}
}

func TestClientDefaultTimeout(t *testing.T) {
	started := time.Now()
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		time.Sleep(11 * time.Second)
	}))
	t.Cleanup(srv.Close)
	c := artifacts.New(srv.URL)
	_, err := c.GetArtifactVersion(context.Background(), "dddddddd-dddd-4ddd-8ddd-dddddddddddd", 1)
	if err == nil {
		t.Fatal("expected timeout")
	}
	elapsed := time.Since(started)
	if elapsed < 9*time.Second || elapsed > 15*time.Second {
		t.Fatalf("timeout after %s", elapsed)
	}
}

func TestClientPassesErrorBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error": map[string]string{"code": "name_taken", "message": "a type with this name already exists"},
		})
	}))
	t.Cleanup(srv.Close)
	c := artifacts.New(srv.URL)
	_, err := c.Create(context.Background(), "user-ada", []byte(`{"name":"notes","kind":"markdown"}`))
	if !artifacts.IsStatus(err, http.StatusConflict) {
		t.Fatalf("err %v", err)
	}
}

func TestClientCreateAndAddPDF(t *testing.T) {
	body := []byte("%PDF-1.7\nhello")
	var gotUser, gotType, gotPath string
	var gotBody []byte
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUser = r.Header.Get("X-User-Id")
		gotType = r.Header.Get("Content-Type")
		gotPath = r.URL.Path
		gotBody, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		if r.URL.Path == "/v1/artifacts" {
			_, _ = io.WriteString(w, `{"id":"dddddddd-dddd-4ddd-8ddd-dddddddddddd","version":1,"typeId":"00000000-0000-4000-8000-000000000003","typeVersion":1,"mediaType":"application/pdf","sizeBytes":14,"sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","createdBy":"user-ada","createdAt":"2026-12-08T12:00:00Z"}`)
			return
		}
		_, _ = io.WriteString(w, `{"id":"dddddddd-dddd-4ddd-8ddd-dddddddddddd","version":2,"typeId":"00000000-0000-4000-8000-000000000003","typeVersion":1,"mediaType":"application/pdf","sizeBytes":14,"sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","createdBy":"user-ada","createdAt":"2026-12-08T12:00:00Z"}`)
	})
	c := artifacts.NewWithClient(inproc.BaseURL, inproc.Client(h))
	created, err := c.CreatePDFArtifact(context.Background(), "user-ada", body)
	if err != nil {
		t.Fatal(err)
	}
	if created.MediaType != "application/pdf" || created.CreatedBy != "user-ada" || gotUser != "user-ada" || gotType != "application/pdf" || gotPath != "/v1/artifacts" || string(gotBody) != string(body) {
		t.Fatalf("created %+v user %q type %q path %q body %q", created, gotUser, gotType, gotPath, gotBody)
	}
	next, err := c.AddPDFVersion(context.Background(), "user-ada", created.ID, body)
	if err != nil {
		t.Fatal(err)
	}
	if next.Version != 2 || gotType != "application/pdf" || gotPath != "/v1/artifacts/dddddddd-dddd-4ddd-8ddd-dddddddddddd/versions" || string(gotBody) != string(body) {
		t.Fatalf("next %+v type %q path %q", next, gotType, gotPath)
	}
}

func TestClientPDFPassesErrorBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Content-Type") != "application/pdf" {
			t.Errorf("content-type %q", r.Header.Get("Content-Type"))
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error": map[string]string{"code": "invalid_request", "message": "invalid request"},
		})
	}))
	t.Cleanup(srv.Close)
	c := artifacts.New(srv.URL)
	_, err := c.CreatePDFArtifact(context.Background(), "user-ada", []byte("not-a-pdf"))
	if !artifacts.IsStatus(err, http.StatusBadRequest) {
		t.Fatalf("err %v", err)
	}
}
