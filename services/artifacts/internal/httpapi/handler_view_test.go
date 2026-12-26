package httpapi_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/Izmno/assemble/services/artifacts/internal/httpapi" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/artifacts/internal/render"  // pragma: allowlist secret
)

const renderedCSP = "sandbox; default-src 'none'; img-src data:; style-src 'unsafe-inline'; font-src data:; form-action 'none'; base-uri 'none'; frame-ancestors 'self'"

func TestARTVIEW01_RenderedPage(t *testing.T) {
	h, _, _ := newViewHandler(t, 67108864)
	id := storeMarkdown(t, h, "# Title\n\nHello **world**.\n\n| A | B |\n| --- | --- |\n| 1 | 2 |\n\n~~gone~~\n\n- [x] done\n")
	rec := do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/1/rendered", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Content-Type") != "text/html; charset=utf-8" {
		t.Fatalf("content-type %q", rec.Header().Get("Content-Type"))
	}
	body := rec.Body.String()
	if !strings.HasPrefix(body, "<!DOCTYPE html>") {
		t.Fatalf("doctype %q", body[:min(20, len(body))])
	}
	for _, want := range []string{"<style>", "<h1>", "<strong>world</strong>", "<table>", "<del>gone</del>"} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing %q in %s", want, body)
		}
	}
}

func TestARTVIEW02_SecurityHeaders(t *testing.T) {
	h, _, _ := newViewHandler(t, 67108864)
	id := storeMarkdown(t, h, "hello")
	for i := 0; i < 2; i++ {
		rec := do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/1/rendered", "", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("status %d %s", rec.Code, rec.Body.String())
		}
		assertRenderedHeaders(t, rec.Header())
	}
}

func TestARTVIEW03_RawHTMLStaysText(t *testing.T) {
	h, _, _ := newViewHandler(t, 67108864)
	id := storeMarkdown(t, h, "<script>x</script>\n\n<iframe src=\"https://example.com\"></iframe>\n\nsee <img> here\n")
	rec := do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/1/rendered", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if strings.Contains(body, "<script>") || strings.Contains(body, "<iframe") || strings.Contains(body, "<img>") {
		t.Fatalf("raw html became elements: %s", body)
	}
	if !strings.Contains(body, "&lt;script&gt;") || !strings.Contains(body, "&lt;iframe") || !strings.Contains(body, "&lt;img&gt;") {
		t.Fatalf("escaped html missing: %s", body)
	}
}

func TestARTVIEW04_Links(t *testing.T) {
	h, _, _ := newViewHandler(t, 67108864)
	id := storeMarkdown(t, h, "[ok](https://example.com) [mail](MAILTO:a@example.com) [js](javascript:alert(1)) [rel](/items) [anc](#anchor) [data](data:text/plain,hi)\n")
	rec := do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/1/rendered", "", "")
	body := rec.Body.String()
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d %s", rec.Code, body)
	}
	if !strings.Contains(body, `<a href="https://example.com">ok</a>`) {
		t.Fatalf("safe link missing: %s", body)
	}
	if !strings.Contains(body, `<a href="MAILTO:a@example.com">mail</a>`) {
		t.Fatalf("mailto missing: %s", body)
	}
	for _, bad := range []string{`href="javascript:`, `href="/items"`, `href="#anchor"`, `href="data:`} {
		if strings.Contains(body, bad) {
			t.Fatalf("unsafe href %s in %s", bad, body)
		}
	}
	for _, text := range []string{"js", "rel", "anc", "data"} {
		if !strings.Contains(body, text) {
			t.Fatalf("missing text %q in %s", text, body)
		}
	}
}

func TestARTVIEW05_ImagesAreNotLoaded(t *testing.T) {
	h, _, _ := newViewHandler(t, 67108864)
	id := storeMarkdown(t, h, "![pic](https://example.com/a.png) ![local](/a.png) ![](https://example.com/b.png)\n")
	rec := do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/1/rendered", "", "")
	body := rec.Body.String()
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d %s", rec.Code, body)
	}
	if strings.Contains(body, "<img") {
		t.Fatalf("img element: %s", body)
	}
	if !strings.Contains(body, `<a href="https://example.com/a.png">pic</a>`) {
		t.Fatalf("safe image link missing: %s", body)
	}
	if !strings.Contains(body, "local") || strings.Contains(body, `href="/a.png"`) {
		t.Fatalf("unsafe image: %s", body)
	}
	if !strings.Contains(body, `<a href="https://example.com/b.png">https://example.com/b.png</a>`) {
		t.Fatalf("image without description: %s", body)
	}
}

