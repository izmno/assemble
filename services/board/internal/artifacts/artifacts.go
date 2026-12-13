// Package artifacts stores one version of an item's artifact per submission.
//
// A version belongs to the item's current station. Submitting a version
// supersedes the current version at that station and sets the item to
// awaiting_review. The item accepts a version only while it is at a station
// and its status is in_progress or changes_requested.
package artifacts

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/Izmno/assemble/pkg/item"                      // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items" // pragma: allowlist secret
)

const (
	// TypeText is the only artifact type the board stores.
	TypeText = "text"
	// StatusCurrent is the version the station holds now.
	StatusCurrent = "current"
	// StatusSuperseded is a version replaced by a newer one.
	StatusSuperseded = "superseded"
	// StatusOutdated is a current version left behind when work is sent back.
	StatusOutdated = "outdated"
	// MaxContent is the most characters in content, counted in Unicode code points.
	MaxContent = 100000
	// MaxNote is the most characters in a note, counted in Unicode code points.
	MaxNote = 2000
	// MaxList is the most versions a list returns.
	MaxList = 500
)

// maxVersion is the largest version number the board stores.
const maxVersion = 4294967295

const (
	statusInProgress       = "in_progress"
	statusChangesRequested = "changes_requested"
)

// ErrItemNotFound means the item does not exist.
var ErrItemNotFound = errors.New("item not found")

// ErrNotFound means that version does not exist on the item at that station.
var ErrNotFound = errors.New("artifact not found")

// ErrUnknownUser means accounts has no user with that id.
var ErrUnknownUser = errors.New("unknown user")

// ErrNotAccepting means the item is not at a station in a status that takes an artifact.
var ErrNotAccepting = errors.New("item is not accepting an artifact")

// Artifact is a stored version with the submitter's display name.
// CreatedBy is that name at submit time. Note is nil when the version has none.
type Artifact struct {
	Version   int
	StationID string
	Type      string
	Status    string
	Content   string
	Note      *string
	CreatedBy string
	CreatedAt time.Time
}

// Input is a create request after JSON decoding. A nil Type means the field
// was omitted and defaults to text. A non-nil Type must be exactly text.
type Input struct {
	UserID  string
	Content string
	Type    *string
	Note    *string
}

// ItemState is an item row seen under the submit lock. StationID is nil in the Inbox.
type ItemState struct {
	ID        string
	StationID *string
	Status    string
}

// Record is a stored version. UserID is the accounts user id, not the display name.
type Record struct {
	ID        string
	ItemID    string
	StationID string
	Version   int
	Type      string
	Status    string
	Content   string
	Note      *string
	UserID    string
	CreatedAt time.Time
}

// Store is the persistence used by Service.
// ItemExists is false when the item is missing.
// List returns every station's versions, newest first, at most MaxList,
// without content. Rows that share CreatedAt are in reverse insertion order.
// Get returns one version, including content. A missing version is ErrNotFound.
// Submit runs build inside a transaction that locks the item. latest is the
// highest version at the item's station, or 0 when it has no station or no
// versions. An error from build is returned unchanged and nothing is stored.
type Store interface {
	ItemExists(ctx context.Context, id string) (bool, error)
	List(ctx context.Context, itemID string) ([]Record, error)
	Get(ctx context.Context, itemID, stationID string, version int) (Record, error)
	Submit(ctx context.Context, itemID string, build func(ItemState, int) (Record, error)) (Record, error)
}

// Service submits artifact versions and reads them back.
type Service struct {
	store Store
	users items.Users
	now   func() time.Time
}

// New returns a service that reads the current time and mints UUIDs.
func New(store Store, users items.Users) *Service {
	return &Service{
		store: store,
		users: users,
		now:   func() time.Time { return time.Now().UTC() },
	}
}

// SetClock overrides the clock used for createdAt. Tests use it to pin time.
func (s *Service) SetClock(now func() time.Time) {
	if now != nil {
		s.now = now
	}
}

// Create stores the next artifact version. Checks run in order: fields, the
// item exists, the user exists, then the item's station and status under the
// row lock. An unknown item is ErrItemNotFound. An unknown user is
// ErrUnknownUser. An item that is not accepting a version is ErrNotAccepting.
// A bad field is *item.Invalid.
func (s *Service) Create(ctx context.Context, itemID string, in Input) (Artifact, error) {
	norm, err := normalize(in)
	if err != nil {
		return Artifact{}, err
	}
	ok, err := s.store.ItemExists(ctx, itemID)
	if err != nil {
		return Artifact{}, err
	}
	if !ok {
		return Artifact{}, ErrItemNotFound
	}
	names, err := s.users.DisplayNames(ctx, []string{norm.userID})
	if err != nil {
		return Artifact{}, err
	}
	name, ok := names[norm.userID]
	if !ok {
		return Artifact{}, ErrUnknownUser
	}
	rec, err := s.store.Submit(ctx, itemID, func(state ItemState, latest int) (Record, error) {
		if !accepting(state) {
			return Record{}, ErrNotAccepting
		}
		return Record{
			ID:        uuid.NewString(),
			ItemID:    state.ID,
			StationID: *state.StationID,
			Version:   latest + 1,
			Type:      norm.typ,
			Status:    StatusCurrent,
			Content:   norm.content,
			Note:      norm.note,
			UserID:    norm.userID,
			CreatedAt: s.now().UTC().Truncate(time.Microsecond),
		}, nil
	})
	if err != nil {
		return Artifact{}, err
	}
	return toArtifact(rec, name), nil
}

