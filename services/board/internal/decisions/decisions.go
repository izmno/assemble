// Package decisions lists review decisions recorded on the board.
//
// The list is newest first and read-only. It reads the decisions already
// stored by the review route and asks accounts for the deciders' display
// names, once per page. Public decision words match that route: approve,
// request_changes, and send_back.
package decisions

import (
	"context"
	"encoding/base64"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Izmno/assemble/pkg/item" // pragma: allowlist secret
)

const (
	// DecisionApprove is the public word for an approval.
	DecisionApprove = "approve"
	// DecisionRequestChanges is the public word for a request for changes.
	DecisionRequestChanges = "request_changes"
	// DecisionSendBack is the public word for a send-back.
	DecisionSendBack = "send_back"
	// PageSize is the most decisions one response contains.
	PageSize = 100
)

const (
	storedApproved         = "approved"
	storedChangesRequested = "changes_requested"
	storedSentBack         = "sent_back"

	msgItem     = "itemId must be an item id"
	msgDecision = "decision must be approve, request_changes or send_back"
	msgSince    = "since must be an RFC 3339 timestamp"
	msgCursor   = "cursor is not valid"
)

// Record is one stored decision row.
// Decision is the stored word. TargetStationID is set only for a send-back.
// Comment is nil when none was given. DecidedBy is an accounts user id.
type Record struct {
	ItemID          string
	StationID       string
	ArtifactVersion int
	Decision        string
	TargetStationID *string
	Comment         *string
	DecidedBy       string
	At              time.Time
	Seq             uint64
}

// Decision is one recorded decision in the review vocabulary.
// TargetStationID is nil unless Decision is send_back. ArtifactVersion is
// the version the decision was made on. DecidedBy is the decider's current
// display name, or empty when accounts no longer knows the user.
type Decision struct {
	ItemID          string
	Decision        string
	StationID       string
	TargetStationID *string
	ArtifactVersion int
	Comment         *string
	DecidedBy       string
	At              time.Time
}

// Page is one list response. Next is nil on the last page.
type Page struct {
	Decisions []Decision
	Next      *string
}

// Filter selects stored rows. ItemID is a lowercase item id, or empty for
// every item. Decision is the stored word, or empty for every decision.
// Since is inclusive; the zero time means no lower bound. All set fields
// apply together.
type Filter struct {
	ItemID   string
	Decision string
	Since    time.Time
}

// Cursor is a position in the list. The next page is strictly older.
type Cursor struct {
	At  time.Time
	Seq uint64
}

// Query holds the raw list parameters. A nil field means it was omitted.
type Query struct {
	ItemID   *string
	Decision *string
	Since    *string
	Cursor   *string
}

// Store lists decision rows. beforeAt nil means there is no cursor.
// limit is the most rows to return; the list asks for one more than a page.
type Store interface {
	List(ctx context.Context, f Filter, beforeAt *time.Time, beforeSeq uint64, limit int) ([]Record, error)
}

// Users resolves accounts user ids to display names. An unknown id is absent.
type Users interface {
	DisplayNames(ctx context.Context, ids []string) (map[string]string, error)
}

// Service lists recorded decisions.
type Service struct {
	store Store
	users Users
}

// New returns a service that lists through store and names deciders
// through users.
func New(store Store, users Users) *Service {
	return &Service{store: store, users: users}
}

// List returns one page of decisions, newest first. A bad parameter is
// *item.Invalid.
func (s *Service) List(ctx context.Context, q Query) (Page, error) {
	f, cur, err := ParseQuery(q.ItemID, q.Decision, q.Since, q.Cursor)
	if err != nil {
		return Page{}, err
	}
	var beforeAt *time.Time
	var beforeSeq uint64
	if cur != nil {
		beforeAt = &cur.At
		beforeSeq = cur.Seq
	}
	recs, err := s.store.List(ctx, f, beforeAt, beforeSeq, PageSize+1)
	if err != nil {
		return Page{}, err
	}
	var next *string
	if len(recs) > PageSize {
		recs = recs[:PageSize]
		encoded := encodeCursor(recs[len(recs)-1].At, recs[len(recs)-1].Seq)
		next = &encoded
	}
	names, err := s.names(ctx, recs)
	if err != nil {
		return Page{}, err
	}
	out := make([]Decision, 0, len(recs))
	for _, rec := range recs {
		out = append(out, toDecision(rec, names))
	}
	return Page{Decisions: out, Next: next}, nil
}

// names asks accounts once for every distinct decider on the page. An
// empty page makes no call.
func (s *Service) names(ctx context.Context, recs []Record) (map[string]string, error) {
	if len(recs) == 0 {
		return nil, nil
	}
	seen := make(map[string]bool, len(recs))
	ids := make([]string, 0, len(recs))
	for _, rec := range recs {
		if !seen[rec.DecidedBy] {
			seen[rec.DecidedBy] = true
			ids = append(ids, rec.DecidedBy)
		}
	}
	return s.users.DisplayNames(ctx, ids)
}

