package render

import (
	"bytes"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// HTMLText extracts visible plain text from an HTML document.
// Parsing follows HTML5 error recovery. Scripts are not executed and
// referenced resources are not fetched.
func HTMLText(source []byte) ([]byte, error) {
	doc, err := html.Parse(bytes.NewReader(source))
	if err != nil {
		return nil, err
	}
	blocks := htmlBlocks(doc)
	return []byte(strings.Join(blocks, "\n\n")), nil
}

func htmlBlocks(n *html.Node) []string {
	if skipHTML(n) {
		return nil
	}
	if n.Type == html.ElementNode {
		switch n.DataAtom {
		case atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6, atom.P:
			return singleHTMLBlock(htmlInline(n, false))
		case atom.Pre:
			return singleHTMLBlock(strings.TrimRight(htmlInline(n, true), "\n"))
		case atom.Ul, atom.Ol:
			return singleHTMLBlock(htmlList(n))
		case atom.Table:
			return singleHTMLBlock(htmlTable(n))
		}
	}
	return htmlFlow(n)
}

func htmlFlow(n *html.Node) []string {
	var out []string
	var inline strings.Builder
	flush := func() {
		if block := collapseHTMLSpace(inline.String()); block != "" {
			out = append(out, block)
		}
		inline.Reset()
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if skipHTML(c) {
			continue
		}
		if htmlIsBlock(c) {
			flush()
			out = append(out, htmlBlocks(c)...)
			continue
		}
		writeHTMLInline(&inline, c, false)
	}
	flush()
	return out
}

func htmlList(list *html.Node) string {
	ordered := list.DataAtom == atom.Ol
	num := htmlListStart(list)
	var lines []string
	for c := list.FirstChild; c != nil; c = c.NextSibling {
		if skipHTML(c) || c.Type != html.ElementNode || c.DataAtom != atom.Li {
			continue
		}
		if v, ok := htmlAttr(c, "value"); ok && ordered {
			if parsed, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
				num = parsed
			}
		}
		lines = append(lines, htmlListItem(c, ordered, num)...)
		if ordered {
			num++
		}
	}
	return strings.Join(lines, "\n")
}

func htmlListItem(item *html.Node, ordered bool, num int) []string {
	parts := htmlBlocks(item)
	if len(parts) == 0 {
		if ordered {
			return []string{strconv.Itoa(num) + "."}
		}
		return nil
	}
	if ordered {
		parts[0] = strconv.Itoa(num) + ". " + parts[0]
	}
	var lines []string
	for _, part := range parts {
		lines = append(lines, strings.Split(part, "\n")...)
	}
	return lines
}