// List returns versions from every station of the item, newest first, at
// most MaxList. Content is empty. An unknown item is ErrItemNotFound.
// CreatedBy is the submitter's display name, or empty when accounts no
// longer knows the user. An item with no versions does not call accounts.
func (s *Service) List(ctx context.Context, itemID string) ([]Artifact, error) {
	if err := s.ensureItem(ctx, itemID); err != nil {
		return nil, err
	}
	recs, err := s.store.List(ctx, itemID)
	if err != nil {
		return nil, err
	}
	if len(recs) > MaxList {
		recs = recs[:MaxList]
	}
	return s.withNames(ctx, recs)
}

// Get returns one version and its content. stationID must be a canonical
// UUID, stored and compared in lowercase. version must be from 1 through
// 4294967295. Those checks run before the item is read. An unknown item is
// ErrItemNotFound. A missing version is ErrNotFound. Any status is returned.
// CreatedBy is the submitter's display name, or empty when accounts no
// longer knows the user.
func (s *Service) Get(ctx context.Context, itemID, stationID string, version int) (Artifact, error) {
	stationID, err := canonicalStation(stationID)
	if err != nil {
		return Artifact{}, err
	}
	if version < 1 || version > maxVersion {
		return Artifact{}, &item.Invalid{Message: "version must be a positive integer"}
	}
	if err := s.ensureItem(ctx, itemID); err != nil {
		return Artifact{}, err
	}
	rec, err := s.store.Get(ctx, itemID, stationID, version)
	if err != nil {
		return Artifact{}, err
	}
	named, err := s.withNames(ctx, []Record{rec})
	if err != nil {
		return Artifact{}, err
	}
	return named[0], nil
}

func (s *Service) ensureItem(ctx context.Context, itemID string) error {
	ok, err := s.store.ItemExists(ctx, itemID)
	if err != nil {
		return err
	}
	if !ok {
		return ErrItemNotFound
	}
	return nil
}

func (s *Service) withNames(ctx context.Context, recs []Record) ([]Artifact, error) {
	out := make([]Artifact, 0, len(recs))
	if len(recs) == 0 {
		return out, nil
	}
	seen := make(map[string]struct{}, len(recs))
	var ids []string
	for _, rec := range recs {
		if _, ok := seen[rec.UserID]; ok {
			continue
		}
		seen[rec.UserID] = struct{}{}
		ids = append(ids, rec.UserID)
	}
	names, err := s.users.DisplayNames(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, rec := range recs {
		out = append(out, toArtifact(rec, names[rec.UserID]))
	}
	return out, nil
}

func canonicalStation(raw string) (string, error) {
	if !canonicalUUID(raw) {
		return "", &item.Invalid{Message: "stationId must be a station id"}
	}
	return strings.ToLower(raw), nil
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

func accepting(state ItemState) bool {
	if state.StationID == nil {
		return false
	}
	switch state.Status {
	case statusInProgress, statusChangesRequested:
		return true
	default:
		return false
	}
}

type normalized struct {
	userID  string
	content string
	typ     string
	note    *string
}

func normalize(in Input) (normalized, error) {
	if in.UserID == "" {
		return normalized{}, &item.Invalid{Message: "user is required"}
	}
	if strings.TrimSpace(in.Content) == "" {
		return normalized{}, &item.Invalid{Message: "content is required"}
	}
	if utf8.RuneCountInString(in.Content) > MaxContent {
		return normalized{}, &item.Invalid{Message: "content must be at most 100000 characters"}
	}
	note, err := noteOf(in.Note)
	if err != nil {
		return normalized{}, err
	}
	typ, err := typeOf(in.Type)
	if err != nil {
		return normalized{}, err
	}
	return normalized{userID: in.UserID, content: in.Content, typ: typ, note: note}, nil
}

func noteOf(raw *string) (*string, error) {
	if raw == nil {
		return nil, nil
	}
	trimmed := strings.TrimSpace(*raw)
	if trimmed == "" {
		return nil, nil
	}
	if utf8.RuneCountInString(trimmed) > MaxNote {
		return nil, &item.Invalid{Message: "note must be at most 2000 characters"}
	}
	return &trimmed, nil
}

func typeOf(raw *string) (string, error) {
	if raw == nil {
		return TypeText, nil
	}
	if *raw != TypeText {
		return "", &item.Invalid{Message: "type must be text"}
	}
	return TypeText, nil
}

func toArtifact(rec Record, name string) Artifact {
	return Artifact{
		Version:   rec.Version,
		StationID: rec.StationID,
		Type:      rec.Type,
		Status:    rec.Status,
		Content:   rec.Content,
		Note:      rec.Note,
		CreatedBy: name,
		CreatedAt: rec.CreatedAt,
	}
}
