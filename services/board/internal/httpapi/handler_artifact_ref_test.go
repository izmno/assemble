package httpapi_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/Izmno/assemble/services/board/internal/artifacts"     // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/artifactstore" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/httpapi"       // pragma: allowlist secret
)

func TestSubmitStoredHTMLByReferenceHTTP(t *testing.T) {
	mem := newArtMem()
	mem.names[artUser] = "Ada"
	mem.add(artItem, &artStation, "in_progress")
	docs := &stubDocs{}
	htmlID := "9c2e0000-0000-4000-8000-0000000000aa"
	docs.putDoc(htmlID, 1, "text/html", "<p>Pan the map</p><p>Drag with one finger.</p>", "Pan the map\n\nDrag with one finger.")
	svc := artifacts.New(mem, mem)
	svc.SetDocs(docs)
	h := httpapi.Router(httpapi.New(nil, nil, svc, nil, nil, nil, nil))

	status, raw := postArt(t, h, artItem, `{"userId":"user-ada","artifactId":"`+htmlID+`","artifactVersion":1,"note":"Layout as printed."}`)
	if status != http.StatusCreated {
		t.Fatalf("%d %s", status, raw)
	}
	var got struct {
		ArtifactID      string  `json:"artifactId"`
		ArtifactVersion int     `json:"artifactVersion"`
		MediaType       string  `json:"mediaType"`
		Note            *string `json:"note"`
		Content         string  `json:"content"`
	}
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatal(err)
	}
	if got.ArtifactID != htmlID || got.ArtifactVersion != 1 || got.MediaType != "text/html" || got.Note == nil || *got.Note != "Layout as printed." || got.Content != "Pan the map\n\nDrag with one finger." {
		t.Fatalf("%+v %s", got, raw)
	}
	if docs.calls != 0 {
		t.Fatalf("stored a new document %d", docs.calls)
	}
	one := getArt(t, h, "/v1/items/"+artItem+"/artifacts/1?stationId="+artStation)
	var read struct {
		Content string `json:"content"`
	}
	if one.Code != http.StatusOK || json.Unmarshal(one.Body.Bytes(), &read) != nil || read.Content != got.Content || strings.Contains(one.Body.String(), "<p>") {
		t.Fatalf("get %d %s", one.Code, one.Body.String())
	}
}

func TestSubmitReferenceValidationHTTP(t *testing.T) {
	mem := newArtMem()
	mem.names[artUser] = "Ada"
	mem.add(artItem, &artStation, "in_progress")
	docs := &stubDocs{}
	htmlID := "9c2e0000-0000-4000-8000-0000000000aa"
	pdfID := "b81f0000-0000-4000-8000-0000000000cc"
	docs.putDoc(htmlID, 1, "text/html", "<p>x</p>", "x")
	docs.putDoc(pdfID, 1, "application/pdf", "%PDF", "")
	svc := artifacts.New(mem, mem)
	svc.SetDocs(docs)
	h := httpapi.Router(httpapi.New(nil, nil, svc, nil, nil, nil, nil))

	cases := []string{
		`{"userId":"user-ada","content":"hi","artifactId":"` + htmlID + `","artifactVersion":1}`,
		`{"userId":"user-ada"}`,
		`{"userId":"user-ada","artifactId":"` + htmlID + `"}`,
		`{"userId":"user-ada","artifactVersion":1}`,
		`{"userId":"user-ada","artifactId":"` + htmlID + `","artifactVersion":0}`,
		`{"userId":"user-ada","artifactId":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","artifactVersion":1}`,
		`{"userId":"user-ada","artifactId":"` + htmlID + `","artifactVersion":9}`,
		`{"userId":"user-ada","artifactId":"` + pdfID + `","artifactVersion":9}`,
	}
	for _, body := range cases {
		status, raw := postArt(t, h, artItem, body)
		if status != http.StatusBadRequest || !strings.Contains(raw, `"invalid_request"`) || len(mem.rows) != 0 {
			t.Fatalf("%s -> %d %s rows %d", body, status, raw, len(mem.rows))
		}
	}

	docs.down = true
	status, raw := postArt(t, h, artItem, `{"userId":"user-ada","artifactId":"`+htmlID+`","artifactVersion":1}`)
	item := mem.items[artItem]
	if status != http.StatusServiceUnavailable || !strings.Contains(raw, `"storage_unavailable"`) || len(mem.rows) != 0 || item.Status != "in_progress" {
		t.Fatalf("down %d %s rows %d status %s", status, raw, len(mem.rows), item.Status)
	}
}

