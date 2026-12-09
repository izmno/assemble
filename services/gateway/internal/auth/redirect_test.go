package auth

import "testing"

func TestSafeRedirect(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"", "/"},
		{"/pipelines", "/pipelines"},
		{"/pipelines?tab=reviews", "/pipelines?tab=reviews"},
		{"https://evil.example/phish", "/"},
		{"//evil.example/phish", "/"},
		{"/\\evil.example", "/"},
		{"/foo/../etc", "/"},
		{"pipelines", "/"},
	}
	for _, tc := range cases {
		if got := SafeRedirect(tc.in); got != tc.want {
			t.Errorf("SafeRedirect(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
