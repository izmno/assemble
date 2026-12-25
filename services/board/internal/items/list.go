package items

import (
	"context"
	"encoding/base64"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Izmno/assemble/pkg/item" // pragma: allowlist secret
)

const (
	msgLimit   = "limit must be an integer from 1 to 200"
	msgCursor  = "invalid cursor"
	msgQuery   = "q must be at most 200 characters"
	msgProject = "projectId must be a project id or none"
)

// Page is one item list. Next is nil on the last page and when the caller
// did not ask for a page.
type Page struct {
	Items []Item
	Next  *string
}

// Selection is a parsed list request. Limit is the most rows to return.
// BeforeAt zero means there is no cursor. Text empty means no text filter.
// MatchNumber is set when Text is the item's readable number.
type Selection struct {
	Filter
	Text        string
	Number      int64
	MatchNumber bool
	Statuses    []string
	Limit       int
	BeforeAt    time.Time
	BeforeSeq   uint64
	ProjectNone bool
	ProjectID   string
}

type position struct {
	at  time.Time
	seq uint64
}

// ListPage lists items for the query parameters. A nil parameter was omitted.
// With no limit and no cursor the result is the newest MaxList matching
// items and Next is nil.
func (s *Service) ListPage(ctx context.Context, stationID, q, status, limit, cursor, projectID *string) (Page, error) {
	sel, paging, err := parseQuery(stationID, q, status, limit, cursor, projectID)
	if err != nil {
		return Page{}, err
	}
	return s.page(ctx, sel, paging)
}

func (s *Service) page(ctx context.Context, sel Selection, paging bool) (Page, error) {
	size := sel.Limit
	if size < 1 || size > MaxList {
		size = MaxList
	}
	sel.Limit = size
	if paging {
		sel.Limit = size + 1
	}
	recs, err := s.store.List(ctx, sel)
	if err != nil {
		return Page{}, err
	}
	var next *string
	if paging && len(recs) > size {
		recs = recs[:size]
		encoded := encodeCursor(recs[len(recs)-1].CreatedAt, uint64(recs[len(recs)-1].Number))
		next = &encoded
	} else if len(recs) > size {
		recs = recs[:size]
	}
	named, err := s.named(ctx, recs)
	if err != nil {
		return Page{}, err
	}
	return Page{Items: named, Next: next}, nil
}

func parseQuery(stationID, q, status, limit, cursor, projectID *string) (Selection, bool, error) {
	filter, err := ParseFilter(stationID)
	if err != nil {
		return Selection{}, false, err
	}
	text, number, matchNumber, err := parseText(q)
	if err != nil {
		return Selection{}, false, err
	}
	statuses, err := parseStatuses(status)
	if err != nil {
		return Selection{}, false, err
	}
	pageSize, limitSet, err := parseLimit(limit)
	if err != nil {
		return Selection{}, false, err
	}
	pos, err := parseCursor(cursor)
	if err != nil {
		return Selection{}, false, err
	}
	projectNone, project, err := parseProjectID(projectID)
	if err != nil {
		return Selection{}, false, err
	}
	sel := Selection{
		Filter:      filter,
		Text:        text,
		Number:      number,
		MatchNumber: matchNumber,
		Statuses:    statuses,
		Limit:       pageSize,
		ProjectNone: projectNone,
		ProjectID:   project,
	}
	if pos != nil {
		sel.BeforeAt = pos.at
		sel.BeforeSeq = pos.seq
	}
	return sel, limitSet || pos != nil, nil
}

func parseProjectID(raw *string) (bool, string, error) {
	if raw == nil {
		return false, "", nil
	}
	if *raw == "none" {
		return true, "", nil
	}
	if canonicalUUID(*raw) {
		return false, strings.ToLower(*raw), nil
	}
	return false, "", &item.Invalid{Message: msgProject}
}

func parseText(raw *string) (string, int64, bool, error) {
	if raw == nil {
		return "", 0, false, nil
	}
	text := strings.TrimSpace(*raw)
	if text == "" {
		return "", 0, false, nil
	}
	if utf8.RuneCountInString(text) > 200 {
		return "", 0, false, &item.Invalid{Message: msgQuery}
	}
	number, ok := readableNumber(text)
	return text, number, ok, nil
}

func readableNumber(text string) (int64, bool) {
	if text == "" || len(text) > 19 || text[0] == '0' || !digitsOnly(text) {
		return 0, false
	}
	n, err := strconv.ParseInt(text, 10, 64)
	if err != nil || n <= 0 {
		return 0, false
	}
	return n, true
}

func parseStatuses(raw *string) ([]string, error) {
	if raw == nil {
		return nil, nil
	}
	parts := strings.Split(*raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if !knownStatus(part) {
			return nil, &item.Invalid{Message: "unknown status " + part}
		}
		out = append(out, part)
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

func knownStatus(status string) bool {
	switch status {
	case StatusInProgress, "inspecting", "awaiting_review", "changes_requested", "done", StatusRejected:
		return true
	default:
		return false
	}
}

func parseLimit(raw *string) (int, bool, error) {
	if raw == nil {
		return MaxList, false, nil
	}
	if *raw == "" || len(*raw) > 3 || !digitsOnly(*raw) {
		return 0, false, &item.Invalid{Message: msgLimit}
	}
	n, err := strconv.Atoi(*raw)
	if err != nil || n < 1 || n > MaxList {
		return 0, false, &item.Invalid{Message: msgLimit}
	}
	return n, true, nil
}

func parseCursor(raw *string) (*position, error) {
	if raw == nil {
		return nil, nil
	}
	pos, err := decodeCursor(*raw)
	if err != nil {
		return nil, err
	}
	return &pos, nil
}

func encodeCursor(at time.Time, seq uint64) string {
	at = at.UTC().Truncate(time.Microsecond)
	text := strconv.FormatInt(at.UnixMicro(), 10) + "." + strconv.FormatUint(seq, 10)
	return base64Encode(text)
}

func decodeCursor(raw string) (position, error) {
	invalid := &item.Invalid{Message: msgCursor}
	if raw == "" {
		return position{}, invalid
	}
	text, err := base64Decode(raw)
	if err != nil {
		return position{}, invalid
	}
	left, right, ok := strings.Cut(text, ".")
	if !ok || !digitsOnly(left) || !digitsOnly(right) {
		return position{}, invalid
	}
	micro, err := strconv.ParseUint(left, 10, 64)
	if err != nil || micro > math.MaxInt64 {
		return position{}, invalid
	}
	seq, err := strconv.ParseUint(right, 10, 64)
	if err != nil {
		return position{}, invalid
	}
	at := time.UnixMicro(int64(micro)).UTC()
	if at.Year() < 1970 || at.Year() > 9999 {
		return position{}, invalid
	}
	return position{at: at, seq: seq}, nil
}

func base64Encode(text string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(text))
}

func base64Decode(raw string) (string, error) {
	buf, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return "", err
	}
	return string(buf), nil
}
