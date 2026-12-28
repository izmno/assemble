// Package docs stores immutable Markdown, HTML, and PDF artifacts.
//
// Each artifact has an id. Version 1 is stored when the artifact is added.
// Later versions keep the pinned type and type version. Bytes are written
// under a name of their own. A failed attempt removes only what it wrote.
// Bytes without a stored version are never served.
package docs

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/google/uuid"

	"github.com/Izmno/assemble/services/artifacts/internal/types" // pragma: allowlist secret
)

const (
	// Version is the first version stored for a new artifact.
	Version = 1
	// MediaMarkdown is the media type of a stored Markdown artifact.
	MediaMarkdown = "text/markdown"
	// MediaHTML is the media type of a stored HTML artifact.
	MediaHTML = "text/html"
	// MediaPDF is the media type of a stored PDF artifact.
	MediaPDF  = "application/pdf"
	pdfPrefix = "%PDF-"
)

var (
	// ErrNotFound means the artifact, version, type, or type version is not stored.
	ErrNotFound = errors.New("not found")
	// ErrUnsupportedKind means the chosen type cannot be stored or shown that way.
	ErrUnsupportedKind = errors.New("unsupported kind")
	// ErrInvalid means the content failed a format check.
	ErrInvalid = errors.New("invalid")
	// ErrTooLarge means the content is larger than the effective limit.
	ErrTooLarge = errors.New("too large")
	// ErrStorage means the bucket failed or did not answer in time.
	ErrStorage = errors.New("storage unavailable")
)

// VersionFacts is one stored artifact version.
type VersionFacts struct {
	ID          string
	Version     int
	TypeID      string
	TypeVersion int
	MediaType   string
	SizeBytes   int64
	SHA256      string
	ObjectKey   string
	CreatedBy   string
	CreatedAt   time.Time
}

// Create is a request to add an artifact.
type Create struct {
	Content     []byte
	TypeID      *string
	TypeVersion *int
	Caller      string
}

// Store is the persistence used by Service.
type Store interface {
	Insert(ctx context.Context, v VersionFacts) error
	Get(ctx context.Context, artifactID string, version int) (VersionFacts, error)
	Latest(ctx context.Context, artifactID string) (VersionFacts, error)
	List(ctx context.Context, artifactID string) ([]VersionFacts, error)
	Append(ctx context.Context, v VersionFacts) (VersionFacts, error)
}

// Objects stores artifact bytes.
type Objects interface {
	Put(ctx context.Context, key string, body []byte) error
	Get(ctx context.Context, key string) ([]byte, error)
	Delete(ctx context.Context, key string) error
}

// Types looks up a stored type.
type Types interface {
	Get(ctx context.Context, id string) (types.Type, error)
	GetVersion(ctx context.Context, id string, version int) (types.Type, error)
}

// TooLargeError reports the limit that the content exceeded.
type TooLargeError struct {
	Limit int64
}

func (e TooLargeError) Error() string {
	return fmt.Sprintf("limit %d bytes", e.Limit)
}

func (e TooLargeError) Unwrap() error { return ErrTooLarge }

// Service adds artifacts and reads stored versions.
type Service struct {
	store            Store
	objects          Objects
	types            Types
	maxArtifactBytes int64
	now              func() time.Time
	newID            func() string
}

// New returns a service. maxArtifactBytes is the global size limit.
func New(store Store, objects Objects, typeStore Types, maxArtifactBytes int64) *Service {
	return &Service{
		store:            store,
		objects:          objects,
		types:            typeStore,
		maxArtifactBytes: maxArtifactBytes,
		now:              func() time.Time { return time.Now().UTC().Truncate(time.Microsecond) },
		newID:            uuid.NewString,
	}
}

// Create stores content as version 1 of a new artifact. Checks run in this
// order: type, kind, effective limit.
func (s *Service) Create(ctx context.Context, in Create) (VersionFacts, error) {
	typ, typeVersion, err := s.resolveType(ctx, in.TypeID, in.TypeVersion)
	if err != nil {
		return VersionFacts{}, err
	}
	if typ.Kind != types.KindMarkdown && typ.Kind != types.KindHTML {
		return VersionFacts{}, ErrUnsupportedKind
	}
	limit := s.effectiveLimit(typ)
	if int64(len(in.Content)) > limit {
		return VersionFacts{}, TooLargeError{Limit: limit}
	}
	sum := sha256.Sum256(in.Content)
	id := s.newID()
	key := objectKey(id, Version, s.newID())
	if err := s.objects.Put(ctx, key, in.Content); err != nil {
		return VersionFacts{}, fmt.Errorf("%w: %w", ErrStorage, err)
	}
	facts := VersionFacts{
		ID:          id,
		Version:     Version,
		TypeID:      typ.ID,
		TypeVersion: typeVersion,
		MediaType:   typ.MediaType,
		SizeBytes:   int64(len(in.Content)),
		SHA256:      hex.EncodeToString(sum[:]),
		ObjectKey:   key,
		CreatedBy:   in.Caller,
		CreatedAt:   s.now().UTC().Truncate(time.Microsecond),
	}
	if err := s.store.Insert(ctx, facts); err != nil {
		s.deleteObject(ctx, key)
		return VersionFacts{}, err
	}
	return facts, nil
}

