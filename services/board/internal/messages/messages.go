// Package messages is the append-only conversation on a board item.
//
// Each item has one conversation per station and one for the Inbox.
// A comment or question joins the item's current station. An answer stays
// on the station of the question it replies to. A question is resolved
// when at least one answer points at it.
package messages

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

const maxBodyRunes = 10000

// Kinds of message.
const (
	KindComment  = "comment"
	KindQuestion = "question"
	KindAnswer   = "answer"
)

// Roles of the author.
const (
	RoleHuman     = "human"
	RoleBuilder   = "builder"
	RoleInspector = "inspector"
)

// ErrNotFound means the item does not exist.
var ErrNotFound = errors.New("not found")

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

// Message is one entry in a conversation. CreatedBy is the accounts user
// id. Author is that user's display name at read time, or empty when
// accounts no longer knows the user. StationID is nil in the Inbox.
type Message struct {
	ID        string
	ItemID    string
	StationID *string
	Kind      string
	Role      string
	CreatedBy string
	Author    string
	Body      string
	ReplyTo   *string
	Resolved  bool
	CreatedAt time.Time
}

// Input is a create request after JSON decoding.
type Input struct {
	Kind      string
	Role      string
	CreatedBy string
	Body      string
	ReplyTo   *string
}

// Record is a stored row. HasReply is true when some message points at
// this one. CreatedBy is the accounts user id, not the display name.
type Record struct {
	ID        string
	ItemID    string
	StationID *string
	Kind      string
	Role      string
	CreatedBy string
	Body      string
	ReplyTo   *string
	HasReply  bool
	CreatedAt time.Time
}

// Placement is where an item currently sits. StationID is nil in the Inbox.
type Placement struct {
	ID        string
	StationID *string
}

// Store is the persistence used by Service.
// ListInbox and ListStation return messages oldest first.
// GetItemPlacement and Get return sql.ErrNoRows when the row is missing.
type Store interface {
	GetItemPlacement(ctx context.Context, itemID string) (Placement, error)
	Get(ctx context.Context, id string) (Record, error)
	Insert(ctx context.Context, rec Record) error
	ListInbox(ctx context.Context, itemID string) ([]Record, error)
	ListStation(ctx context.Context, itemID, stationID string) ([]Record, error)
}

// Users resolves accounts user ids to display names. An unknown id is
// absent from the map.
type Users interface {
	DisplayNames(ctx context.Context, ids []string) (map[string]string, error)
}

// Service creates and lists messages.
type Service struct {
	store Store
	users Users
	now   func() time.Time
	ids   func() string
}

// New returns a service that reads the current time and mints UUIDs.
func New(store Store, users Users) *Service {
	return &Service{
		store: store,
		users: users,
		now:   func() time.Time { return time.Now().UTC() },
		ids:   uuid.NewString,
	}
}

// SetClock overrides the clock used for createdAt. Tests use it to pin time.
func (s *Service) SetClock(now func() time.Time) {
	if now != nil {
		s.now = now
	}
}

// Create appends a message. Checks run in order: fields, the item exists,
// the author exists, then the reply rules for an answer. An unknown item
// is ErrNotFound. Any other rejection is *Invalid.
func (s *Service) Create(ctx context.Context, itemID string, in Input) (Message, error) {
	norm, err := normalize(in)
	if err != nil {
		return Message{}, err
	}
	place, err := s.placement(ctx, itemID)
	if err != nil {
		return Message{}, err
	}
	name, err := s.author(ctx, norm.createdBy)
	if err != nil {
		return Message{}, err
	}
	stationID, err := s.stationFor(ctx, place, norm)
	if err != nil {
		return Message{}, err
	}
	rec := Record{
		ID:        s.ids(),
		ItemID:    place.ID,
		StationID: stationID,
		Kind:      norm.kind,
		Role:      norm.role,
		CreatedBy: norm.createdBy,
		Body:      norm.body,
		ReplyTo:   norm.replyTo,
		CreatedAt: s.now().UTC().Truncate(time.Microsecond),
	}
	if err := s.store.Insert(ctx, rec); err != nil {
		return Message{}, err
	}
	return toMessage(rec, name), nil
}

// List returns one conversation, oldest first.
// A nil stationID uses the item's current station. "inbox" is the Inbox.
// A canonical UUID is that station, compared in lowercase. Anything else
// is *Invalid. An unknown item is ErrNotFound.
func (s *Service) List(ctx context.Context, itemID string, stationID *string) ([]Message, error) {
	query, err := parseStation(stationID)
	if err != nil {
		return nil, err
	}
	place, err := s.placement(ctx, itemID)
	if err != nil {
		return nil, err
	}
	recs, err := s.list(ctx, place, query)
	if err != nil {
		return nil, err
	}
	out := make([]Message, 0, len(recs))
	if len(recs) == 0 {
		return out, nil
	}
	names, err := s.users.DisplayNames(ctx, authorIDs(recs))
	if err != nil {
		return nil, err
	}
	for _, rec := range recs {
		out = append(out, toMessage(rec, names[rec.CreatedBy]))
	}
	return out, nil
}