func htmlTable(table *html.Node) string {
	var rows []string
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if skipHTML(n) {
			return
		}
		if n.Type == html.ElementNode && n.DataAtom == atom.Caption {
			if caption := collapseHTMLSpace(htmlInline(n, false)); caption != "" {
				rows = append(rows, caption)
			}
			return
		}
		if n.Type == html.ElementNode && n.DataAtom == atom.Tr {
			if row := htmlTableRow(n); row != "" {
				rows = append(rows, row)
			}
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(table)
	return strings.Join(rows, "\n")
}

func htmlTableRow(tr *html.Node) string {
	var cells []string
	for c := tr.FirstChild; c != nil; c = c.NextSibling {
		if skipHTML(c) || c.Type != html.ElementNode {
			continue
		}
		if c.DataAtom != atom.Td && c.DataAtom != atom.Th {
			continue
		}
		cells = append(cells, collapseHTMLSpace(htmlInline(c, false)))
	}
	return strings.Join(cells, "\t")
}

func htmlInline(n *html.Node, preserve bool) string {
	var b strings.Builder
	writeHTMLInline(&b, n, preserve)
	if preserve {
		return b.String()
	}
	return collapseHTMLSpace(b.String())
}

func writeHTMLInline(b *strings.Builder, n *html.Node, preserve bool) {
	if skipHTML(n) {
		return
	}
	switch n.Type {
	case html.TextNode:
		b.WriteString(htmlTextData(n.Data, preserve))
	case html.ElementNode:
		writeHTMLElement(b, n, preserve)
	default:
		writeHTMLChildren(b, n, preserve)
	}
}

func writeHTMLElement(b *strings.Builder, n *html.Node, preserve bool) {
	switch n.DataAtom {
	case atom.Br:
		b.WriteByte('\n')
	case atom.Img:
		if alt := strings.TrimSpace(htmlAttrValue(n, "alt")); alt != "" {
			b.WriteString(htmlTextData(alt, preserve))
		}
	case atom.A:
		writeHTMLLink(b, n, preserve)
	default:
		writeHTMLChildren(b, n, preserve)
	}
}

func writeHTMLLink(b *strings.Builder, n *html.Node, preserve bool) {
	var inner strings.Builder
	writeHTMLChildren(&inner, n, preserve)
	text := inner.String()
	if !preserve {
		text = collapseHTMLSpace(text)
	}
	b.WriteString(text)
	href := strings.TrimSpace(htmlAttrValue(n, "href"))
	if href == "" {
		return
	}
	if text != "" {
		b.WriteByte(' ')
	}
	b.WriteByte('(')
	b.WriteString(href)
	b.WriteByte(')')
}

func writeHTMLChildren(b *strings.Builder, n *html.Node, preserve bool) {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		writeHTMLInline(b, c, preserve)
	}
}

var htmlBlockAtoms = map[atom.Atom]struct{}{
	atom.Address: {}, atom.Article: {}, atom.Aside: {}, atom.Blockquote: {},
	atom.Body: {}, atom.Dd: {}, atom.Details: {}, atom.Dialog: {}, atom.Div: {},
	atom.Dl: {}, atom.Dt: {}, atom.Fieldset: {}, atom.Figcaption: {}, atom.Figure: {},
	atom.Footer: {}, atom.Form: {}, atom.H1: {}, atom.H2: {}, atom.H3: {}, atom.H4: {},
	atom.H5: {}, atom.H6: {}, atom.Head: {}, atom.Header: {}, atom.Hgroup: {},
	atom.Hr: {}, atom.Html: {}, atom.Li: {}, atom.Main: {}, atom.Nav: {}, atom.Ol: {},
	atom.P: {}, atom.Pre: {}, atom.Section: {}, atom.Summary: {}, atom.Table: {},
	atom.Ul: {},
}

func htmlIsBlock(n *html.Node) bool {
	if n.Type != html.ElementNode {
		return false
	}
	_, ok := htmlBlockAtoms[n.DataAtom]
	return ok
}

func skipHTML(n *html.Node) bool {
	if n.Type == html.CommentNode {
		return true
	}
	if n.Type != html.ElementNode {
		return false
	}
	switch n.DataAtom {
	case atom.Script, atom.Style, atom.Title:
		return true
	}
	_, hidden := htmlAttr(n, "hidden")
	return hidden
}

func htmlListStart(list *html.Node) int {
	if v, ok := htmlAttr(list, "start"); ok {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			return n
		}
	}
	return 1
}

func htmlAttr(n *html.Node, key string) (string, bool) {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val, true
		}
	}
	return "", false
}

func htmlAttrValue(n *html.Node, key string) string {
	v, _ := htmlAttr(n, key)
	return v
}

func htmlTextData(s string, preserve bool) string {
	if preserve {
		return s
	}
	return collapseHTMLSpaceKeepEdges(s)
}

func collapseHTMLSpace(s string) string {
	return strings.TrimSpace(collapseHTMLSpaceKeepEdges(s))
}

func collapseHTMLSpaceKeepEdges(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	space := false
	for _, r := range s {
		if unicode.IsSpace(r) {
			if !space {
				b.WriteByte(' ')
				space = true
			}
			continue
		}
		b.WriteRune(r)
		space = false
	}
	return b.String()
}

func singleHTMLBlock(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return []string{s}
}
