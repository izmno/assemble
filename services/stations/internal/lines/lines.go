package lines

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

const (
	// MaxName is the longest name, counted after trimming.
	MaxName = 64
	// MaxLines is the most lines the service stores.
	MaxLines = 20
	// FirstID is the stable id of the first line.
	FirstID = "6f1c2a90-4b8e-4d31-9c7a-1e5d8f0a2b46"
	// FirstName is the name given to the first line by the migration.
	FirstName = "Main line"
)

var (
	// ErrNameTaken means another line already has that name, ignoring case.
	ErrNameTaken = errors.New("name taken")
	// ErrInvalid is a failed field check. The concrete type is *Invalid.
	ErrInvalid = errors.New("invalid")
	// ErrNotFound means the line id is not stored.
	ErrNotFound = errors.New("not found")
)

// Patch is a partial edit of one line. HasName reports whether name was sent.
type Patch struct {
	Name    *string
	HasName bool
}

// Invalid is a field check the caller can show to the user.
type Invalid struct {
	Message string
}

func (e *Invalid) Error() string {
	if e == nil || e.Message == "" {
		return "invalid request"
	}
	return e.Message
}

func (e *Invalid) Unwrap() error { return ErrInvalid }

// Line is one stored assembly line.
type Line struct {
	ID        string
	Name      string
	CreatedAt time.Time
	First     bool
	Seq       int
}

// Store is the persistence used by Service.
type Store interface {
	// Create stores rec. When 20 lines are already stored it returns
	// *Invalid, even if the name is taken. A taken name is ErrNameTaken.
	Create(ctx context.Context, rec Line) error
	// List returns every line: the first line, then the others in the
	// order they were added.
	List(ctx context.Context) ([]Line, error)
	// Update applies in to the line with id. A missing id is ErrNotFound.
	// A taken name is ErrNameTaken. An empty change returns the line as
	// it is. Concurrent updates of the same line both succeed, and the
	// stored name is whichever was stored last.
	Update(ctx context.Context, id string, in Patch) (Line, error)
}

// Copier stores a new line and copies the stations of sourceID onto it.
// The 20-line limit and a taken name match Create. An unknown source is
// *Invalid. A failure stores neither the new line nor any copied station.
type Copier interface {
	CopyLine(ctx context.Context, rec Line, sourceID string) error
}

// Service lists, adds, copies, and renames lines.
type Service struct {
	store Store
	copy  Copier
	now   func() time.Time
}

// New returns a service that reads the current time. When store also
// copies stations, CreateFrom uses that copier.
func New(store Store) *Service {
	s := &Service{store: store, now: func() time.Time { return time.Now().UTC().Truncate(time.Microsecond) }}
	if c, ok := store.(Copier); ok {
		s.copy = c
	}
	return s
}

// SetCopier sets the store used when a line is added as a copy.
func (s *Service) SetCopier(copier Copier) {
	s.copy = copier
}

// SetClock replaces the clock. Tests use it to fix createdAt.
func (s *Service) SetClock(now func() time.Time) {
	s.now = now
}

// Create stores a line with a trimmed name.
func (s *Service) Create(ctx context.Context, name string) (Line, error) {
	trimmed, err := normalizeName(name)
	if err != nil {
		return Line{}, err
	}
	rec := Line{
		ID:        uuid.NewString(),
		Name:      trimmed,
		CreatedAt: s.now().UTC().Truncate(time.Microsecond),
	}
	if err := s.store.Create(ctx, rec); err != nil {
		return Line{}, err
	}
	return rec, nil
}

// CreateFrom stores a line as a copy of sourceID. Name rules match Create.
// An unknown source is *Invalid, and nothing is stored.
func (s *Service) CreateFrom(ctx context.Context, name, sourceID string) (Line, error) {
	trimmed, err := normalizeName(name)
	if err != nil {
		return Line{}, err
	}
	if sourceID == "" {
		return Line{}, &Invalid{Message: "invalid request"}
	}
	if s.copy == nil {
		return Line{}, errors.New("copy is not configured")
	}
	rec := Line{
		ID:        uuid.NewString(),
		Name:      trimmed,
		CreatedAt: s.now().UTC().Truncate(time.Microsecond),
	}
	if err := s.copy.CopyLine(ctx, rec, sourceID); err != nil {
		return Line{}, err
	}
	return rec, nil
}

// List returns the first line, then the other lines in creation order.
func (s *Service) List(ctx context.Context) ([]Line, error) {
	list, err := s.store.List(ctx)
	if err != nil {
		return nil, err
	}
	if list == nil {
		list = []Line{}
	}
	return list, nil
}

// Update changes a line's name. An omitted name leaves the line as it is.
// Name rules are checked before the id, so an invalid name is invalid even
// when the line is unknown. A malformed id is invalid. An unknown id is
// ErrNotFound.
func (s *Service) Update(ctx context.Context, id string, in Patch) (Line, error) {
	next, err := cleanPatch(in)
	if err != nil {
		return Line{}, err
	}
	canon, err := canonicalID(id)
	if err != nil {
		return Line{}, err
	}
	return s.store.Update(ctx, canon, next)
}

func normalizeName(name string) (string, error) {
	trimmed := strings.TrimSpace(name)
	n := utf8.RuneCountInString(trimmed)
	if n < 1 || n > MaxName {
		return "", &Invalid{Message: "invalid request"}
	}
	return trimmed, nil
}

func cleanPatch(in Patch) (Patch, error) {
	out := Patch{HasName: in.HasName}
	if !in.HasName {
		return out, nil
	}
	if in.Name == nil {
		return Patch{}, &Invalid{Message: "invalid request"}
	}
	trimmed, err := normalizeName(*in.Name)
	if err != nil {
		return Patch{}, err
	}
	out.Name = &trimmed
	return out, nil
}

func canonicalID(id string) (string, error) {
	if len(id) != 36 {
		return "", &Invalid{Message: "invalid request"}
	}
	parsed, err := uuid.Parse(id)
	if err != nil {
		return "", &Invalid{Message: "invalid request"}
	}
	return parsed.String(), nil
}