func (s *Service) placement(ctx context.Context, itemID string) (Placement, error) {
	place, err := s.store.GetItemPlacement(ctx, itemID)
	if errors.Is(err, sql.ErrNoRows) {
		return Placement{}, ErrNotFound
	}
	if err != nil {
		return Placement{}, err
	}
	return place, nil
}

func (s *Service) author(ctx context.Context, userID string) (string, error) {
	names, err := s.users.DisplayNames(ctx, []string{userID})
	if err != nil {
		return "", err
	}
	name, ok := names[userID]
	if !ok {
		return "", &Invalid{Message: "unknown user"}
	}
	return name, nil
}

func (s *Service) stationFor(ctx context.Context, place Placement, norm normalized) (*string, error) {
	if norm.kind != KindAnswer {
		return cloneString(place.StationID), nil
	}
	parent, err := s.store.Get(ctx, *norm.replyTo)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, &Invalid{Message: "replyTo must be a question on this item"}
		}
		return nil, err
	}
	if parent.ItemID != place.ID || parent.Kind != KindQuestion {
		return nil, &Invalid{Message: "replyTo must be a question on this item"}
	}
	return cloneString(parent.StationID), nil
}

func (s *Service) list(ctx context.Context, place Placement, query stationQuery) ([]Record, error) {
	if query.inbox || (query.current && place.StationID == nil) {
		return s.store.ListInbox(ctx, place.ID)
	}
	stationID := query.stationID
	if query.current {
		stationID = *place.StationID
	}
	return s.store.ListStation(ctx, place.ID, stationID)
}

type normalized struct {
	kind      string
	role      string
	createdBy string
	body      string
	replyTo   *string
}

func normalize(in Input) (normalized, error) {
	if !validKind(in.Kind) {
		return normalized{}, &Invalid{Message: "kind must be comment, question, or answer"}
	}
	if !validRole(in.Role) {
		return normalized{}, &Invalid{Message: "role must be human, builder, or inspector"}
	}
	body := strings.TrimSpace(in.Body)
	if body == "" {
		return normalized{}, &Invalid{Message: "body is required"}
	}
	if utf8.RuneCountInString(body) > maxBodyRunes {
		return normalized{}, &Invalid{Message: "body must be at most 10000 characters"}
	}
	if !canonicalUUID(in.CreatedBy) {
		return normalized{}, &Invalid{Message: "createdBy must be a user id"}
	}
	reply, err := replyTo(in.Kind, in.ReplyTo)
	if err != nil {
		return normalized{}, err
	}
	return normalized{
		kind:      in.Kind,
		role:      in.Role,
		createdBy: strings.ToLower(in.CreatedBy),
		body:      body,
		replyTo:   reply,
	}, nil
}

func replyTo(kind string, raw *string) (*string, error) {
	if kind != KindAnswer {
		if raw != nil {
			return nil, &Invalid{Message: "replyTo is only allowed on an answer"}
		}
		return nil, nil
	}
	if raw == nil {
		return nil, &Invalid{Message: "replyTo is required"}
	}
	if !canonicalUUID(*raw) {
		return nil, &Invalid{Message: "replyTo must be a question id"}
	}
	id := strings.ToLower(*raw)
	return &id, nil
}

func validKind(kind string) bool {
	switch kind {
	case KindComment, KindQuestion, KindAnswer:
		return true
	default:
		return false
	}
}

func validRole(role string) bool {
	switch role {
	case RoleHuman, RoleBuilder, RoleInspector:
		return true
	default:
		return false
	}
}

type stationQuery struct {
	current   bool
	inbox     bool
	stationID string
}

func parseStation(raw *string) (stationQuery, error) {
	if raw == nil {
		return stationQuery{current: true}, nil
	}
	if *raw == "inbox" {
		return stationQuery{inbox: true}, nil
	}
	if canonicalUUID(*raw) {
		return stationQuery{stationID: strings.ToLower(*raw)}, nil
	}
	return stationQuery{}, &Invalid{Message: "stationId must be a station id or inbox"}
}

func canonicalUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if s[i] != '-' {
				return false
			}
			continue
		}
		if !hexDigit(s[i]) {
			return false
		}
	}
	return true
}

func hexDigit(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

func authorIDs(recs []Record) []string {
	seen := make(map[string]struct{}, len(recs))
	var ids []string
	for _, rec := range recs {
		if _, ok := seen[rec.CreatedBy]; ok {
			continue
		}
		seen[rec.CreatedBy] = struct{}{}
		ids = append(ids, rec.CreatedBy)
	}
	return ids
}

func toMessage(rec Record, author string) Message {
	return Message{
		ID:        rec.ID,
		ItemID:    rec.ItemID,
		StationID: rec.StationID,
		Kind:      rec.Kind,
		Role:      rec.Role,
		CreatedBy: rec.CreatedBy,
		Author:    author,
		Body:      rec.Body,
		ReplyTo:   rec.ReplyTo,
		Resolved:  rec.Kind == KindQuestion && rec.HasReply,
		CreatedAt: rec.CreatedAt,
	}
}

func cloneString(s *string) *string {
	if s == nil {
		return nil
	}
	v := *s
	return &v
}
