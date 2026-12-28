package httpapi_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Izmno/assemble/services/gateway/internal/artifacts" // pragma: allowlist secret
)

const (
	kindHTMLID = "9c2e9c2e-9c2e-49c2-8c2e-9c2e9c2e9c2e"
	kindPDFID  = "b81fb81f-b81f-481f-881f-b81fb81fb81f"
	kindMDID   = "dddddddd-dddd-4ddd-8ddd-dddddddddddd"
	kindHTML   = "<html><body><script>alert(1)</script><p>Notes</p></body></html>"
	kindPDF    = "%PDF-1.4 stored-pdf"
	kindMD     = "# Spec\n"
	kindText   = "Notes\n"
	kindPage   = "<!DOCTYPE html><html><body><h1>Notes</h1></body></html>"
)

func TestRawKindContentTypeAndNosniff(t *testing.T) {
	srv := kindGateway(t, kindArtifacts())

	html := docCall(t, srv, http.MethodGet, kindRawPath(kindHTMLID), "", "", "", "sess")
	assertRawKind(t, html, kindHTML, "text/plain; charset=utf-8", "inline", false)
	if html.Header.Get("Content-Type") == "text/html" || strings.HasPrefix(html.Header.Get("Content-Type"), "text/html") {
		t.Fatalf("html raw served as %q", html.Header.Get("Content-Type"))
	}

	pdf := docCall(t, srv, http.MethodGet, kindRawPath(kindPDFID), "", "", "", "sess")
	assertRawKind(t, pdf, kindPDF, "application/pdf", "inline", true)

	md := docCall(t, srv, http.MethodGet, kindRawPath(kindMDID), "", "", "", "sess")
	assertRawKind(t, md, kindMD, "text/markdown; charset=utf-8", "inline", false)
}

func TestRawDownloadFilenames(t *testing.T) {
	srv := kindGateway(t, kindArtifacts())

	cases := []struct {
		id, body, contentType, ext string
		pdf                        bool
	}{
		{kindMDID, kindMD, "text/markdown; charset=utf-8", "md", false},
		{kindHTMLID, kindHTML, "text/plain; charset=utf-8", "html", false},
		{kindPDFID, kindPDF, "application/pdf", "pdf", true},
	}
	for _, tc := range cases {
		path := kindRawPath(tc.id) + "?download=true"
		resp := docCall(t, srv, http.MethodGet, path, "", "", "", "sess")
		want := `attachment; filename="artifact-` + tc.id + `-v1.` + tc.ext + `"`
		assertRawKind(t, resp, tc.body, tc.contentType, want, tc.pdf)
	}

	for _, q := range []string{"", "?download=false"} {
		resp := docCall(t, srv, http.MethodGet, kindRawPath(kindPDFID)+q, "", "", "", "sess")
		assertRawKind(t, resp, kindPDF, "application/pdf", "inline", true)
	}
}

func TestRawDownloadRejectsInvalidValues(t *testing.T) {
	fake := kindArtifacts()
	srv := kindGateway(t, fake)
	for _, value := range []string{"yes", "1", "TRUE", "True", "falsey", ""} {
		resp := docCall(t, srv, http.MethodGet, kindRawPath(kindPDFID)+"?download="+value, "", "", "", "sess")
		assertStatusCode(t, resp, http.StatusBadRequest, "invalid_request")
	}
	if fake.hits.Load() != 0 {
		t.Fatalf("artifacts hits %d", fake.hits.Load())
	}

	unauth := docCall(t, srv, http.MethodGet, kindRawPath(kindPDFID)+"?download=yes", "", "", "", "")
	assertStatusCode(t, unauth, http.StatusUnauthorized, "unauthenticated")
}

func TestTextUnreadableAndRenderedUnsupportedKind(t *testing.T) {
	srv := kindGateway(t, kindArtifacts())

	text := docCall(t, srv, http.MethodGet, kindViewPath(kindPDFID, "text"), "", "", "", "sess")
	assertExactDocError(t, text, http.StatusUnprocessableEntity, "unreadable", "the text of this PDF cannot be read")

	rendered := docCall(t, srv, http.MethodGet, kindViewPath(kindPDFID, "rendered"), "", "", "", "sess")
	assertExactDocError(t, rendered, http.StatusBadRequest, "unsupported_kind", "unsupported kind")

	htmlText := docCall(t, srv, http.MethodGet, kindViewPath(kindHTMLID, "text"), "", "", "", "sess")
	assertViewBody(t, htmlText, http.StatusOK, kindText)
}

