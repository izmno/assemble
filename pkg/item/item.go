// Package item checks the fields of a board item before they are stored.
//
// Title and source are trimmed. Lengths are Unicode code points. Description
// is kept as given. Empty description and source are stored as absent.
package item

import (
	"errors"
	"net/url"
	"strings"
	"unicode/utf8"
)

const (
	// MaxTitle is the longest title, counted after trimming.
	MaxTitle = 200
	// MaxDescription is the longest description, counted as given.
	MaxDescription = 50000
)

// ErrInvalid is a failed field check. The concrete type is *Invalid.
var ErrInvalid = errors.New("invalid")

// Invalid is a field check the caller can show to the user.
type Invalid struct {
	Message string
}

func (e *Invalid) Error() string {
	if e == nil {
		return "invalid"
	}
	return e.Message
}

func (e *Invalid) Unwrap() error { return ErrInvalid }

// Input is the raw create body after JSON decoding.
type Input struct {
	Title       string
	Description *string
	Source      *string
}

// Normalized is the value to store. Nil description or source means absent.
type Normalized struct {
	Title       string
	Description *string
	Source      *string
}

// Normalize trims title and source, rejects a bad value, and clears empty
// optional fields. Description is not trimmed.
func Normalize(in Input) (Normalized, error) {
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return Normalized{}, &Invalid{Message: "title is required"}
	}
	if utf8.RuneCountInString(title) > MaxTitle {
		return Normalized{}, &Invalid{Message: "title must be at most 200 characters"}
	}
	description, err := description(in.Description)
	if err != nil {
		return Normalized{}, err
	}
	source, err := source(in.Source)
	if err != nil {
		return Normalized{}, err
	}
	return Normalized{Title: title, Description: description, Source: source}, nil
}

func description(raw *string) (*string, error) {
	if raw == nil || *raw == "" {
		return nil, nil
	}
	if utf8.RuneCountInString(*raw) > MaxDescription {
		return nil, &Invalid{Message: "description must be at most 50000 characters"}
	}
	value := *raw
	return &value, nil
}

func source(raw *string) (*string, error) {
	if raw == nil {
		return nil, nil
	}
	trimmed := strings.TrimSpace(*raw)
	if trimmed == "" {
		return nil, nil
	}
	if !validSource(trimmed) {
		return nil, &Invalid{Message: "source must be an absolute http or https URL"}
	}
	return &trimmed, nil
}

func validSource(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || !u.IsAbs() {
		return false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	return u.Host != ""
}