func TestSubmitReferenceShortenReuseAndPinHTTP(t *testing.T) {
	mem := newArtMem()
	mem.names[artUser] = "Ada"
	mem.add(artItem, &artStation, "in_progress")
	other := "22222222-2222-4222-8222-222222222222"
	mem.add(other, &artStation, "in_progress")
	docs := &stubDocs{}
	htmlID := "9c2e0000-0000-4000-8000-0000000000aa"
	docs.putDoc(htmlID, 1, "text/html", strings.Repeat("<p>word</p>", 20), strings.Repeat("a", 150000))
	svc := artifacts.New(mem, mem)
	svc.SetDocs(docs)
	h := httpapi.Router(httpapi.New(nil, nil, svc, nil, nil, nil, nil))

	status, raw := postArt(t, h, artItem, `{"userId":"user-ada","artifactId":"`+htmlID+`","artifactVersion":1}`)
	var got struct {
		Content         string `json:"content"`
		ArtifactVersion int    `json:"artifactVersion"`
	}
	if status != http.StatusCreated || json.Unmarshal([]byte(raw), &got) != nil || utf8.RuneCountInString(got.Content) > 100000 || !strings.HasSuffix(got.Content, "[Shortened to 100,000 characters.]") {
		t.Fatalf("%d %s", status, raw)
	}
	docs.putDoc(htmlID, 2, "text/html", "<p>later</p>", "later")
	list := getArt(t, h, "/v1/items/"+artItem+"/artifacts")
	listed := decodeSummaries(t, list.Body.Bytes())
	if list.Code != http.StatusOK || len(listed) != 1 || listed[0].ArtifactVersion == nil || *listed[0].ArtifactVersion != 1 {
		t.Fatalf("pin %d %+v", list.Code, listed)
	}
	status, raw = postArt(t, h, other, `{"userId":"user-ada","artifactId":"`+htmlID+`","artifactVersion":1}`)
	if status != http.StatusCreated || !strings.Contains(raw, `"artifactVersion":1`) {
		t.Fatalf("reuse %d %s", status, raw)
	}
}

func TestSubmitLargeHTMLByReferenceUsesTextNotRawCeiling(t *testing.T) {
	htmlID := "9c2e0000-0000-4000-8000-0000000000aa"
	plain := strings.Repeat("b", 150000)
	rawHTML := strings.Repeat("x", 9<<20)
	var sawRaw, sawText bool
	store := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/artifacts/"+htmlID+"/versions/1":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"id":"`+htmlID+`","version":1,"mediaType":"text/html","sizeBytes":9437184}`)
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/text"):
			sawText = true
			w.Header().Set("Content-Type", "text/plain")
			_, _ = io.WriteString(w, plain)
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/raw"):
			sawRaw = true
			w.Header().Set("Content-Type", "text/html")
			_, _ = io.WriteString(w, rawHTML)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(store.Close)

	mem := newArtMem()
	mem.names[artUser] = "Ada"
	mem.add(artItem, &artStation, "in_progress")
	svc := artifacts.New(mem, mem)
	svc.SetDocs(artifactstore.New(store.URL, nil))
	h := httpapi.Router(httpapi.New(nil, nil, svc, nil, nil, nil, nil))
	status, raw := postArt(t, h, artItem, fmt.Sprintf(`{"userId":"user-ada","artifactId":"%s","artifactVersion":1}`, htmlID))
	var got struct {
		Content   string `json:"content"`
		MediaType string `json:"mediaType"`
	}
	if status != http.StatusCreated || json.Unmarshal([]byte(raw), &got) != nil || got.MediaType != "text/html" || utf8.RuneCountInString(got.Content) > 100000 || !strings.HasSuffix(got.Content, "[Shortened to 100,000 characters.]") || !sawText || sawRaw {
		t.Fatalf("%d text %v raw %v %s", status, sawText, sawRaw, raw)
	}
	one := getArt(t, h, "/v1/items/"+artItem+"/artifacts/1?stationId="+artStation)
	var read struct {
		Content string `json:"content"`
	}
	if one.Code != http.StatusOK || json.Unmarshal(one.Body.Bytes(), &read) != nil || read.Content != got.Content || sawRaw {
		t.Fatalf("get %d raw %v %s", one.Code, sawRaw, one.Body.String())
	}
}

func TestInlineSubmitHTTPUnchanged(t *testing.T) {
	mem := newArtMem()
	mem.names[artUser] = "Ada"
	mem.add(artItem, &artStation, "in_progress")
	svc := artifacts.New(mem, mem)
	svc.SetDocs(&stubDocs{})
	h := httpapi.Router(httpapi.New(nil, nil, svc, nil, nil, nil, nil))
	status, raw := postArt(t, h, artItem, `{"userId":"user-ada","content":"# Hello"}`)
	if status != http.StatusCreated || !strings.Contains(raw, `"content":"# Hello"`) || !strings.Contains(raw, `"mediaType":"text/markdown"`) {
		t.Fatalf("%d %s", status, raw)
	}
	one := getArt(t, h, "/v1/items/"+artItem+"/artifacts/1?stationId="+artStation)
	if one.Code != http.StatusOK || !strings.Contains(one.Body.String(), `"content":"# Hello"`) {
		t.Fatalf("get %d %s", one.Code, one.Body.String())
	}
	status, raw = postArt(t, h, artItem, `{"userId":"user-ada","content":"`+strings.Repeat("a", 100001)+`"}`)
	if status != http.StatusBadRequest || !strings.Contains(raw, "content must be at most 100000 characters") {
		t.Fatalf("limit %d %s", status, raw)
	}
}