// ParseQuery checks the raw parameters. itemID, decision and since nil mean
// no filter. cursor nil means the first page. An empty value is invalid.
func ParseQuery(itemID, decision, since, cursor *string) (Filter, *Cursor, error) {
	id, err := parseItemID(itemID)
	if err != nil {
		return Filter{}, nil, err
	}
	stored, err := parseDecision(decision)
	if err != nil {
		return Filter{}, nil, err
	}
	lower, err := parseSince(since)
	if err != nil {
		return Filter{}, nil, err
	}
	pos, err := parseCursor(cursor)
	if err != nil {
		return Filter{}, nil, err
	}
	return Filter{ItemID: id, Decision: stored, Since: lower}, pos, nil
}

// parseItemID accepts a canonical UUID (36 characters, in either case) and
// returns it in lowercase, the form item ids are stored in.
func parseItemID(raw *string) (string, error) {
	if raw == nil {
		return "", nil
	}
	if _, err := uuid.Parse(*raw); err != nil || len(*raw) != 36 {
		return "", &item.Invalid{Message: msgItem}
	}
	return strings.ToLower(*raw), nil
}

func parseDecision(raw *string) (string, error) {
	if raw == nil {
		return "", nil
	}
	switch *raw {
	case DecisionApprove:
		return storedApproved, nil
	case DecisionRequestChanges:
		return storedChangesRequested, nil
	case DecisionSendBack:
		return storedSentBack, nil
	default:
		return "", &item.Invalid{Message: msgDecision}
	}
}

func parseSince(raw *string) (time.Time, error) {
	if raw == nil {
		return time.Time{}, nil
	}
	if *raw == "" {
		return time.Time{}, &item.Invalid{Message: msgSince}
	}
	parsed, err := time.Parse(time.RFC3339Nano, *raw)
	if err != nil {
		return time.Time{}, &item.Invalid{Message: msgSince}
	}
	parsed = parsed.UTC().Truncate(time.Microsecond)
	if y := parsed.Year(); y < 1000 || y > 9999 {
		return time.Time{}, &item.Invalid{Message: msgSince}
	}
	return parsed, nil
}

func parseCursor(raw *string) (*Cursor, error) {
	if raw == nil {
		return nil, nil
	}
	at, seq, err := decodeCursor(*raw)
	if err != nil {
		return nil, err
	}
	return &Cursor{At: at, Seq: seq}, nil
}

func encodeCursor(at time.Time, seq uint64) string {
	at = at.UTC().Truncate(time.Microsecond)
	text := strconv.FormatInt(at.UnixMicro(), 10) + "." + strconv.FormatUint(seq, 10)
	return base64.RawURLEncoding.EncodeToString([]byte(text))
}

func decodeCursor(raw string) (time.Time, uint64, error) {
	invalid := &item.Invalid{Message: msgCursor}
	if raw == "" {
		return time.Time{}, 0, invalid
	}
	buf, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return time.Time{}, 0, invalid
	}
	left, right, ok := strings.Cut(string(buf), ".")
	if !ok || strings.Contains(right, ".") || !digits(left) || !digits(right) {
		return time.Time{}, 0, invalid
	}
	micro, err := strconv.ParseUint(left, 10, 64)
	if err != nil || micro > math.MaxInt64 {
		return time.Time{}, 0, invalid
	}
	seq, err := strconv.ParseUint(right, 10, 64)
	if err != nil {
		return time.Time{}, 0, invalid
	}
	at := time.UnixMicro(int64(micro)).UTC()
	if at.Year() < 1970 || at.Year() > 9999 {
		return time.Time{}, 0, invalid
	}
	return at, seq, nil
}

func digits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func publicDecision(stored string) string {
	switch stored {
	case storedApproved:
		return DecisionApprove
	case storedChangesRequested:
		return DecisionRequestChanges
	case storedSentBack:
		return DecisionSendBack
	default:
		return stored
	}
}

// toDecision maps a row. A decider missing from names gets an empty name.
func toDecision(rec Record, names map[string]string) Decision {
	out := Decision{
		ItemID:          rec.ItemID,
		Decision:        publicDecision(rec.Decision),
		StationID:       rec.StationID,
		ArtifactVersion: rec.ArtifactVersion,
		DecidedBy:       names[rec.DecidedBy],
		At:              rec.At.UTC().Truncate(time.Microsecond),
	}
	if rec.Comment != nil {
		comment := *rec.Comment
		out.Comment = &comment
	}
	if rec.Decision == storedSentBack && rec.TargetStationID != nil {
		target := *rec.TargetStationID
		out.TargetStationID = &target
	}
	return out
}