// Append stores content as the next version of an existing artifact.
// Checks run in this order: artifact id, pinned type limit, storage, insert.
// The new version keeps the type and type version pinned on the artifact.
func (s *Service) Append(ctx context.Context, artifactID string, content []byte, caller string) (VersionFacts, error) {
	parsed, err := uuid.Parse(artifactID)
	if err != nil {
		return VersionFacts{}, ErrNotFound
	}
	id := parsed.String()
	latest, err := s.store.Latest(ctx, id)
	if err != nil {
		return VersionFacts{}, err
	}
	typ, err := s.types.GetVersion(ctx, latest.TypeID, latest.TypeVersion)
	if err != nil {
		if errors.Is(err, types.ErrNotFound) {
			return VersionFacts{}, fmt.Errorf("pinned type version is missing")
		}
		return VersionFacts{}, err
	}
	if typ.Kind == types.KindPDF || latest.MediaType == MediaPDF {
		return VersionFacts{}, ErrUnsupportedKind
	}
	limit := s.effectiveLimit(typ)
	if int64(len(content)) > limit {
		return VersionFacts{}, TooLargeError{Limit: limit}
	}
	sum := sha256.Sum256(content)
	key := objectKey(id, latest.Version+1, s.newID())
	if err := s.objects.Put(ctx, key, content); err != nil {
		return VersionFacts{}, fmt.Errorf("%w: %w", ErrStorage, err)
	}
	facts := VersionFacts{
		ID:          id,
		TypeID:      latest.TypeID,
		TypeVersion: latest.TypeVersion,
		MediaType:   latest.MediaType,
		SizeBytes:   int64(len(content)),
		SHA256:      hex.EncodeToString(sum[:]),
		ObjectKey:   key,
		CreatedBy:   caller,
		CreatedAt:   s.now().UTC().Truncate(time.Microsecond),
	}
	stored, err := s.store.Append(ctx, facts)
	if err != nil {
		s.deleteObject(ctx, key)
		return VersionFacts{}, err
	}
	return stored, nil
}

// CreatePDF stores raw PDF bytes as version 1 of a new artifact under the
// built-in PDF type. The body must start with %PDF-.
func (s *Service) CreatePDF(ctx context.Context, content []byte, caller string) (VersionFacts, error) {
	if !bytes.HasPrefix(content, []byte(pdfPrefix)) {
		return VersionFacts{}, ErrInvalid
	}
	id := types.BuiltinPDFID
	typ, typeVersion, err := s.resolveType(ctx, &id, nil)
	if err != nil {
		return VersionFacts{}, err
	}
	if typ.Kind != types.KindPDF {
		return VersionFacts{}, ErrUnsupportedKind
	}
	limit := s.effectiveLimit(typ)
	if int64(len(content)) > limit {
		return VersionFacts{}, TooLargeError{Limit: limit}
	}
	sum := sha256.Sum256(content)
	artifactID := s.newID()
	key := objectKey(artifactID, Version, s.newID())
	if err := s.objects.Put(ctx, key, content); err != nil {
		return VersionFacts{}, fmt.Errorf("%w: %w", ErrStorage, err)
	}
	facts := VersionFacts{
		ID:          artifactID,
		Version:     Version,
		TypeID:      typ.ID,
		TypeVersion: typeVersion,
		MediaType:   typ.MediaType,
		SizeBytes:   int64(len(content)),
		SHA256:      hex.EncodeToString(sum[:]),
		ObjectKey:   key,
		CreatedBy:   caller,
		CreatedAt:   s.now().UTC().Truncate(time.Microsecond),
	}
	if err := s.store.Insert(ctx, facts); err != nil {
		s.deleteObject(ctx, key)
		return VersionFacts{}, err
	}
	return facts, nil
}

