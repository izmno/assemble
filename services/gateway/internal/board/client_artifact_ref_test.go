package board_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Izmno/assemble/pkg/inproc"                      // pragma: allowlist secret
	"github.com/Izmno/assemble/services/gateway/internal/board" // pragma: allowlist secret
)

func TestSubmitArtifactClientByReference(t *testing.T) {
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
	status = http.StatusCreated
	reply = `{
		"version":3,"stationId":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","type":"text","status":"current",
		"content":"Pan the map","note":"Layout as printed.","createdBy":"Ada","createdAt":"2026-12-12T08:00:00Z",
		"inspections":[]
	}`
	id := "9c2e0000-0000-4000-8000-0000000000aa"
	version := 1
	note := "Layout as printed."
	got, err := c.SubmitArtifact(context.Background(), "c1d2", board.NewArtifact{
		UserID: "user-ada", ArtifactID: &id, ArtifactVersion: &version, Note: &note,
	})
	if err != nil {
		t.Fatal(err)
	}
	if method != http.MethodPost || path != "/v1/items/c1d2/artifacts" {
		t.Fatalf("%s %s", method, path)
	}
	var sent map[string]any
	if err := json.Unmarshal([]byte(raw), &sent); err != nil {
		t.Fatal(err)
	}
	_, hasContent := sent["content"]
	if hasContent || sent["userId"] != "user-ada" || sent["artifactId"] != id || sent["artifactVersion"] != float64(1) || sent["note"] != note {
		t.Fatalf("body %s", raw)
	}
	if got.Version != 3 || got.Content != "Pan the map" || got.Note == nil || *got.Note != note {
		t.Fatalf("artifact %+v", got)
	}

	status = http.StatusBadRequest
	reply = `{"error":{"code":"invalid_request","message":"submit either content or artifactId with artifactVersion"}}`
	content := "hi"
	_, err = c.SubmitArtifact(context.Background(), "c1d2", board.NewArtifact{
		UserID: "user-ada", Content: content, ContentSet: true, ArtifactID: &id, ArtifactVersion: &version,
	})
	if err := json.Unmarshal([]byte(raw), &sent); err != nil {
		t.Fatal(err)
	}
	if sent["content"] != "hi" || sent["artifactId"] != id || !board.IsStatus(err, http.StatusBadRequest) || !strings.Contains(err.Error(), "submit either content") {
		t.Fatalf("both %s err %v", raw, err)
	}

	status = http.StatusServiceUnavailable
	reply = `{"error":{"code":"storage_unavailable","message":"artifact storage is unavailable"}}`
	_, err = c.SubmitArtifact(context.Background(), "c1d2", board.NewArtifact{
		UserID: "user-ada", ArtifactID: &id, ArtifactVersion: &version,
	})
	if !board.IsStatus(err, http.StatusServiceUnavailable) || !strings.Contains(err.Error(), "storage_unavailable") {
		t.Fatalf("storage %v", err)
	}

	status = http.StatusConflict
	reply = `{"error":{"code":"already_claimed","message":"item is claimed by someone else"}}`
	_, err = c.SubmitArtifact(context.Background(), "c1d2", board.NewArtifact{
		UserID: "user-ada", ArtifactID: &id, ArtifactVersion: &version,
	})
	if !board.IsStatus(err, http.StatusConflict) || !strings.Contains(err.Error(), "already_claimed") {
		t.Fatalf("claimed %v", err)
	}
}

func TestListArtifactsClientStoredDocument(t *testing.T) {
	reply := `{"artifacts":[
		{"version":3,"stationId":"s","type":"text","status":"current","note":null,"createdBy":"Ada","createdAt":"2026-12-12T08:00:00Z","agent":null,"artifactId":"9c2e0000-0000-4000-8000-0000000000aa","artifactVersion":1,"mediaType":"text/html"},
		{"version":2,"stationId":"s","type":"text","status":"superseded","note":null,"createdBy":"Ada","createdAt":"2026-12-12T08:00:00Z","agent":null,"artifactId":null,"artifactVersion":null,"mediaType":null}
	]}`
	h := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, reply)
	})
	c := board.NewWithClient(inproc.BaseURL, inproc.Client(h))
	list, err := c.ListArtifacts(context.Background(), "c1d2")
	if err != nil || len(list) != 2 {
		t.Fatalf("list %v %+v", err, list)
	}
	if list[0].ArtifactID == nil || *list[0].ArtifactID != "9c2e0000-0000-4000-8000-0000000000aa" || list[0].ArtifactVersion == nil || *list[0].ArtifactVersion != 1 || list[0].MediaType == nil || *list[0].MediaType != "text/html" {
		t.Fatalf("stored %+v", list[0])
	}
	if list[1].ArtifactID != nil || list[1].ArtifactVersion != nil || list[1].MediaType != nil {
		t.Fatalf("legacy %+v", list[1])
	}
}
