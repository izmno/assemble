package render

import (
	"strings"
	"testing"
)

func TestPageRendersMarkdown(t *testing.T) {
	src := []byte("# Title\n\nHello **world**.\n\n| A | B |\n| --- | --- |\n| 1 | 2 |\n\n~~gone~~\n\n- [x] done\n- [ ] todo\n")
	page, err := Page(src)
	if err != nil {
		t.Fatal(err)
	}
	got := string(page)
	if !strings.HasPrefix(got, "<!DOCTYPE html>") {
		t.Fatalf("doctype %q", got[:20])
	}
	for _, want := range []string{"<style>", "<h1>", "<strong>world</strong>", "<table>", "<del>gone</del>", "checkbox"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in %s", want, got)
		}
	}
}

func TestPageEscapesRawHTML(t *testing.T) {
	src := []byte("<script>x</script>\n\n<iframe src=\"https://example.com\"></iframe>\n\ntext <img> more\n")
	page, err := Page(src)
	if err != nil {
		t.Fatal(err)
	}
	got := string(page)
	if strings.Contains(got, "<script>") || strings.Contains(got, "<iframe") || strings.Contains(got, "<img>") {
		t.Fatalf("raw html became elements: %s", got)
	}
	if !strings.Contains(got, "&lt;script&gt;") || !strings.Contains(got, "&lt;iframe") || !strings.Contains(got, "&lt;img&gt;") {
		t.Fatalf("escaped html missing: %s", got)
	}
}

func TestPageLinksAndImages(t *testing.T) {
	src := []byte("[ok](https://example.com) [mail](MAILTO:a@example.com) [bad](javascript:alert(1)) [rel](/items) [anc](#anchor)\n\n![pic](https://example.com/a.png) ![local](/a.png) ![](https://example.com/b.png)\n")
	page, err := Page(src)
	if err != nil {
		t.Fatal(err)
	}
	got := string(page)
	if !strings.Contains(got, `<a href="https://example.com">ok</a>`) {
		t.Fatalf("safe link missing: %s", got)
	}
	if !strings.Contains(got, `<a href="MAILTO:a@example.com">mail</a>`) {
		t.Fatalf("mailto missing: %s", got)
	}
	if strings.Contains(got, `href="javascript:`) || strings.Contains(got, `href="/items"`) || strings.Contains(got, `href="#anchor"`) {
		t.Fatalf("unsafe link became href: %s", got)
	}
	if !strings.Contains(got, "bad") || !strings.Contains(got, "rel") || !strings.Contains(got, "anc") {
		t.Fatalf("unsafe link text missing: %s", got)
	}
	if strings.Contains(got, "<img") {
		t.Fatalf("img element: %s", got)
	}
	if !strings.Contains(got, `<a href="https://example.com/a.png">pic</a>`) {
		t.Fatalf("image link missing: %s", got)
	}
	if !strings.Contains(got, "local") || strings.Contains(got, `href="/a.png"`) {
		t.Fatalf("unsafe image: %s", got)
	}
	if !strings.Contains(got, `<a href="https://example.com/b.png">https://example.com/b.png</a>`) {
		t.Fatalf("image without description: %s", got)
	}
}

func TestPageImageInsideLinkIsNotNested(t *testing.T) {
	src := []byte("[![pic](https://example.com/p.png)](https://example.com/outer)\n")
	page, err := Page(src)
	if err != nil {
		t.Fatal(err)
	}
	got := string(page)
	if strings.Contains(got, "<img") {
		t.Fatalf("img element: %s", got)
	}
	if strings.Count(got, "<a ") != 1 {
		t.Fatalf("nested anchors: %s", got)
	}
	if !strings.Contains(got, `<a href="https://example.com/outer">pic</a>`) {
		t.Fatalf("outer link missing: %s", got)
	}
}

func TestTextForm(t *testing.T) {
	src := []byte("# Title\n\nHello **world**.\nsoft\nbreak\n\n- item\n- next\n\n1. one\n2. two\n\n> quote\n\n`code`\n\n```\nblock\n```\n\n[docs](https://example.com)\n\n![pic](https://example.com/a.png)\n\n- [x] done\n- [ ] todo\n\n| A | B |\n| --- | --- |\n| 1 | 2 |\n\n---\n\n<script>x</script>\n")
	got, err := Text(src)
	if err != nil {
		t.Fatal(err)
	}
	want := "Title\n\nHello world. soft break\n\nitem\nnext\n\n1. one\n2. two\n\nquote\n\ncode\n\nblock\n\ndocs (https://example.com)\n\npic (https://example.com/a.png)\n\n[x] done\n[ ] todo\n\nA\tB\n1\t2\n\n<script>x</script>\n"
	if string(got) != want {
		t.Fatalf("text\n got %q\nwant %q", got, want)
	}
}

func TestTextHardBreakAndNestedList(t *testing.T) {
	src := []byte("one  \ntwo\n\n1. outer\n   1. inner\n\n[same](https://example.com/same)\n\nhttps://example.com/bare\n")
	got, err := Text(src)
	if err != nil {
		t.Fatal(err)
	}
	text := string(got)
	if !strings.Contains(text, "one\ntwo") {
		t.Fatalf("hard break %q", text)
	}
	if !strings.Contains(text, "1. outer\n1. inner") {
		t.Fatalf("nested ordered %q", text)
	}
	if strings.Contains(text, "https://example.com/bare (") {
		t.Fatalf("bare url autolinked %q", text)
	}
}

func TestSafeAddress(t *testing.T) {
	ok := []string{"https://example.com", "HTTP://example.com", "mailto:a@example.com", "MAILTO:a@example.com"}
	for _, raw := range ok {
		if _, safe := SafeAddress(raw); !safe {
			t.Fatalf("want safe %q", raw)
		}
	}
	bad := []string{"javascript:alert(1)", "data:text/plain,hi", "/items", "#anchor", "example.com"}
	for _, raw := range bad {
		if _, safe := SafeAddress(raw); safe {
			t.Fatalf("want unsafe %q", raw)
		}
	}
}
