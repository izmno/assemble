package render

import (
	"strings"
	"testing"
)

func TestHTMLTextBlockLayout(t *testing.T) {
	src := []byte(`<h1>Pan the map</h1><p>Drag with <b>one</b> finger.</p><ul><li>Phones</li><li>Tablets</li></ul>`)
	got, err := HTMLText(src)
	if err != nil {
		t.Fatal(err)
	}
	want := "Pan the map\n\nDrag with one finger.\n\nPhones\nTablets"
	if string(got) != want {
		t.Fatalf("text\n got %q\nwant %q", got, want)
	}
}

func TestHTMLTextOrderedListAndTable(t *testing.T) {
	src := []byte(`<h2>Keys</h2><ol><li>Save</li><li>Share</li></ol><table><tr><th>A</th><th>B</th></tr><tr><td>1</td><td>2</td></tr></table>`)
	got, err := HTMLText(src)
	if err != nil {
		t.Fatal(err)
	}
	want := "Keys\n\n1. Save\n2. Share\n\nA\tB\n1\t2"
	if string(got) != want {
		t.Fatalf("text\n got %q\nwant %q", got, want)
	}
}

func TestHTMLTextOmitsNonVisible(t *testing.T) {
	src := []byte(`<head><title>Tab</title><style>p{display:none}</style></head><body><!-- note --><script>x()</script><p hidden>Secret</p><p>Shown</p></body>`)
	got, err := HTMLText(src)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "Shown" {
		t.Fatalf("text %q", got)
	}
}

func TestHTMLTextKeepsCSSHidden(t *testing.T) {
	src := []byte(`<p style="display:none">Hidden by CSS</p><p>Shown</p>`)
	got, err := HTMLText(src)
	if err != nil {
		t.Fatal(err)
	}
	want := "Hidden by CSS\n\nShown"
	if string(got) != want {
		t.Fatalf("text\n got %q\nwant %q", got, want)
	}
}

func TestHTMLTextAltAndLinks(t *testing.T) {
	src := []byte(`<p><img alt="Map icon"><img alt=""><img><a href="https://example.com">Docs</a></p>`)
	got, err := HTMLText(src)
	if err != nil {
		t.Fatal(err)
	}
	text := string(got)
	if !strings.Contains(text, "Map icon") {
		t.Fatalf("alt missing: %q", text)
	}
	if !strings.Contains(text, "Docs (https://example.com)") {
		t.Fatalf("link missing: %q", text)
	}
	if strings.Contains(text, "<img") || strings.Contains(text, "alt=") {
		t.Fatalf("tags remained: %q", text)
	}
}

func TestHTMLTextEmptyAndMalformed(t *testing.T) {
	empty, err := HTMLText([]byte(`<style>a{}</style>`))
	if err != nil {
		t.Fatal(err)
	}
	if len(empty) != 0 {
		t.Fatalf("empty %q", empty)
	}
	got, err := HTMLText([]byte(`<p>First<b>second`))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "Firstsecond" {
		t.Fatalf("malformed %q", got)
	}
}

func TestHTMLTextDoesNotKeepScriptOrTitle(t *testing.T) {
	src := []byte(`<title>Ignore</title><script src="https://example.com/x.js">alert(1)</script><p>Visible</p>`)
	got, err := HTMLText(src)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "Visible" {
		t.Fatalf("text %q", got)
	}
}
