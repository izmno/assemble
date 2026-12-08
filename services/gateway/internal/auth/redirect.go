package auth

import (
	"net/url"
	"strings"
)

const maxRedirect = 512

// SafeRedirect returns raw when it is a same-origin path, and "/" otherwise.
// The result is what the callback redirects to, so an absolute URL or a
// scheme-relative URL must not pass through.
func SafeRedirect(raw string) string {
	if raw == "" || len(raw) > maxRedirect {
		return "/"
	}
	if strings.ContainsAny(raw, "\\\r\n\t") {
		return "/"
	}
	u, err := url.Parse(raw)
	if err != nil || u.IsAbs() || u.Host != "" || u.Opaque != "" {
		return "/"
	}
	if !strings.HasPrefix(u.Path, "/") || strings.HasPrefix(u.Path, "//") || strings.Contains(u.Path, "..") {
		return "/"
	}
	return u.RequestURI()
}
