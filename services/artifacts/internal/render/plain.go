package render

import (
	"strings"

	"github.com/yuin/goldmark/ast"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
)

// Text renders Markdown as the plain text form.
func Text(source []byte) ([]byte, error) {
	doc := mdParser.Parse(text.NewReader(source))
	blocks := collectBlocks(doc, source)
	var b strings.Builder
	for i, block := range blocks {
		if i > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString(block)
	}
	b.WriteByte('\n')
	return []byte(b.String()), nil
}

func collectBlocks(n ast.Node, source []byte) []string {
	var out []string
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		out = append(out, blocksOf(c, source)...)
	}
	return out
}

func blocksOf(n ast.Node, source []byte) []string {
	switch n.Kind() {
	case ast.KindThematicBreak:
		return nil
	case ast.KindParagraph, ast.KindTextBlock, ast.KindHeading:
		line := strings.TrimRight(inlinePlain(n, source), "\n")
		if line == "" && n.Kind() != ast.KindHeading {
			return nil
		}
		return []string{line}
	case ast.KindCodeBlock, ast.KindFencedCodeBlock:
		code := string(n.Lines().Value(source))
		code = strings.TrimSuffix(code, "\n")
		return []string{code}
	case ast.KindHTMLBlock:
		return []string{htmlBlockText(n, source)}
	case ast.KindBlockquote:
		return collectBlocks(n, source)
	case ast.KindList:
		return []string{listText(n.(*ast.List), source)}
	case east.KindTable:
		return []string{tableText(n, source)}
	default:
		if n.HasChildren() {
			return collectBlocks(n, source)
		}
		return nil
	}
}

func listText(list *ast.List, source []byte) string {
	var lines []string
	num := list.Start
	if list.IsOrdered() && num < 1 {
		num = 1
	}
	for item := list.FirstChild(); item != nil; item = item.NextSibling() {
		lines = append(lines, listItemLines(item, source, list.IsOrdered(), num)...)
		if list.IsOrdered() {
			num++
		}
	}
	return strings.Join(lines, "\n")
}

func listItemLines(item ast.Node, source []byte, ordered bool, num int) []string {
	var lines []string
	first := true
	for c := item.FirstChild(); c != nil; c = c.NextSibling() {
		if c.Kind() == ast.KindList {
			lines = append(lines, strings.Split(listText(c.(*ast.List), source), "\n")...)
			continue
		}
		parts := blocksOf(c, source)
		for _, part := range parts {
			if first {
				prefix := ""
				if ordered {
					prefix = itoa(num) + ". "
				}
				lines = append(lines, prefix+part)
				first = false
				continue
			}
			lines = append(lines, part)
		}
	}
	if first {
		prefix := ""
		if ordered {
			prefix = itoa(num) + ". "
		}
		lines = append(lines, strings.TrimRight(prefix, " "))
	}
	return lines
}

func tableText(n ast.Node, source []byte) string {
	var rows []string
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		if c.Kind() != east.KindTableHeader && c.Kind() != east.KindTableRow {
			continue
		}
		var cells []string
		for cell := c.FirstChild(); cell != nil; cell = cell.NextSibling() {
			cells = append(cells, strings.TrimSpace(inlinePlain(cell, source)))
		}
		rows = append(rows, strings.Join(cells, "\t"))
	}
	return strings.Join(rows, "\n")
}

func htmlBlockText(n ast.Node, source []byte) string {
	block := n.(*ast.HTMLBlock)
	var b strings.Builder
	lines := block.Lines()
	for i := 0; i < lines.Len(); i++ {
		line := lines.At(i)
		b.Write(line.Value(source))
	}
	if block.HasClosure() {
		b.Write(block.ClosureLine.Value(source))
	}
	return strings.TrimSuffix(b.String(), "\n")
}

func inlinePlain(n ast.Node, source []byte) string {
	var b strings.Builder
	writeInline(&b, n, source)
	return b.String()
}

func writeInline(b *strings.Builder, n ast.Node, source []byte) {
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		switch t := c.(type) {
		case *ast.Text:
			b.Write(t.Value(source))
			if t.HardLineBreak() {
				b.WriteByte('\n')
			} else if t.SoftLineBreak() {
				b.WriteByte(' ')
			}
		case *ast.String:
			b.Write(t.Value)
		case *ast.CodeSpan:
			writeInline(b, t, source)
		case *ast.RawHTML:
			for i := 0; i < t.Segments.Len(); i++ {
				seg := t.Segments.At(i)
				b.Write(seg.Value(source))
			}
		case *ast.Link:
			text := inlinePlain(t, source)
			b.WriteString(text)
			if href, ok := SafeAddress(string(t.Destination)); ok && href != text {
				b.WriteString(" (")
				b.WriteString(href)
				b.WriteString(")")
			}
		case *ast.Image:
			label := inlinePlain(t, source)
			href, safe := SafeAddress(string(t.Destination))
			if label == "" {
				label = string(t.Destination)
			}
			b.WriteString(label)
			if safe && href != label {
				b.WriteString(" (")
				b.WriteString(href)
				b.WriteString(")")
			}
		case *ast.AutoLink:
			label := string(t.Label(source))
			dest := string(t.URL(source))
			if t.AutoLinkType == ast.AutoLinkEmail && !strings.HasPrefix(strings.ToLower(dest), "mailto:") {
				dest = "mailto:" + dest
			}
			b.WriteString(label)
			if href, ok := SafeAddress(dest); ok && href != label {
				b.WriteString(" (")
				b.WriteString(href)
				b.WriteString(")")
			}
		case *east.TaskCheckBox:
			if t.IsChecked {
				b.WriteString("[x] ")
			} else {
				b.WriteString("[ ] ")
			}
		default:
			writeInline(b, c, source)
		}
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	neg := n < 0
	if neg {
		n = -n
	}
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
