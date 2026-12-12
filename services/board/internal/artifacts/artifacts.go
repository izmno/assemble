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
)

const (
	statusInProgress       = "in_progress"
	statusChangesRequested = "changes_requested"
)

// ErrItemNotFound means the item does not exist.
var ErrItemNotFound = errors.New("item not found")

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
// Submit runs build inside a transaction that locks the item. latest is the
// highest version at the item's station, or 0 when it has no station or no
// versions. An error from build is returned unchanged and nothing is stored.
type Store interface {
	ItemExists(ctx context.Context, id string) (bool, error)
	Submit(ctx context.Context, itemID string, build func(ItemState, int) (Record, error)) (Record, error)
}

// Service submits artifact versions.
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
