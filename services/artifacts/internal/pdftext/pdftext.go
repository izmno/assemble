// Package pdftext extracts plain text from stored PDF bytes.
//
// Pages are read in order. Text on each page follows the order of text
// operators. Extraction stops when it exceeds the time or unpacked-byte
// limit, or when the file is encrypted or damaged.
package pdftext

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/ledongthuc/pdf"
)

const (
	// DefaultTimeout is the wall-clock limit for one extraction.
	DefaultTimeout = 5 * time.Second
	// DefaultMaxUnpacked is the ceiling on decoded stream bytes.
	DefaultMaxUnpacked = 100 << 20

	maxWalkDepth  = 64
	maxWalkVisits = 100000
)

// extractDelay is set by tests that need extraction to exceed the timeout.
var extractDelay time.Duration

// HoldExtractForTest delays extraction until the returned restore func runs.
func HoldExtractForTest(d time.Duration) func() {
	extractDelay = d
	return func() { extractDelay = 0 }
}

// ErrUnreadable means the PDF text cannot be extracted.
var ErrUnreadable = errors.New("unreadable")

// Text returns the plain text of pdfBytes. timeout and maxUnpacked use the
// defaults when they are zero or negative.
func Text(pdfBytes []byte, timeout time.Duration, maxUnpacked int64) ([]byte, error) {
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	if maxUnpacked <= 0 {
		maxUnpacked = DefaultMaxUnpacked
	}

	type outcome struct {
		text []byte
		err  error
	}
	done := make(chan outcome, 1)
	go func() {
		text, err := extract(pdfBytes, maxUnpacked)
		done <- outcome{text: text, err: err}
	}()

	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case got := <-done:
		return got.text, got.err
	case <-timer.C:
		return nil, ErrUnreadable
	}
}

func extract(pdfBytes []byte, maxUnpacked int64) (text []byte, err error) {
	defer func() {
		if recover() != nil {
			text, err = nil, ErrUnreadable
		}
	}()

	if extractDelay > 0 {
		time.Sleep(extractDelay)
	}

	reader, err := pdf.NewReader(bytes.NewReader(pdfBytes), int64(len(pdfBytes)))
	if err != nil {
		return nil, ErrUnreadable
	}
	if err := checkUnpacked(reader, maxUnpacked); err != nil {
		return nil, err
	}

	pages := reader.NumPage()
	if pages < 0 {
		return nil, ErrUnreadable
	}
	var parts []string
	for i := 1; i <= pages; i++ {
		page := reader.Page(i)
		if page.V.IsNull() {
			return nil, ErrUnreadable
		}
		raw, err := page.GetPlainText(nil)
		if err != nil {
			return nil, ErrUnreadable
		}
		part := strings.TrimSpace(raw)
		if part == "" {
			continue
		}
		parts = append(parts, part)
	}
	return []byte(strings.Join(parts, "\n\n")), nil
}

func checkUnpacked(reader *pdf.Reader, maxUnpacked int64) error {
	used := int64(0)
	visits := 0
	seen := map[objectKey]struct{}{}
	var walk func(v pdf.Value, depth int, parent objectKey) error
	walk = func(v pdf.Value, depth int, parent objectKey) error {
		if depth > maxWalkDepth {
			return ErrUnreadable
		}
		visits++
		if visits > maxWalkVisits {
			return ErrUnreadable
		}
		key := objectKeyOf(v)
		nextParent := parent
		if key.id != 0 && key != parent {
			if _, ok := seen[key]; ok {
				return nil
			}
			seen[key] = struct{}{}
			nextParent = key
		}
		switch v.Kind() {
		case pdf.Stream:
			if err := addStreamBytes(v, &used, maxUnpacked); err != nil {
				return err
			}
			for _, name := range v.Keys() {
				if name == "Parent" {
					continue
				}
				if err := walk(v.Key(name), depth+1, nextParent); err != nil {
					return err
				}
			}
		case pdf.Dict:
			for _, name := range v.Keys() {
				if name == "Parent" {
					continue
				}
				if err := walk(v.Key(name), depth+1, nextParent); err != nil {
					return err
				}
			}
		case pdf.Array:
			for i := 0; i < v.Len(); i++ {
				if err := walk(v.Index(i), depth+1, nextParent); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := walk(reader.Trailer(), 0, objectKey{}); err != nil {
		return ErrUnreadable
	}
	return nil
}

func addStreamBytes(v pdf.Value, used *int64, maxUnpacked int64) (err error) {
	defer func() {
		if recover() != nil {
			err = ErrUnreadable
		}
	}()
	rc := v.Reader()
	defer rc.Close()
	remain := maxUnpacked - *used
	if remain < 0 {
		return ErrUnreadable
	}
	n, copyErr := io.Copy(io.Discard, io.LimitReader(rc, remain+1))
	*used += n
	if *used > maxUnpacked {
		return ErrUnreadable
	}
	if copyErr != nil {
		return ErrUnreadable
	}
	return nil
}

type objectKey struct {
	id  uint32
	gen uint16
}

func objectKeyOf(v pdf.Value) objectKey {
	id, gen := objectRef(v)
	return objectKey{id: id, gen: gen}
}
