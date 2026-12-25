package line

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// maxWorkerName is the longest agent name, in Unicode code points.
const maxWorkerName = 80

// maxWorkers is the most agents the service stores.
const maxWorkers = 100

// AutoWorkerName returns "<station> worker", truncated to 80 code points.
// When that name is taken, ignoring case, it tries "<base> 2", "<base> 3",
// and so on, truncating base so the suffixed name stays within 80.
func AutoWorkerName(station string, taken func(string) bool) string {
	base := strings.TrimSpace(station) + " worker"
	if utf8.RuneCountInString(base) > maxWorkerName {
		keep := maxWorkerName - utf8.RuneCountInString(" worker")
		base = clipRunes(strings.TrimSpace(station), keep) + " worker"
	}
	if taken == nil || !taken(base) {
		return base
	}
	for n := 2; ; n++ {
		suffix := fmt.Sprintf(" %d", n)
		trimmed := base
		limit := maxWorkerName - utf8.RuneCountInString(suffix)
		if utf8.RuneCountInString(trimmed) > limit {
			trimmed = clipRunes(trimmed, limit)
		}
		candidate := trimmed + suffix
		if !taken(candidate) {
			return candidate
		}
	}
}

func clipRunes(s string, n int) string {
	if n <= 0 {
		return ""
	}
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	i := 0
	for count := 0; count < n; count++ {
		_, size := utf8.DecodeRuneInString(s[i:])
		i += size
	}
	return s[:i]
}
