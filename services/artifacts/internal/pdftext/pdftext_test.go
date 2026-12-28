package pdftext

import (
	"bytes"
	"compress/zlib"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestDefaultLimits(t *testing.T) {
	if DefaultTimeout != 5*time.Second {
		t.Fatalf("timeout %s", DefaultTimeout)
	}
	if DefaultMaxUnpacked != 100<<20 {
		t.Fatalf("unpacked %d", DefaultMaxUnpacked)
	}
}

func TestTextPagesInOrder(t *testing.T) {
	got, err := Text(textPDF("Page one", "Page two"), 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "Page one\n\nPage two" {
		t.Fatalf("text %q", got)
	}
}

func TestTextOperatorOrder(t *testing.T) {
	got, err := Text(contentPDF([]string{"BT /F1 12 Tf 72 720 Td (Hello) Tj (World) Tj ET\n"}), 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "HelloWorld" {
		t.Fatalf("text %q", got)
	}
}

func TestTextImageOnlyIsEmpty(t *testing.T) {
	got, err := Text(imagePDF(), 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("text %q", got)
	}
}

func TestTextPasswordProtected(t *testing.T) {
	body, err := hex.DecodeString(passwordPDFHex)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Text(body, 0, 0); !errors.Is(err, ErrUnreadable) {
		t.Fatalf("err %v", err)
	}
}

func TestTextDamaged(t *testing.T) {
	if _, err := Text([]byte("%PDF-1.7\n%\xe2\xe3\xcf\xd3\nbinary"), 0, 0); !errors.Is(err, ErrUnreadable) {
		t.Fatalf("err %v", err)
	}
}

func TestTextTimeout(t *testing.T) {
	extractDelay = 50 * time.Millisecond
	t.Cleanup(func() { extractDelay = 0 })
	start := time.Now()
	if _, err := Text(textPDF("slow"), 10*time.Millisecond, 0); !errors.Is(err, ErrUnreadable) {
		t.Fatalf("err %v", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatal("timeout waited too long")
	}
}

func TestTextUnpackedLimit(t *testing.T) {
	body := flatePDF(strings.Repeat("A", 4096))
	if _, err := Text(body, 0, 1024); !errors.Is(err, ErrUnreadable) {
		t.Fatalf("err %v", err)
	}
	if _, err := Text(body, 0, 1<<20); err != nil {
		t.Fatal(err)
	}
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
