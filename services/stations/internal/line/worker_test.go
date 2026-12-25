package line

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestAutoWorkerNameSuffixAndCap(t *testing.T) {
	if got := AutoWorkerName("Spec", nil); got != "Spec worker" {
		t.Fatalf("base %q", got)
	}
	taken := map[string]bool{"spec worker": true}
	got := AutoWorkerName("Spec", func(name string) bool {
		return taken[strings.ToLower(name)]
	})
	if got != "Spec worker 2" {
		t.Fatalf("suffix %q", got)
	}
	taken["spec worker 2"] = true
	got = AutoWorkerName("Spec", func(name string) bool {
		return taken[strings.ToLower(name)]
	})
	if got != "Spec worker 3" {
		t.Fatalf("third %q", got)
	}

	long := strings.Repeat("ü", 80)
	got = AutoWorkerName(long, nil)
	if utf8.RuneCountInString(got) != 80 || !strings.HasSuffix(got, " worker") {
		t.Fatalf("truncated %q (%d)", got, utf8.RuneCountInString(got))
	}
	taken = map[string]bool{strings.ToLower(got): true}
	next := AutoWorkerName(long, func(name string) bool {
		return taken[strings.ToLower(name)]
	})
	if utf8.RuneCountInString(next) > 80 || !strings.HasSuffix(next, " 2") {
		t.Fatalf("suffixed %q (%d)", next, utf8.RuneCountInString(next))
	}
}