func TestARTVIEW06_PlainText(t *testing.T) {
	h, _, _ := newViewHandler(t, 67108864)
	src := "# Title\n\nHello **world**.\n\n- item\n\n1. one\n\n[docs](https://example.com)\n\n| A | B |\n| --- | --- |\n| 1 | 2 |\n"
	id := storeMarkdown(t, h, src)
	rec := do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/1/text", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Fatalf("content-type %q", rec.Header().Get("Content-Type"))
	}
	want := "Title\n\nHello world.\n\nitem\n\n1. one\n\ndocs (https://example.com)\n\nA\tB\n1\t2\n"
	if rec.Body.String() != want {
		t.Fatalf("text\n got %q\nwant %q", rec.Body.String(), want)
	}
}

func TestARTVIEW07_UnknownVersion(t *testing.T) {
	h, _, _ := newViewHandler(t, 67108864)
	id := storeMarkdown(t, h, "hello")
	for _, path := range []string{
		"/v1/artifacts/" + id + "/versions/2/rendered",
		"/v1/artifacts/" + id + "/versions/0/rendered",
		"/v1/artifacts/" + id + "/versions/4294967297/rendered",
		"/v1/artifacts/00000000-0000-4000-8000-000000000099/versions/1/rendered",
		"/v1/artifacts/not-a-uuid/versions/1/rendered",
		"/v1/artifacts/" + id + "/versions/2/text",
		"/v1/artifacts/" + id + "/versions/0/text",
		"/v1/artifacts/" + id + "/versions/4294967297/text",
		"/v1/artifacts/00000000-0000-4000-8000-000000000099/versions/1/text",
		"/v1/artifacts/not-a-uuid/versions/1/text",
	} {
		assertError(t, do(t, h, http.MethodGet, path, "", ""), http.StatusNotFound, "not_found")
	}
	assertError(t, do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/one/rendered", "", ""), http.StatusBadRequest, "invalid_request")
	assertError(t, do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/one/text", "", ""), http.StatusBadRequest, "invalid_request")
}

func TestARTVIEW08_StorageUnreachable(t *testing.T) {
	h, _, blob := newViewHandler(t, 67108864)
	id := storeMarkdown(t, h, "kept")
	blob.Fail(errors.New("connection refused"))
	assertError(t, do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/1/rendered", "", ""), http.StatusServiceUnavailable, "storage_unavailable")
	assertError(t, do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/1/text", "", ""), http.StatusServiceUnavailable, "storage_unavailable")
}

func TestARTVIEW09_RepeatedReadUsesKeptPage(t *testing.T) {
	h, _, blob := newViewHandler(t, 67108864)
	id := storeMarkdown(t, h, "# Cached\n")
	first := do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/1/rendered", "", "")
	if first.Code != http.StatusOK {
		t.Fatalf("first %d %s", first.Code, first.Body.String())
	}
	gets := blob.Gets()
	blob.Fail(errors.New("connection refused"))
	second := do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/1/rendered", "", "")
	if second.Code != http.StatusOK {
		t.Fatalf("second %d %s", second.Code, second.Body.String())
	}
	if first.Body.String() != second.Body.String() {
		t.Fatal("cached bytes changed")
	}
	assertRenderedHeaders(t, second.Header())
	if blob.Gets() != gets {
		t.Fatalf("storage reads %d -> %d", gets, blob.Gets())
	}
}

func TestARTVIEW10_PagesStayApart(t *testing.T) {
	h, _, _ := newViewHandler(t, 67108864)
	a := storeMarkdown(t, h, "alpha page")
	b := storeMarkdown(t, h, "beta page")
	ra := do(t, h, http.MethodGet, "/v1/artifacts/"+a+"/versions/1/rendered", "", "")
	rb := do(t, h, http.MethodGet, "/v1/artifacts/"+b+"/versions/1/rendered", "", "")
	if !strings.Contains(ra.Body.String(), "alpha page") || strings.Contains(ra.Body.String(), "beta page") {
		t.Fatalf("a %s", ra.Body.String())
	}
	if !strings.Contains(rb.Body.String(), "beta page") || strings.Contains(rb.Body.String(), "alpha page") {
		t.Fatalf("b %s", rb.Body.String())
	}
}

func TestARTVIEW11_MemoryLimitEvictsLRU(t *testing.T) {
	contentA := "page-a " + strings.Repeat("a", 40)
	contentB := "page-b " + strings.Repeat("b", 40)
	contentC := "page-c " + strings.Repeat("c", 40)
	pageA, err := render.Page([]byte(contentA))
	if err != nil {
		t.Fatal(err)
	}
	pageB, err := render.Page([]byte(contentB))
	if err != nil {
		t.Fatal(err)
	}
	pageC, err := render.Page([]byte(contentC))
	if err != nil {
		t.Fatal(err)
	}
	if len(pageA) != len(pageB) || len(pageA) != len(pageC) {
		t.Fatalf("page sizes %d %d %d", len(pageA), len(pageB), len(pageC))
	}
	h, _, blob := newViewHandler(t, int64(2*len(pageA)))
	a := storeMarkdown(t, h, contentA)
	b := storeMarkdown(t, h, contentB)
	c := storeMarkdown(t, h, contentC)
	for _, id := range []string{a, b, a, c} {
		if rec := do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/1/rendered", "", ""); rec.Code != http.StatusOK {
			t.Fatalf("%s %d", id, rec.Code)
		}
	}
	blob.Fail(errors.New("connection refused"))
	if rec := do(t, h, http.MethodGet, "/v1/artifacts/"+a+"/versions/1/rendered", "", ""); rec.Code != http.StatusOK {
		t.Fatalf("cached a %d %s", rec.Code, rec.Body.String())
	}
	if rec := do(t, h, http.MethodGet, "/v1/artifacts/"+c+"/versions/1/rendered", "", ""); rec.Code != http.StatusOK {
		t.Fatalf("cached c %d %s", rec.Code, rec.Body.String())
	}
	assertError(t, do(t, h, http.MethodGet, "/v1/artifacts/"+b+"/versions/1/rendered", "", ""), http.StatusServiceUnavailable, "storage_unavailable")
}

func TestARTVIEW12_ZeroLimitDoesNotKeep(t *testing.T) {
	h, _, blob := newViewHandler(t, 0)
	id := storeMarkdown(t, h, "no cache")
	first := do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/1/rendered", "", "")
	if first.Code != http.StatusOK {
		t.Fatalf("zero limit %d %s", first.Code, first.Body.String())
	}
	gets := blob.Gets()
	second := do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/1/rendered", "", "")
	if second.Code != http.StatusOK || second.Body.String() != first.Body.String() {
		t.Fatalf("second %d", second.Code)
	}
	if blob.Gets() <= gets {
		t.Fatal("zero limit kept the page")
	}
}

func TestARTVIEW12_OversizedPageIsNotKept(t *testing.T) {
	h, _, blob := newViewHandler(t, 32)
	id := storeMarkdown(t, h, "this rendered page is larger than thirty two bytes")
	first := do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/1/rendered", "", "")
	if first.Code != http.StatusOK {
		t.Fatalf("oversize %d %s", first.Code, first.Body.String())
	}
	if first.Body.Len() <= 32 {
		t.Fatalf("page too small %d", first.Body.Len())
	}
	gets := blob.Gets()
	second := do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/1/rendered", "", "")
	if second.Code != http.StatusOK {
		t.Fatalf("oversize second %d", second.Code)
	}
	if blob.Gets() <= gets {
		t.Fatal("oversized page was kept")
	}
}

func TestARTVIEW13_FailuresAreNotKept(t *testing.T) {
	h, _, blob := newViewHandler(t, 67108864)
	id := storeMarkdown(t, h, "retry me")
	blob.Fail(errors.New("connection refused"))
	assertError(t, do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/1/rendered", "", ""), http.StatusServiceUnavailable, "storage_unavailable")
	blob.Fail(nil)
	rec := do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/1/rendered", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("retry %d %s", rec.Code, rec.Body.String())
	}
}

func newViewHandler(t *testing.T, cacheBytes int64) (http.Handler, interface{}, *memBlob) {
	t.Helper()
	h, db, blob := newDocsHandler(t, httpapi.Limits{RenderCacheBytes: cacheBytes}, nil, nil)
	return h, db, blob
}

func storeMarkdown(t *testing.T, h http.Handler, content string) string {
	t.Helper()
	body, err := json.Marshal(map[string]string{"content": content})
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

func assertRenderedHeaders(t *testing.T, h http.Header) {
	t.Helper()
	if h.Get("Content-Type") != "text/html; charset=utf-8" {
		t.Fatalf("content-type %q", h.Get("Content-Type"))
	}
	if h.Get("Content-Security-Policy") != renderedCSP {
		t.Fatalf("csp %q", h.Get("Content-Security-Policy"))
	}
	if h.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("nosniff %q", h.Get("X-Content-Type-Options"))
	}
	if h.Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("referrer %q", h.Get("Referrer-Policy"))
	}
}

func (m *memBlob) Gets() int {
	return int(m.gets.Load())
}
