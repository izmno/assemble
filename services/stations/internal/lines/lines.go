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
)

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
}

// Service lists and adds lines.
type Service struct {
	store Store
	now   func() time.Time
}

// New returns a service that reads the current time.
func New(store Store) *Service {
	return &Service{store: store, now: func() time.Time { return time.Now().UTC().Truncate(time.Microsecond) }}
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

func normalizeName(name string) (string, error) {
	trimmed := strings.TrimSpace(name)
	n := utf8.RuneCountInString(trimmed)
	if n < 1 || n > MaxName {
		return "", &Invalid{Message: "invalid request"}
	}
	return trimmed, nil
}