// AppendPDF stores raw PDF bytes as the next version of a PDF artifact.
func (s *Service) AppendPDF(ctx context.Context, artifactID string, content []byte, caller string) (VersionFacts, error) {
	if !bytes.HasPrefix(content, []byte(pdfPrefix)) {
		return VersionFacts{}, ErrInvalid
	}
	parsed, err := uuid.Parse(artifactID)
	if err != nil {
		return VersionFacts{}, ErrNotFound
	}
	id := parsed.String()
	latest, err := s.store.Latest(ctx, id)
	if err != nil {
		return VersionFacts{}, err
	}
	typ, err := s.types.GetVersion(ctx, latest.TypeID, latest.TypeVersion)
	if err != nil {
		if errors.Is(err, types.ErrNotFound) {
			return VersionFacts{}, fmt.Errorf("pinned type version is missing")
		}
		return VersionFacts{}, err
	}
	if typ.Kind != types.KindPDF {
		return VersionFacts{}, ErrUnsupportedKind
	}
	limit := s.effectiveLimit(typ)
	if int64(len(content)) > limit {
		return VersionFacts{}, TooLargeError{Limit: limit}
	}
	sum := sha256.Sum256(content)
	key := objectKey(id, latest.Version+1, s.newID())
	if err := s.objects.Put(ctx, key, content); err != nil {
		return VersionFacts{}, fmt.Errorf("%w: %w", ErrStorage, err)
	}
	facts := VersionFacts{
		ID:          id,
		TypeID:      latest.TypeID,
		TypeVersion: latest.TypeVersion,
		MediaType:   latest.MediaType,
		SizeBytes:   int64(len(content)),
		SHA256:      hex.EncodeToString(sum[:]),
		ObjectKey:   key,
		CreatedBy:   caller,
		CreatedAt:   s.now().UTC().Truncate(time.Microsecond),
	}
	stored, err := s.store.Append(ctx, facts)
	if err != nil {
		s.deleteObject(ctx, key)
		return VersionFacts{}, err
	}
	return stored, nil
}

// Latest returns the facts of the newest stored version. A missing or
// non-UUID artifact id is ErrNotFound.
func (s *Service) Latest(ctx context.Context, artifactID string) (VersionFacts, error) {
	parsed, err := uuid.Parse(artifactID)
	if err != nil {
		return VersionFacts{}, ErrNotFound
	}
	return s.store.Latest(ctx, parsed.String())
}

// List returns every stored version of an artifact, newest first. A missing
// or non-UUID artifact id is ErrNotFound.
func (s *Service) List(ctx context.Context, artifactID string) ([]VersionFacts, error) {
	parsed, err := uuid.Parse(artifactID)
	if err != nil {
		return nil, ErrNotFound
	}
	return s.store.List(ctx, parsed.String())
}

// Get returns the facts of one stored version. A missing or non-UUID
// artifact id is ErrNotFound.
func (s *Service) Get(ctx context.Context, artifactID string, version int) (VersionFacts, error) {
	parsed, err := uuid.Parse(artifactID)
	if err != nil {
		return VersionFacts{}, ErrNotFound
	}
	if version < 1 || version > math.MaxInt32 {
		return VersionFacts{}, ErrNotFound
	}
	return s.store.Get(ctx, parsed.String(), version)
}

// deleteObject removes key even when the request context is already canceled.
func (s *Service) deleteObject(ctx context.Context, key string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 8*time.Second)
	defer cancel()
	_ = s.objects.Delete(ctx, key)
}

// Raw returns the stored bytes of one version.
func (s *Service) Raw(ctx context.Context, artifactID string, version int) ([]byte, VersionFacts, error) {
	facts, err := s.Get(ctx, artifactID, version)
	if err != nil {
		return nil, VersionFacts{}, err
	}
	body, err := s.objects.Get(ctx, facts.ObjectKey)
	if err != nil {
		return nil, VersionFacts{}, fmt.Errorf("%w: %w", ErrStorage, err)
	}
	return body, facts, nil
}

func (s *Service) resolveType(ctx context.Context, typeID *string, typeVersion *int) (types.Type, int, error) {
	id := types.BuiltinID
	if typeID != nil {
		id = *typeID
	}
	typ, err := s.types.Get(ctx, id)
	if err != nil {
		if errors.Is(err, types.ErrNotFound) {
			return types.Type{}, 0, ErrNotFound
		}
		return types.Type{}, 0, err
	}
	version := typ.Version
	if typeVersion != nil {
		if *typeVersion != typ.Version {
			return types.Type{}, 0, ErrNotFound
		}
		version = *typeVersion
	}
	return typ, version, nil
}

func (s *Service) effectiveLimit(typ types.Type) int64 {
	limit := s.maxArtifactBytes
	if typ.MaxBytes != nil && *typ.MaxBytes < limit {
		limit = *typ.MaxBytes
	}
	return limit
}

func objectKey(artifactID string, version int, attempt string) string {
	return fmt.Sprintf("artifacts/%s/versions/%d/%s", artifactID, version, attempt)
}
