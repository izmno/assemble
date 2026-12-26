package render

import (
	"bytes"
	"html"
	"strings"

	"github.com/yuin/goldmark/ast"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/util"
)

const pageStyle = `body{font-family:sans-serif;line-height:1.5;margin:1.5rem;color:#111}
h1,h2,h3,h4,h5,h6{line-height:1.25}
pre,code{font-family:ui-monospace,monospace}
pre{overflow:auto;padding:.75rem;background:#f4f4f4}
table{border-collapse:collapse}
th,td{border:1px solid #ccc;padding:.25rem .5rem;text-align:left}
blockquote{margin:0;padding-left:.75rem;border-left:3px solid #ccc;color:#444}
img{display:none}`

// Page renders Markdown as one complete HTML document.
func Page(source []byte) ([]byte, error) {
	var body bytes.Buffer
	if err := markdown.Convert(source, &body); err != nil {
		return nil, err
	}
	var out strings.Builder
	out.WriteString("<!DOCTYPE html>\n<html lang=\"en\">\n<head>\n<meta charset=\"utf-8\">\n<title>Artifact</title>\n<style>\n")
	out.WriteString(pageStyle)
	out.WriteString("\n</style>\n</head>\n<body>\n")
	out.Write(body.Bytes())
	if body.Len() == 0 || body.Bytes()[body.Len()-1] != '\n' {
		out.WriteByte('\n')
	}
	out.WriteString("</body>\n</html>\n")
	return []byte(out.String()), nil
}

type safeHTML struct{}

func (safeHTML) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(ast.KindLink, renderLink)
	reg.Register(ast.KindImage, renderImage)
	reg.Register(ast.KindAutoLink, renderAutoLink)
	reg.Register(ast.KindRawHTML, renderRawHTML)
	reg.Register(ast.KindHTMLBlock, renderHTMLBlock)
}

func renderLink(w util.BufWriter, _ []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	n := node.(*ast.Link)
	href, safe := SafeAddress(string(n.Destination))
	if entering {
		if safe {
			_, _ = w.WriteString(`<a href="`)
			_, _ = w.WriteString(html.EscapeString(href))
			_, _ = w.WriteString(`">`)
		}
		return ast.WalkContinue, nil
	}
	if safe {
		_, _ = w.WriteString("</a>")
	}
	return ast.WalkContinue, nil
}

func renderImage(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkSkipChildren, nil
	}
	n := node.(*ast.Image)
	alt := inlineText(n, source)
	href, safe := SafeAddress(string(n.Destination))
	label := alt
	if label == "" {
		label = string(n.Destination)
	}
	if insideLink(n) {
		_, _ = w.WriteString(html.EscapeString(label))
		return ast.WalkSkipChildren, nil
	}
	if safe {
		_, _ = w.WriteString(`<a href="`)
		_, _ = w.WriteString(html.EscapeString(href))
		_, _ = w.WriteString(`">`)
		_, _ = w.WriteString(html.EscapeString(label))
		_, _ = w.WriteString("</a>")
		return ast.WalkSkipChildren, nil
	}
	_, _ = w.WriteString(html.EscapeString(alt))
	return ast.WalkSkipChildren, nil
}

func insideLink(n ast.Node) bool {
	for p := n.Parent(); p != nil; p = p.Parent() {
		if p.Kind() == ast.KindLink {
			return true
		}
	}
	return false
}

func renderAutoLink(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	n := node.(*ast.AutoLink)
	label := string(n.Label(source))
	dest := string(n.URL(source))
	if n.AutoLinkType == ast.AutoLinkEmail && !strings.HasPrefix(strings.ToLower(dest), "mailto:") {
		dest = "mailto:" + dest
	}
	href, safe := SafeAddress(dest)
	if safe {
		_, _ = w.WriteString(`<a href="`)
		_, _ = w.WriteString(html.EscapeString(href))
		_, _ = w.WriteString(`">`)
		_, _ = w.WriteString(html.EscapeString(label))
		_, _ = w.WriteString("</a>")
		return ast.WalkContinue, nil
	}
	_, _ = w.WriteString(html.EscapeString(label))
	return ast.WalkContinue, nil
}

func renderRawHTML(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkSkipChildren, nil
	}
	n := node.(*ast.RawHTML)
	for i := 0; i < n.Segments.Len(); i++ {
		seg := n.Segments.At(i)
		_, _ = w.WriteString(html.EscapeString(string(seg.Value(source))))
	}
	return ast.WalkSkipChildren, nil
}

func renderHTMLBlock(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	n := node.(*ast.HTMLBlock)
	if entering {
		lines := n.Lines()
		for i := 0; i < lines.Len(); i++ {
			line := lines.At(i)
			_, _ = w.WriteString(html.EscapeString(string(line.Value(source))))
		}
		return ast.WalkContinue, nil
	}
	if n.HasClosure() {
		_, _ = w.WriteString(html.EscapeString(string(n.ClosureLine.Value(source))))
	}
	_, _ = w.WriteString("\n")
	return ast.WalkContinue, nil
}

func inlineText(n ast.Node, source []byte) string {
	var b strings.Builder
	_ = ast.Walk(n, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering || node == n {
			return ast.WalkContinue, nil
		}
		switch t := node.(type) {
		case *ast.Text:
			b.Write(t.Value(source))
		case *ast.String:
			b.Write(t.Value)
		case *ast.AutoLink:
			b.Write(t.Label(source))
			return ast.WalkSkipChildren, nil
		case *east.TaskCheckBox:
			if t.IsChecked {
				b.WriteString("[x]")
			} else {
				b.WriteString("[ ]")
			}
		}
		return ast.WalkContinue, nil
	})
	return b.String()
}
