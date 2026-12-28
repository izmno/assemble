package httpapi_test

import (
	"bytes"
	"compress/zlib"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/artifacts/internal/httpapi" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/artifacts/internal/pdftext" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/artifacts/internal/types"   // pragma: allowlist secret
)

func TestARTPTX01_PagesInOrder(t *testing.T) {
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
		t.Fatalf("text %q", rec.Body.String())
	}
}

func TestARTPTX01_OperatorOrder(t *testing.T) {
	h, _, _ := newDocsHandler(t, httpapi.Limits{RenderCacheBytes: 67108864}, nil, nil)
	id := storePDF(t, h, contentPDF([]string{"BT /F1 12 Tf 72 720 Td (Hello) Tj (World) Tj ET\n"}))
	rec := do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/1/text", "", "")
	if rec.Code != http.StatusOK || rec.Body.String() != "HelloWorld" {
		t.Fatalf("status %d text %q", rec.Code, rec.Body.String())
	}
}

func TestARTPTX02_ImageOnlyEmptyText(t *testing.T) {
	h, _, _ := newDocsHandler(t, httpapi.Limits{RenderCacheBytes: 67108864}, nil, nil)
	id := storePDF(t, h, imagePDF())
	rec := do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/1/text", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Fatalf("content-type %q", rec.Header().Get("Content-Type"))
	}
	if rec.Body.Len() != 0 {
		t.Fatalf("body %q", rec.Body.String())
	}
}

func TestARTPTX03_PasswordDamagedTimeoutUnpacked(t *testing.T) {
	password := passwordPDF()
	cases := []struct {
		name   string
		body   []byte
		limits httpapi.Limits
	}{
		{"password", password, httpapi.Limits{RenderCacheBytes: 67108864}},
		{"damaged", []byte("%PDF-1.7\n%\xe2\xe3\xcf\xd3\nbinary"), httpapi.Limits{RenderCacheBytes: 67108864}},
		{"timeout", textPDF("slow"), httpapi.Limits{RenderCacheBytes: 67108864, PDFTextTimeout: 10 * time.Millisecond}},
		{"unpacked", flatePDF(strings.Repeat("A", 4096)), httpapi.Limits{RenderCacheBytes: 67108864, PDFMaxUnpackedBytes: 1024}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.name == "timeout" {
				restore := pdftext.HoldExtractForTest(50 * time.Millisecond)
				t.Cleanup(restore)
			}
			h, _, _ := newDocsHandler(t, tc.limits, nil, nil)
			id := storePDF(t, h, tc.body)
			assertUnreadable(t, do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/1/text", "", ""))
			raw := do(t, h, http.MethodGet, "/v1/artifacts/"+id+"/versions/1/raw", "", "")
			if raw.Code != http.StatusOK || !bytes.Equal(raw.Body.Bytes(), tc.body) {
				t.Fatalf("raw %d", raw.Code)
			}
			md := storeMarkdown(t, h, "still up")
			text := do(t, h, http.MethodGet, "/v1/artifacts/"+md+"/versions/1/text", "", "")
			if text.Code != http.StatusOK || text.Body.String() != "still up\n" {
				t.Fatalf("other document %d %q", text.Code, text.Body.String())
			}
		})
	}
}

