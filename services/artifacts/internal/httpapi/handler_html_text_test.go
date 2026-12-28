package httpapi_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/Izmno/assemble/services/artifacts/internal/httpapi" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/artifacts/internal/types"   // pragma: allowlist secret
)

func TestARTHTX01_HTMLBlockLayout(t *testing.T) {
	h, _, _ := newDocsHandler(t, httpapi.Limits{}, nil, nil)
	id := storeHTML(t, h, `<h1>Pan the map</h1><p>Drag with <b>one</b> finger.</p><ul><li>Phones</li><li>Tablets</li></ul>`)
	rec := do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/1/text", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Fatalf("content-type %q", rec.Header().Get("Content-Type"))
	}
	want := "Pan the map\n\nDrag with one finger.\n\nPhones\nTablets"
	if rec.Body.String() != want {
		t.Fatalf("text\n got %q\nwant %q", rec.Body.String(), want)
	}
}

func TestARTHTX01_OrderedListAndTable(t *testing.T) {
	h, _, _ := newDocsHandler(t, httpapi.Limits{}, nil, nil)
	id := storeHTML(t, h, `<ol><li>Save</li><li>Share</li></ol><table><tr><td>A</td><td>B</td></tr><tr><td>1</td><td>2</td></tr></table>`)
	rec := do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/1/text", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d %s", rec.Code, rec.Body.String())
	}
	want := "1. Save\n2. Share\n\nA\tB\n1\t2"
	if rec.Body.String() != want {
		t.Fatalf("text\n got %q\nwant %q", rec.Body.String(), want)
	}
}

func TestARTHTX02_OmitsNonVisible(t *testing.T) {
	h, _, _ := newDocsHandler(t, httpapi.Limits{}, nil, nil)
	id := storeHTML(t, h, `<head><title>Tab</title><style>p{display:none}</style></head><body><!-- note --><script>x()</script><p hidden>Secret</p><p>Shown</p></body>`)
	rec := do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/1/text", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d %s", rec.Code, rec.Body.String())
	}
	if rec.Body.String() != "Shown" {
		t.Fatalf("text %q", rec.Body.String())
	}
}

func TestARTHTX02_CSSHiddenRemains(t *testing.T) {
	h, _, _ := newDocsHandler(t, httpapi.Limits{}, nil, nil)
	id := storeHTML(t, h, `<p style="display:none">CSS hidden</p><p>Shown</p>`)
	rec := do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/1/text", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d %s", rec.Code, rec.Body.String())
	}
	want := "CSS hidden\n\nShown"
	if rec.Body.String() != want {
		t.Fatalf("text\n got %q\nwant %q", rec.Body.String(), want)
	}
}

func TestARTHTX03_AltAndLinks(t *testing.T) {
	h, _, _ := newDocsHandler(t, httpapi.Limits{}, nil, nil)
	id := storeHTML(t, h, `<p><img alt="Map icon"><a href="https://example.com">Docs</a></p>`)
	rec := do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/1/text", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, "Map icon") {
		t.Fatalf("alt missing: %q", body)
	}
	if !strings.Contains(body, "Docs (https://example.com)") {
		t.Fatalf("link missing: %q", body)
	}
}

func TestARTHTX04_EmptyAndMalformed(t *testing.T) {
	h, _, _ := newDocsHandler(t, httpapi.Limits{}, nil, nil)
	emptyID := storeHTML(t, h, `<style>a{}</style>`)
	empty := do(t, h, http.MethodGet, "/v1/artifacts/"+emptyID+"/versions/1/text", "", "")
	if empty.Code != http.StatusOK {
		t.Fatalf("empty status %d %s", empty.Code, empty.Body.String())
	}
	if empty.Header().Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Fatalf("empty content-type %q", empty.Header().Get("Content-Type"))
	}
	if empty.Body.Len() != 0 {
		t.Fatalf("empty body %q", empty.Body.String())
	}

	brokenID := storeHTML(t, h, `<p>First<b>second`)
	broken := do(t, h, http.MethodGet, "/v1/artifacts/"+brokenID+"/versions/1/text", "", "")
	if broken.Code != http.StatusOK {
		t.Fatalf("malformed status %d %s", broken.Code, broken.Body.String())
	}
	if broken.Body.String() != "Firstsecond" {
		t.Fatalf("malformed body %q", broken.Body.String())
	}
}

func TestARTHTX05_MarkdownAndHTMLViewsUnchanged(t *testing.T) {
	h, _, _ := newDocsHandler(t, httpapi.Limits{RenderCacheBytes: 67108864}, nil, nil)
	md := storeMarkdown(t, h, "# Title\n\nHello **world**.\n")
	mdText := do(t, h, http.MethodGet, "/v1/artifacts/"+md+"/versions/1/text", "", "")
	if mdText.Code != http.StatusOK || mdText.Header().Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Fatalf("markdown text %d %q", mdText.Code, mdText.Header().Get("Content-Type"))
	}
	if mdText.Body.String() != "Title\n\nHello world.\n" {
		t.Fatalf("markdown text %q", mdText.Body.String())
	}
	mdRaw := do(t, h, http.MethodGet, "/v1/artifacts/"+md+"/versions/1/raw", "", "")
	if mdRaw.Code != http.StatusOK || mdRaw.Body.String() != "# Title\n\nHello **world**.\n" {
		t.Fatalf("markdown raw %d %q", mdRaw.Code, mdRaw.Body.String())
	}
	mdRendered := do(t, h, http.MethodGet, "/v1/artifacts/"+md+"/versions/1/rendered", "", "")
	if mdRendered.Code != http.StatusOK || !strings.Contains(mdRendered.Body.String(), "<h1>") {
		t.Fatalf("markdown rendered %d %s", mdRendered.Code, mdRendered.Body.String())
	}

	htmlSrc := `<!DOCTYPE html><h1>Pan</h1>`
	htmlID := storeHTML(t, h, htmlSrc)
	raw := do(t, h, http.MethodGet, "/v1/artifacts/"+htmlID+"/versions/1/raw", "", "")
	if raw.Code != http.StatusOK || raw.Body.String() != htmlSrc {
		t.Fatalf("html raw %d %q", raw.Code, raw.Body.String())
	}
	rendered := do(t, h, http.MethodGet, "/v1/artifacts/"+htmlID+"/versions/1/rendered", "", "")
	if rendered.Code != http.StatusOK || rendered.Body.String() != htmlSrc {
		t.Fatalf("html rendered %d %q", rendered.Code, rendered.Body.String())
	}
	assertRenderedHeaders(t, rendered.Header())
}

func TestARTHTX05_PDFTextStillExtracted(t *testing.T) {
	h, _, _ := newDocsHandler(t, httpapi.Limits{RenderCacheBytes: 67108864}, nil, nil)
	id := storePDF(t, h, textPDF("Page one", "Page two"))
	rec := do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/1/text", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Fatalf("content-type %q", rec.Header().Get("Content-Type"))
	}
	if rec.Body.String() != "Page one\n\nPage two" {
		t.Fatalf("pdf text %q", rec.Body.String())
	}
}

func storeHTML(t *testing.T, h http.Handler, content string) string {
	t.Helper()
	body, err := json.Marshal(map[string]string{
		"typeId":  types.BuiltinHTMLID,
		"content": content,
	})
	if err != nil {
		t.Fatal(err)
	}
	created := postArtifact(t, h, "5b1e", string(body), http.StatusCreated)
	id, _ := created["id"].(string)
	if id == "" {
		t.Fatal("missing id")
	}
	return id
}
