package item

import (
	"errors"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestNormalizeTrimsTitleAndSource(t *testing.T) {
	desc := "  Too many tries  "
	got, err := Normalize(Input{
		Title:       " \u00a0Rate-limit login\u00a0 ",
		Description: &desc,
		Source:      strPtr("  https://example.com/x  "),
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "Rate-limit login" {
		t.Fatalf("title %q", got.Title)
	}
	if got.Description == nil || *got.Description != "  Too many tries  " {
		t.Fatalf("description %#v", got.Description)
	}
	if got.Source == nil || *got.Source != "https://example.com/x" {
		t.Fatalf("source %#v", got.Source)
	}
}

func TestNormalizeClearsEmptyOptionalFields(t *testing.T) {
	empty := ""
	spaces := " \t "
	for _, in := range []Input{
		{Title: "Dark mode for the board"},
		{Title: "Dark mode for the board", Description: nil, Source: nil},
		{Title: "Dark mode for the board", Description: &empty, Source: &empty},
		{Title: "Dark mode for the board", Source: &spaces},
	} {
		got, err := Normalize(in)
		if err != nil {
			t.Fatal(err)
		}
		if got.Description != nil || got.Source != nil {
			t.Fatalf("optional %#v", got)
		}
	}
}

func TestNormalizeTitle(t *testing.T) {
	if _, err := Normalize(Input{Title: "   "}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("blank: %v", err)
	}
	if _, err := Normalize(Input{}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("missing: %v", err)
	}
	title := strings.Repeat("a", MaxTitle)
	got, err := Normalize(Input{Title: "  " + title + "  "})
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != title || utf8.RuneCountInString(got.Title) != MaxTitle {
		t.Fatalf("len %d", utf8.RuneCountInString(got.Title))
	}
	if _, err := Normalize(Input{Title: strings.Repeat("a", 201)}); err == nil || err.Error() != "title must be at most 200 characters" || !errors.Is(err, ErrInvalid) {
		t.Fatalf("long: %v", err)
	}
	runes := strings.Repeat("😀", MaxTitle)
	got, err = Normalize(Input{Title: runes})
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != runes {
		t.Fatal("emoji title changed")
	}
	if _, err := Normalize(Input{Title: strings.Repeat("😀", MaxTitle+1)}); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
}

func TestNormalizeDescription(t *testing.T) {
	ok := strings.Repeat("é", 50000)
	if utf8.RuneCountInString(ok) != 50000 {
		t.Fatalf("runes %d", utf8.RuneCountInString(ok))
	}
	got, err := Normalize(Input{Title: "Long", Description: &ok})
	if err != nil {
		t.Fatal(err)
	}
	if got.Description == nil || *got.Description != ok {
		t.Fatal("description")
	}
	previousLimit := strings.Repeat("d", 5001)
	got, err = Normalize(Input{Title: "Long", Description: &previousLimit})
	if err != nil || got.Description == nil || *got.Description != previousLimit {
		t.Fatalf("5001: %v", err)
	}
	tooLong := strings.Repeat("é", 50001)
	_, err = Normalize(Input{Title: "Long", Description: &tooLong})
	if err == nil || err.Error() != "description must be at most 50000 characters" || !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	spaced := "  keep  "
	got, err = Normalize(Input{Title: "Long", Description: &spaced})
	if err != nil {
		t.Fatal(err)
	}
	if got.Description == nil || *got.Description != spaced {
		t.Fatalf("trimmed description %#v", got.Description)
	}
}

func TestNormalizeSource(t *testing.T) {
	ok := []string{"https://example.com/x", "http://example.com", "HTTP://Example.COM/a"}
	for _, raw := range ok {
		got, err := Normalize(Input{Title: "Ok", Source: &raw})
		if err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		if got.Source == nil || *got.Source != raw {
			t.Fatalf("%s stored %#v", raw, got.Source)
		}
	}
	bad := []string{"javascript:alert(1)", "ftp://example.com", "example.com", "/relative", "https://", "//example.com/x"}
	for _, raw := range bad {
		if _, err := Normalize(Input{Title: "Bad link", Source: &raw}); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%s: %v", raw, err)
		}
	}
}

func strPtr(s string) *string { return &s }
