// Package render turns stored Markdown into an HTML page and plain text,
// and extracts visible plain text from stored HTML.
//
// Markdown is CommonMark with tables, strikethrough, and task lists.
// Raw HTML stays escaped text. Only http, https, and mailto addresses
// become links. Images are not loaded. HTML extraction follows HTML5
// parsing and does not execute scripts or fetch referenced resources.
package render

import (
	"net/url"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/util"
)

var markdown = goldmark.New(
	goldmark.WithExtensions(extension.Table, extension.Strikethrough, extension.TaskList),
	goldmark.WithRendererOptions(
		html.WithWriter(html.DefaultWriter),
		renderer.WithNodeRenderers(util.Prioritized(safeHTML{}, 100)),
	),
)

var mdParser = goldmark.New(
	goldmark.WithExtensions(extension.Table, extension.Strikethrough, extension.TaskList),
).Parser()

// SafeAddress reports whether raw is an absolute http, https, or mailto address.
func SafeAddress(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" {
		return "", false
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		if u.Host == "" {
			return "", false
		}
		return raw, true
	case "mailto":
		if u.Opaque == "" && u.Path == "" {
			return "", false
		}
		return raw, true
	default:
		return "", false
	}
}