func TestARTPTX03_ConcurrentReadsStayUp(t *testing.T) {
	h, _, _ := newDocsHandler(t, httpapi.Limits{RenderCacheBytes: 67108864}, nil, nil)
	bad := storePDF(t, h, []byte("%PDF-1.7\n%\xe2\xe3\xcf\xd3\nbinary"))
	good := storeMarkdown(t, h, "concurrent")
	var wg sync.WaitGroup
	errCh := make(chan string, 8)
	for i := 0; i < 4; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/artifacts/"+bad+"/versions/1/text", nil))
			if rec.Code != http.StatusUnprocessableEntity {
				errCh <- fmt.Sprintf("unreadable status %d", rec.Code)
			}
		}()
		go func() {
			defer wg.Done()
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/artifacts/"+good+"/versions/1/text", nil))
			if rec.Code != http.StatusOK || rec.Body.String() != "concurrent\n" {
				errCh <- fmt.Sprintf("markdown %d %q", rec.Code, rec.Body.String())
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for msg := range errCh {
		t.Error(msg)
	}
}

func TestARTPTX04_CachesTextAndUnreadable(t *testing.T) {
	h, _, blob := newDocsHandler(t, httpapi.Limits{RenderCacheBytes: 67108864}, nil, nil)
	textID := storePDF(t, h, textPDF("cached page"))
	first := do(t, h, http.MethodGet, "/v1/artifacts/"+textID+"/versions/1/text", "", "")
	if first.Code != http.StatusOK || first.Body.String() != "cached page" {
		t.Fatalf("first text %d %q", first.Code, first.Body.String())
	}
	gets := blob.Gets()
	blob.Fail(fmt.Errorf("connection refused"))
	second := do(t, h, http.MethodGet, "/v1/artifacts/"+textID+"/versions/1/text", "", "")
	if second.Code != http.StatusOK || second.Body.String() != first.Body.String() {
		t.Fatalf("cached text %d %q", second.Code, second.Body.String())
	}
	if blob.Gets() != gets {
		t.Fatalf("storage reads %d -> %d", gets, blob.Gets())
	}

	blob.Fail(nil)
	badID := storePDF(t, h, []byte("%PDF-1.7\n%\xe2\xe3\xcf\xd3\nbinary"))
	assertUnreadable(t, do(t, h, http.MethodGet, "/v1/artifacts/"+badID+"/versions/1/text", "", ""))
	gets = blob.Gets()
	blob.Fail(fmt.Errorf("connection refused"))
	assertUnreadable(t, do(t, h, http.MethodGet, "/v1/artifacts/"+badID+"/versions/1/text", "", ""))
	if blob.Gets() != gets {
		t.Fatalf("unreadable storage reads %d -> %d", gets, blob.Gets())
	}
}

func TestARTPTX04_TextCountsTowardCacheLimit(t *testing.T) {
	kept := encodeKeptPDFText("page-a")
	h, _, blob := newDocsHandler(t, httpapi.Limits{RenderCacheBytes: int64(len(kept))}, nil, nil)
	a := storePDF(t, h, textPDF("page-a"))
	b := storePDF(t, h, textPDF("page-b"))
	if rec := do(t, h, http.MethodGet, "/v1/artifacts/"+a+"/versions/1/text", "", ""); rec.Code != http.StatusOK {
		t.Fatalf("a %d", rec.Code)
	}
	if rec := do(t, h, http.MethodGet, "/v1/artifacts/"+b+"/versions/1/text", "", ""); rec.Code != http.StatusOK {
		t.Fatalf("b %d", rec.Code)
	}
	blob.Fail(fmt.Errorf("connection refused"))
	if rec := do(t, h, http.MethodGet, "/v1/artifacts/"+b+"/versions/1/text", "", ""); rec.Code != http.StatusOK {
		t.Fatalf("cached b %d %s", rec.Code, rec.Body.String())
	}
	assertError(t, do(t, h, http.MethodGet, "/v1/artifacts/"+a+"/versions/1/text", "", ""), http.StatusServiceUnavailable, "storage_unavailable")
}

func TestARTPTX04_DefaultLimits(t *testing.T) {
	if pdftext.DefaultTimeout != 5*time.Second {
		t.Fatalf("timeout %s", pdftext.DefaultTimeout)
	}
	if pdftext.DefaultMaxUnpacked != 100<<20 {
		t.Fatalf("unpacked %d", pdftext.DefaultMaxUnpacked)
	}
}

func TestARTPTX05_RawRenderedMarkdownHTMLUnchanged(t *testing.T) {
	h, _, _ := newDocsHandler(t, httpapi.Limits{RenderCacheBytes: 67108864}, nil, nil)
	pdfBody := textPDF("keep raw")
	pdfID := storePDF(t, h, pdfBody)
	raw := do(t, h, http.MethodGet, "/v1/artifacts/"+pdfID+"/versions/1/raw", "", "")
	if raw.Code != http.StatusOK || !bytes.Equal(raw.Body.Bytes(), pdfBody) {
		t.Fatalf("raw %d", raw.Code)
	}
	assertError(t, do(t, h, http.MethodGet, "/v1/artifacts/"+pdfID+"/versions/1/rendered", "", ""), http.StatusBadRequest, "unsupported_kind")

	html := postArtifact(t, h, "5b1e", `{"typeId":"`+types.BuiltinHTMLID+`","content":"<h1>Pan</h1>"}`, http.StatusCreated)
	htmlText := do(t, h, http.MethodGet, "/v1/artifacts/"+html["id"].(string)+"/versions/1/text", "", "")
	if htmlText.Code != http.StatusOK || htmlText.Header().Get("Content-Type") != "text/plain; charset=utf-8" || htmlText.Body.String() != "<h1>Pan</h1>" {
		t.Fatalf("html text %d %q %q", htmlText.Code, htmlText.Header().Get("Content-Type"), htmlText.Body.String())
	}

	md := storeMarkdown(t, h, "# Title\n")
	mdText := do(t, h, http.MethodGet, "/v1/artifacts/"+md+"/versions/1/text", "", "")
	if mdText.Code != http.StatusOK || mdText.Body.String() != "Title\n" {
		t.Fatalf("markdown text %d %q", mdText.Code, mdText.Body.String())
	}
}

func storePDF(t *testing.T, h http.Handler, body []byte) string {
	t.Helper()
	created := postPDF(t, h, "/v1/artifacts", "435e", "application/pdf", body, http.StatusCreated)
	id, _ := created["id"].(string)
	if id == "" {
		t.Fatal("missing id")
	}
	return id
}

func assertUnreadable(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	assertError(t, rec, http.StatusUnprocessableEntity, "unreadable")
	var out struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Error.Message != "the text of this PDF cannot be read" {
		t.Fatalf("message %q", out.Error.Message)
	}
}

func encodeKeptPDFText(text string) []byte {
	kept := make([]byte, 1+len(text))
	kept[0] = 'T'
	copy(kept[1:], text)
	return kept
}

func textPDF(pages ...string) []byte {
	contents := make([]string, len(pages))
	for i, page := range pages {
		contents[i] = fmt.Sprintf("BT /F1 12 Tf 72 720 Td (%s) Tj ET\n", page)
	}
	return contentPDF(contents)
}

func contentPDF(contents []string) []byte {
	n := len(contents)
	fontObj := 3 + 2*n
	var objs []string
	kids := make([]string, n)
	for i := 0; i < n; i++ {
		kids[i] = fmt.Sprintf("%d 0 R", 3+i)
	}
	objs = append(objs, "<< /Type /Catalog /Pages 2 0 R >>")
	objs = append(objs, fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), n))
	for i := 0; i < n; i++ {
		objs = append(objs, fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents %d 0 R /Resources << /Font << /F1 %d 0 R >> >> >>", 3+n+i, fontObj))
	}
	for _, content := range contents {
		objs = append(objs, fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", len(content), content))
	}
	objs = append(objs, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	return assemblePDF(objs)
}

func imagePDF() []byte {
	content := "q 10 0 0 10 0 0 cm /Im1 Do Q\n"
	img := []byte{0xff, 0x00, 0x00}
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R /Resources << /XObject << /Im1 5 0 R >> >> >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", len(content), content),
		fmt.Sprintf("<< /Type /XObject /Subtype /Image /Width 1 /Height 1 /ColorSpace /DeviceRGB /BitsPerComponent 8 /Length %d >>\nstream\n%s\nendstream", len(img), img),
	}
	return assemblePDF(objs)
}

func flatePDF(payload string) []byte {
	var compressed bytes.Buffer
	zw := zlib.NewWriter(&compressed)
	_, _ = zw.Write([]byte(payload))
	_ = zw.Close()
	stream := compressed.Bytes()
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>",
		fmt.Sprintf("<< /Length %d /Filter /FlateDecode >>\nstream\n%s\nendstream", len(stream), stream),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
	}
	return assemblePDF(objs)
}

func assemblePDF(objs []string) []byte {
	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n")
	offs := make([]int, len(objs)+1)
	for i, obj := range objs {
		offs[i+1] = buf.Len()
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", i+1, obj)
	}
	xref := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n", len(objs)+1)
	buf.WriteString("0000000000 65535 f \n")
	for i := 1; i <= len(objs); i++ {
		fmt.Fprintf(&buf, "%010d 00000 n \n", offs[i])
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xref)
	return buf.Bytes()
}
