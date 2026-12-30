package board_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/pkg/inproc"                      // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/board" // pragma: allowlist secret
)

func TestSubmitArtifactClient(t *testing.T) {
	var method, path, raw string
	var status int
	var reply string
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method = r.Method
		path = r.URL.EscapedPath()
		buf, _ := io.ReadAll(r.Body)
		raw = string(buf)
		if r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("content-type %q", r.Header.Get("Content-Type"))
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, reply)
	})
	c := board.NewWithClient(inproc.BaseURL, inproc.Client(h))
	when := time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC)
	status = http.StatusCreated
	reply = `{
		"version":1,"stationId":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","type":"text","status":"current",
		"content":"# hello","note":"keep","createdBy":"Ada","createdAt":"2026-12-12T08:00:00Z",
		"inspections":[{"by":"Grace","userId":"user-grace","kind":"human","verdict":"findings",
			"findings":[{"text":"Tighten the limit","severity":"major"}],"summary":null,"at":"2026-12-12T08:00:00Z"}]
	}`
	typ := "text"
	note := "  keep  "
	got, err := c.SubmitArtifact(context.Background(), "item-1", board.NewArtifact{
		UserID: "user-ada", Content: "# hello", ContentSet: true, Type: &typ, Note: &note,
	})
	if err != nil {
		t.Fatal(err)
	}
	if method != http.MethodPost || path != "/v1/items/item-1/artifacts" {
		t.Fatalf("%s %s", method, path)
	}
	var sent map[string]any
	if err := json.Unmarshal([]byte(raw), &sent); err != nil {
		t.Fatal(err)
	}
	if sent["userId"] != "user-ada" || sent["content"] != "# hello" || sent["type"] != "text" || sent["note"] != "  keep  " {
		t.Fatalf("body %s", raw)
	}
	if got.Version != 1 || got.StationID != "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa" || got.Type != "text" || got.Status != "current" || got.Content != "# hello" || got.CreatedBy != "Ada" || !got.CreatedAt.Equal(when) {
		t.Fatalf("artifact %+v", got)
	}
	if got.Note == nil || *got.Note != "keep" || len(got.Inspections) != 1 {
		t.Fatalf("note %#v inspections %+v", got.Note, got.Inspections)
	}
	row := got.Inspections[0]
	if row.By != "Grace" || row.UserID != "user-grace" || row.Kind != "human" || row.Verdict != "findings" || row.Summary != nil || !row.At.Equal(when) {
		t.Fatalf("inspection %+v", row)
	}
	if len(row.Findings) != 1 || row.Findings[0].Text != "Tighten the limit" || row.Findings[0].Severity != "major" {
		t.Fatalf("findings %+v", row.Findings)
	}

	reply = `{"version":1,"stationId":"s","type":"text","status":"current","content":"# hello","note":null,"createdBy":"Ada","createdAt":"2026-12-12T08:00:00Z","inspections":null}`
	got, err = c.SubmitArtifact(context.Background(), "item-1", board.NewArtifact{UserID: "user-ada", Content: "# hello", ContentSet: true})
	if err != nil {
		t.Fatal(err)
	}
	sent = map[string]any{}
	if err := json.Unmarshal([]byte(raw), &sent); err != nil {
		t.Fatal(err)
	}
	_, hasType := sent["type"]
	_, hasNote := sent["note"]
	if hasType || hasNote || sent["content"] != "# hello" {
		t.Fatalf("optional body %s", raw)
	}
	if got.Note != nil || got.Inspections == nil || len(got.Inspections) != 0 {
		t.Fatalf("empty %+v", got)
	}

	status = http.StatusNotFound
	reply = `{"error":{"code":"not_found","message":"item not found"}}`
	_, err = c.SubmitArtifact(context.Background(), "a/b", board.NewArtifact{UserID: "user-ada", Content: "x", ContentSet: true})
	if path != "/v1/items/a%2Fb/artifacts" || !board.IsStatus(err, http.StatusNotFound) || !strings.Contains(err.Error(), "item not found") {
		t.Fatalf("path %s err %v", path, err)
	}
}

func TestSubmitArtifactClientErrors(t *testing.T) {
	var status int
	var reply string
	h := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, reply)
	})
	c := board.NewWithClient(inproc.BaseURL, inproc.Client(h))
	cases := []struct {
		status int
		body   string
		want   int
		msg    string
	}{
		{http.StatusBadRequest, `{"error":{"code":"invalid_request","message":"content is required"}}`, http.StatusBadRequest, "content is required"},
		{http.StatusBadRequest, `{"error":{"code":"invalid_request","message":"content must be at most 100000 characters"}}`, http.StatusBadRequest, "100000"},
		{http.StatusBadRequest, `{"error":{"code":"invalid_request","message":"type must be text"}}`, http.StatusBadRequest, "type must be text"},
		{http.StatusBadRequest, `{"error":{"code":"invalid_request","message":"unknown user"}}`, http.StatusBadRequest, "unknown user"},
		{http.StatusConflict, `{"error":{"code":"not_accepting_artifact","message":"item is not accepting an artifact"}}`, http.StatusConflict, "not_accepting_artifact"},
		{http.StatusConflict, `{"error":{"code":"other","message":"nope"}}`, http.StatusConflict, "other"},
		{http.StatusInternalServerError, `{"error":{"code":"internal","message":"board request failed"}}`, http.StatusInternalServerError, "board request failed"},
		{http.StatusBadGateway, `nope`, http.StatusBadGateway, "board request failed"},
	}
	for _, tc := range cases {
		status, reply = tc.status, tc.body
		_, err := c.SubmitArtifact(context.Background(), "item-1", board.NewArtifact{UserID: "user-ada", Content: "x", ContentSet: true})
		if !board.IsStatus(err, tc.want) || !strings.Contains(err.Error(), tc.msg) {
			t.Fatalf("status %d err %v", tc.status, err)
		}
	}
	status, reply = http.StatusCreated, `not-json`
	_, err := c.SubmitArtifact(context.Background(), "item-1", board.NewArtifact{UserID: "user-ada", Content: "x", ContentSet: true})
	if err == nil || board.IsStatus(err, http.StatusCreated) || !strings.Contains(err.Error(), "decode") {
		t.Fatal(err)
	}

	down := board.NewWithClient(inproc.BaseURL, &http.Client{Transport: errTrip{errors.New("connection refused")}})
	if _, err := down.SubmitArtifact(context.Background(), "item-1", board.NewArtifact{Content: "x", ContentSet: true}); err == nil || !strings.Contains(err.Error(), "connection refused") {
		t.Fatal(err)
	}
	slow := board.NewWithClient(inproc.BaseURL, &http.Client{Transport: errTrip{context.DeadlineExceeded}})
	if _, err := slow.SubmitArtifact(context.Background(), "item-1", board.NewArtifact{Content: "x", ContentSet: true}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}

type errTrip struct{ err error }

func (e errTrip) RoundTrip(*http.Request) (*http.Response, error) { return nil, e.err }