func TestOpenAPIDeclaresHTMLAndPDFKinds(t *testing.T) {
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("caller")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", "..", "..", ".."))
	yaml, err := os.ReadFile(filepath.Join(root, "api", "gateway.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(yaml)
	typeBlock := schemaBlock(t, text, "ArtifactType:")
	for _, want := range []string{"- markdown", "- html", "- pdf", "- text/markdown", "- text/html", "- application/pdf"} {
		if !strings.Contains(typeBlock, want) {
			t.Fatalf("ArtifactType missing %s\n%s", want, typeBlock)
		}
	}
	raw := pathBlock(t, text, "/api/artifacts/{artifactId}/versions/{version}/raw:")
	for _, want := range []string{
		"name: download",
		"type: boolean",
		"text/markdown; charset=utf-8",
		"text/plain; charset=utf-8",
		"application/pdf",
		"nosniff",
		"frame-ancestors 'self'",
	} {
		if !strings.Contains(raw, want) {
			t.Fatalf("raw path missing %s\n%s", want, raw)
		}
	}
	if strings.Contains(raw, "text/html; charset=utf-8") {
		t.Fatal("raw OpenAPI must not list text/html as a served Content-Type")
	}
	textPath := pathBlock(t, text, "/api/artifacts/{artifactId}/versions/{version}/text:")
	if !strings.Contains(textPath, `"422"`) {
		t.Fatalf("text path missing 422\n%s", textPath)
	}

	schema, err := os.ReadFile(filepath.Join(root, "web", "src", "lib", "api", "schema.d.ts"))
	if err != nil {
		t.Fatal(err)
	}
	got := string(schema)
	for _, want := range []string{`kind: "markdown" | "html" | "pdf"`, `"text/html"`, `"application/pdf"`} {
		if !strings.Contains(got, want) {
			t.Fatalf("generated schema missing %s", want)
		}
	}
}

func TestPreservedMarkdownRawRenderedAndAuth(t *testing.T) {
	srv := kindGateway(t, kindArtifacts())

	unauth := docCall(t, srv, http.MethodGet, kindRawPath(kindPDFID), "", "", "", "")
	assertStatusCode(t, unauth, http.StatusUnauthorized, "unauthenticated")

	key := docCall(t, srv, http.MethodGet, kindRawPath(kindMDID), "", bearer(apiKeySecret), "", "")
	assertRawKind(t, key, kindMD, "text/markdown; charset=utf-8", "inline", false)

	rendered := docCall(t, srv, http.MethodGet, kindViewPath(kindHTMLID, "rendered"), "", "", "", "sess")
	defer rendered.Body.Close()
	if rendered.StatusCode != http.StatusOK {
		t.Fatalf("rendered status %d", rendered.StatusCode)
	}
	assertRenderedHeaders(t, rendered.Header)
	body, _ := io.ReadAll(rendered.Body)
	if string(body) != kindPage {
		t.Fatalf("rendered body %q", body)
	}
}

type kindFake struct {
	hits atomic.Int64
}

func kindArtifacts() *kindFake {
	return &kindFake{}
}

func (f *kindFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.hits.Add(1)
	if r.Method != http.MethodGet || !strings.HasPrefix(r.URL.Path, "/v1/artifacts/") {
		http.NotFound(w, r)
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, "/v1/artifacts/")
	id, tail, ok := strings.Cut(rest, "/versions/")
	if !ok {
		http.NotFound(w, r)
		return
	}
	kind, body, contentType := "", "", ""
	switch id {
	case kindMDID:
		kind, body, contentType = "markdown", kindMD, "text/markdown; charset=utf-8"
	case kindHTMLID:
		kind, body, contentType = "html", kindHTML, "text/html; charset=utf-8"
	case kindPDFID:
		kind, body, contentType = "pdf", kindPDF, "application/pdf"
	default:
		writeJSON(w, http.StatusNotFound, map[string]any{"error": map[string]string{"code": "not_found", "message": "not found"}})
		return
	}
	version, view, _ := strings.Cut(tail, "/")
	if version != "1" {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": map[string]string{"code": "not_found", "message": "not found"}})
		return
	}
	switch view {
	case "raw":
		w.Header().Set("Content-Type", contentType)
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, body)
	case "rendered":
		if kind == "pdf" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": map[string]string{"code": "unsupported_kind", "message": "unsupported kind"}})
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, kindPage)
	case "text":
		if kind == "pdf" {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": map[string]string{"code": "unreadable", "message": "the text of this PDF cannot be read"}})
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, kindText)
	default:
		http.NotFound(w, r)
	}
}

func kindGateway(t *testing.T, fake *kindFake) *httptest.Server {
	t.Helper()
	up := httptest.NewServer(fake)
	t.Cleanup(up.Close)
	return docGatewayClient(t, artifacts.New(up.URL), defaultDocLimit, nil)
}

func kindRawPath(id string) string {
	return "/api/artifacts/" + id + "/versions/1/raw"
}

func kindViewPath(id, view string) string {
	return "/api/artifacts/" + id + "/versions/1/" + view
}

func assertRawKind(t *testing.T, resp *http.Response, body, contentType, disposition string, pdf bool) {
	t.Helper()
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d body %s", resp.StatusCode, raw)
	}
	if string(raw) != body {
		t.Fatalf("body %q want %q", raw, body)
	}
	if resp.Header.Get("Content-Type") != contentType {
		t.Fatalf("content-type %q want %q", resp.Header.Get("Content-Type"), contentType)
	}
	if resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("nosniff %q", resp.Header.Get("X-Content-Type-Options"))
	}
	if resp.Header.Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("referrer %q", resp.Header.Get("Referrer-Policy"))
	}
	if resp.Header.Get("Content-Disposition") != disposition {
		t.Fatalf("disposition %q want %q", resp.Header.Get("Content-Disposition"), disposition)
	}
	csp := resp.Header.Get("Content-Security-Policy")
	if pdf {
		if csp != "frame-ancestors 'self'" {
			t.Fatalf("csp %q", csp)
		}
		return
	}
	if csp != "" {
		t.Fatalf("unexpected csp %q", csp)
	}
}

func pathBlock(t *testing.T, text, heading string) string {
	t.Helper()
	start := strings.Index(text, heading)
	if start < 0 {
		t.Fatalf("missing %s", heading)
	}
	rest := text[start+len(heading):]
	next := strings.Index(rest, "\n  /")
	if next < 0 {
		return rest
	}
	return rest[:next]
}
