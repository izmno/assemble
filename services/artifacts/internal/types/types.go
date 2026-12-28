// Package types stores versioned artifact types.
//
// A name is trimmed, 1 to 64 Unicode code points, and unique ignoring case.
// cafe and café are different names. User-created types use kind markdown.
// Built-in types are markdown, html, and pdf. A type is stored at version 1. A
// later version keeps the name and kind. Each stored version stays as it
// was written.
package types

import (
	"context"
	"errors"
	"math"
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
	// KindMarkdown is the markdown kind.
	KindMarkdown = "markdown"
	// KindHTML is the html kind.
	KindHTML = "html"
	// KindPDF is the pdf kind.
	KindPDF = "pdf"
	// MediaMarkdown is the media type of a markdown type.
	MediaMarkdown = "text/markdown"
	// MediaHTML is the media type of an html type.
	MediaHTML = "text/html"
	// MediaPDF is the media type of a pdf type.
	MediaPDF = "application/pdf"
	// BuiltinID is the id of the built-in markdown type.
	BuiltinID = "00000000-0000-4000-8000-000000000001"
	// BuiltinName is the name of the built-in markdown type.
	BuiltinName = "markdown"
	// BuiltinHTMLID is the id of the built-in html type.
	BuiltinHTMLID = "00000000-0000-4000-8000-000000000002"
	// BuiltinHTMLName is the name of the built-in html type when html is free.
	BuiltinHTMLName = "html"
	// BuiltinHTMLFallbackName is used when a type named html already exists.
	BuiltinHTMLFallbackName = "html (built-in)"
	// BuiltinPDFID is the id of the built-in pdf type.
	BuiltinPDFID = "00000000-0000-4000-8000-000000000003"
	// BuiltinPDFName is the name of the built-in pdf type when pdf is free.
	BuiltinPDFName = "pdf"
	// BuiltinPDFFallbackName is used when a type named pdf already exists.
	BuiltinPDFFallbackName = "pdf (built-in)"
)

// IsBuiltin reports whether id is a built-in type that cannot gain a version.
func IsBuiltin(id string) bool {
	return id == BuiltinID || id == BuiltinHTMLID || id == BuiltinPDFID
}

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
	// ErrReadOnly means the built-in type cannot gain a version.
	ErrReadOnly = errors.New("read only")
	// ErrVersionConflict means baseVersion is not the current latest version.
	ErrVersionConflict = errors.New("version conflict")
)

// Type is a stored artifact type at one version.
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

// AddVersion is a request to store the next version of a type.
type AddVersion struct {
	TypeID      string
	BaseVersion *int
	MaxBytes    *int64
	Caller      string
}

// Store is the persistence used by Service.
type Store interface {
	Create(ctx context.Context, t Type) error
	List(ctx context.Context) ([]Type, error)
	Get(ctx context.Context, id string) (Type, error)
	GetVersion(ctx context.Context, id string, version int) (Type, error)
	AddVersion(ctx context.Context, in AddVersion, createdAt time.Time) (Type, error)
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

// Get returns one type at its latest version. A missing or non-UUID id is
// ErrNotFound.
func (s *Service) Get(ctx context.Context, id string) (Type, error) {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return Type{}, ErrNotFound
	}
	return s.store.Get(ctx, parsed.String())
}

// GetVersion returns one stored version of a type. A missing or non-UUID
// id is ErrNotFound. Version 0 and versions above the stored range are
// ErrNotFound after the type id is known to exist.
func (s *Service) GetVersion(ctx context.Context, id string, version int) (Type, error) {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return Type{}, ErrNotFound
	}
	if _, err := s.store.Get(ctx, parsed.String()); err != nil {
		return Type{}, err
	}
	if version < 1 || version > math.MaxInt32 {
		return Type{}, ErrNotFound
	}
	return s.store.GetVersion(ctx, parsed.String(), version)
}

// AddVersion stores the next version of a user-created type. Checks that
// belong to the stored type run in this order: id, built-in type,
// baseVersion. The store locks the type's rows while it allocates the next
// version.
func (s *Service) AddVersion(ctx context.Context, in AddVersion) (Type, error) {
	parsed, err := uuid.Parse(in.TypeID)
	if err != nil {
		return Type{}, ErrNotFound
	}
	if in.MaxBytes != nil && *in.MaxBytes < 1 {
		return Type{}, ErrInvalid
	}
	if in.MaxBytes != nil && *in.MaxBytes > s.maxArtifactBytes {
		return Type{}, ErrLimitAboveGlobal
	}
	if in.BaseVersion != nil && *in.BaseVersion < 1 {
		return Type{}, ErrInvalid
	}
	in.TypeID = parsed.String()
	return s.store.AddVersion(ctx, in, s.now().UTC().Truncate(time.Microsecond))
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
