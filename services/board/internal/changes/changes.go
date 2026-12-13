// Package changes is the board change feed. Entries carry ids only.
package changes

import (
	"context"
	"errors"
	"math"
	"strconv"
	"time"
)

const (
	// KindItemChanged is an entry for an item write.
	KindItemChanged = "item.changed"
	// KindMessageCreated is an entry for a stored message.
	KindMessageCreated = "message.created"

	defaultLimit = 200
	maxLimit     = 500
)

var (
	// ErrInvalid means after or limit is not permitted.
	ErrInvalid = errors.New("invalid request")
	// ErrCursorExpired means after is below the retention watermark.
	ErrCursorExpired = errors.New("cursor expired")
)

// Entry is one change. StationID is nil for the Inbox.
type Entry struct {
	Seq       int64
	Kind      string
	ItemID    string
	StationID *string
	At        time.Time
}

// Page is one feed response. Next is the seq the caller passes as after.
type Page struct {
	Changes []Entry
	Next    int64
}

// Store lists entries after retention has run.
// Latest is the highest remaining seq, or the retention watermark when none remain.
type Store interface {
	Read(ctx context.Context, after int64, limit int, now time.Time) (watermark int64, entries []Entry, err error)
	Latest(ctx context.Context, now time.Time) (int64, error)
}

// Service reads the change feed.
type Service struct {
	store Store
	now   func() time.Time
}

// New returns a service that reads the current time.
func New(store Store) *Service {
	return &Service{store: store, now: func() time.Time { return time.Now().UTC() }}
}

// SetClock overrides the clock used for retention. Tests use it.
func (s *Service) SetClock(now func() time.Time) {
	if now != nil {
		s.now = now
	}
}

// List returns entries with seq greater than after. A nil after means 0 and a nil limit means 200.
// after=latest returns an empty page whose next is the current end of the feed.
func (s *Service) List(ctx context.Context, after, limit *string) (Page, error) {
	if after != nil && *after == "latest" {
		if _, err := parseBound(limit, 1, maxLimit, defaultLimit); err != nil {
			return Page{}, err
		}
		end, err := s.store.Latest(ctx, s.now().UTC())
		if err != nil {
			return Page{}, err
		}
		return Page{Changes: []Entry{}, Next: end}, nil
	}
	a, n, err := parseQuery(after, limit)
	if err != nil {
		return Page{}, err
	}
	wm, rows, err := s.store.Read(ctx, a, n, s.now().UTC())
	if err != nil {
		return Page{}, err
	}
	if a < wm {
		return Page{}, ErrCursorExpired
	}
	next := a
	if len(rows) > 0 {
		next = rows[len(rows)-1].Seq
	}
	if rows == nil {
		rows = []Entry{}
	}
	return Page{Changes: rows, Next: next}, nil
}

func parseQuery(after, limit *string) (int64, int, error) {
	a, err := parseBound(after, 0, math.MaxInt64, 0)
	if err != nil {
		return 0, 0, err
	}
	n, err := parseBound(limit, 1, maxLimit, defaultLimit)
	if err != nil {
		return 0, 0, err
	}
	return a, int(n), nil
}

func parseBound(raw *string, low, high, fallback int64) (int64, error) {
	if raw == nil {
		return fallback, nil
	}
	if *raw == "" || !digits(*raw) {
		return 0, ErrInvalid
	}
	n, err := strconv.ParseInt(*raw, 10, 64)
	if err != nil || n < low || n > high {
		return 0, ErrInvalid
	}
	return n, nil
}

func digits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return s != ""
}
