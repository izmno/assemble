// Package types stores versioned artifact types.
//
// A name is trimmed, 1 to 64 Unicode code points, and unique ignoring case.
// cafe and café are different names. The only kind is markdown. A type is
// stored at version 1 and is not changed later.
package types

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
	// MaxCaller is the longest caller id, counted after trimming.
	MaxCaller = 64
	// KindMarkdown is the only supported kind.
	KindMarkdown = "markdown"
	// MediaMarkdown is the media type of a markdown type.
	MediaMarkdown = "text/markdown"
	// BuiltinID is the id of the built-in markdown type.
	BuiltinID = "00000000-0000-4000-8000-000000000001"
	// BuiltinName is the name of the built-in markdown type.
	BuiltinName = "markdown"
)

var (
	// ErrNameTaken means another type already has that name, ignoring case.
	ErrNameTaken = errors.New("name taken")
	// ErrNotFound means the type id is not stored.
	ErrNotFound = errors.New("not found")
	// ErrInvalid is a failed field check.
	ErrInvalid = errors.New("invalid")
	// ErrUnsupportedKind means kind is a string other than markdown.
	ErrUnsupportedKind = errors.New("unsupported kind")
	// ErrLimitAboveGlobal means maxBytes is larger than the global limit.
	ErrLimitAboveGlobal = errors.New("limit above global")
)

// Type is a stored artifact type at its current version.
type Type struct {
	ID        string
	Name      string
	Kind      string
	Version   int
	MediaType string
	MaxBytes  *int64
	CreatedBy *string
	CreatedAt time.Time
}

// Create is a request to add a type.
type Create struct {
	Name     string
	Kind     string
	MaxBytes *int64
	Caller   string
}

// Store is the persistence used by Service.
type Store interface {
	Create(ctx context.Context, t Type) error
	List(ctx context.Context) ([]Type, error)
	Get(ctx context.Context, id string) (Type, error)
}

// Service creates, lists, and reads types.
type Service struct {
	store            Store
	maxArtifactBytes int64
	now              func() time.Time
}

// New returns a service that reads the current time. maxArtifactBytes is
// the global size limit a type's maxBytes must not exceed.
func New(store Store, maxArtifactBytes int64) *Service {
	return &Service{
		store:            store,
		maxArtifactBytes: maxArtifactBytes,
		now:              func() time.Time { return time.Now().UTC().Truncate(time.Microsecond) },
	}
}

// Create stores a type at version 1. Checks run in this order: name, kind,
// maxBytes, global limit, name in use.
func (s *Service) Create(ctx context.Context, in Create) (Type, error) {
	name, err := NormalizeName(in.Name)
	if err != nil {
		return Type{}, err
	}
	if in.Kind != KindMarkdown {
		return Type{}, ErrUnsupportedKind
	}
	if in.MaxBytes != nil && *in.MaxBytes < 1 {
		return Type{}, ErrInvalid
	}
	if in.MaxBytes != nil && *in.MaxBytes > s.maxArtifactBytes {
		return Type{}, ErrLimitAboveGlobal
	}
	caller := in.Caller
	t := Type{
		ID:        uuid.NewString(),
		Name:      name,
		Kind:      KindMarkdown,
		Version:   1,
		MediaType: MediaMarkdown,
		MaxBytes:  in.MaxBytes,
		CreatedBy: &caller,
		CreatedAt: s.now().UTC().Truncate(time.Microsecond),
	}
	if err := s.store.Create(ctx, t); err != nil {
		return Type{}, err
	}
	return t, nil
}

// List returns every type sorted by name ignoring case.
func (s *Service) List(ctx context.Context) ([]Type, error) {
	list, err := s.store.List(ctx)
	if err != nil {
		return nil, err
	}
	if list == nil {
		list = []Type{}
	}
	return list, nil
}

// Get returns one type. A missing or non-UUID id is ErrNotFound.
func (s *Service) Get(ctx context.Context, id string) (Type, error) {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return Type{}, ErrNotFound
	}
	return s.store.Get(ctx, parsed.String())
}

// ValidCaller reports whether raw is a caller id of 1 to 64 characters
// after trimming. The trimmed id is returned.
func ValidCaller(raw string) (string, bool) {
	v := strings.TrimSpace(raw)
	n := utf8.RuneCountInString(v)
	if n < 1 || n > MaxCaller {
		return "", false
	}
	return v, true
}

// CheckName reports whether name is valid after trimming.
func CheckName(name string) error {
	_, err := NormalizeName(name)
	return err
}

// NormalizeName trims name and checks its length.
func NormalizeName(name string) (string, error) {
	trimmed := strings.TrimSpace(name)
	n := utf8.RuneCountInString(trimmed)
	if n < 1 || n > MaxName {
		return "", ErrInvalid
	}
	return trimmed, nil
}
