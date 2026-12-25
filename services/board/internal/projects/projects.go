// Package projects stores named projects that board items can later belong to.
// A name is trimmed, 1 to 64 Unicode code points, and unique ignoring case.
// At most 100 projects are stored. Each project also has free-text rules of
// 0 to 10,000 Unicode code points, stored verbatim, with a revision that
// starts at 0 and increments when the text changes.
package projects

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
	// MaxDescription is the longest description.
	MaxDescription = 500
	// MaxProjects is the most projects the board stores.
	MaxProjects = 100
)

var (
	// ErrNotFound means the project does not exist.
	ErrNotFound = errors.New("project not found")
	// ErrNameTaken means another project already has that name, ignoring case.
	ErrNameTaken = errors.New("name taken")
	// ErrInvalid is a failed field check. The concrete type is *Invalid.
	ErrInvalid = errors.New("invalid")
)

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

// Project is a stored project.
type Project struct {
	ID          string
	Name        string
	Description *string
	CreatedAt   time.Time
}

// Patch is a change to a project. HasName and HasDescription report whether
// the request named that field. A description that is nil or empty clears it.
type Patch struct {
	Name           *string
	Description    *string
	HasName        bool
	HasDescription bool
}

// Store is the persistence used by Service.
type Store interface {
	// Create stores p. When 100 projects are already stored it returns
	// *Invalid, even if the name is taken. A taken name is ErrNameTaken.
	Create(ctx context.Context, p Project) error
	// List returns every project sorted by name ascending ignoring case.
	List(ctx context.Context) ([]Project, error)
	// Update applies in to id inside one locked write. Omitted fields stay
	// as they are at that moment. A missing id is ErrNotFound. A name taken
	// by another project is ErrNameTaken.
	Update(ctx context.Context, id string, in Patch) (Project, error)
	// Get returns the project. A missing id is ErrNotFound.
	Get(ctx context.Context, id string) (Project, error)
	// GetRules returns the project's rules. A missing project is ErrNotFound.
	// A project with no saved rules reads as empty text at revision 0.
	GetRules(ctx context.Context, id string) (ProjectRules, error)
	// PutRules replaces the project's rules when revision matches the
	// current value. A missing project is ErrNotFound. A different
	// revision is ErrStaleRevision. The same text at the current revision
	// leaves the stored row unchanged.
	PutRules(ctx context.Context, id, rules string, revision int) (ProjectRules, error)
}

// Service creates, lists, and changes projects.
type Service struct {
	store Store
	now   func() time.Time
}

// New returns a service that reads the current time.
func New(store Store) *Service {
	return &Service{store: store, now: func() time.Time { return time.Now().UTC() }}
}

// SetClock replaces the clock. Tests use it to fix createdAt.
func (s *Service) SetClock(now func() time.Time) {
	s.now = now
}

// Create stores a project with a trimmed name and an optional description.
func (s *Service) Create(ctx context.Context, name string, description *string) (Project, error) {
	trimmed, err := normalizeName(name)
	if err != nil {
		return Project{}, err
	}
	desc, err := normalizeDescription(description)
	if err != nil {
		return Project{}, err
	}
	p := Project{
		ID:          uuid.NewString(),
		Name:        trimmed,
		Description: desc,
		CreatedAt:   s.now().UTC().Truncate(time.Microsecond),
	}
	if err := s.store.Create(ctx, p); err != nil {
		return Project{}, err
	}
	return p, nil
}

// List returns every project sorted by name ascending ignoring case.
func (s *Service) List(ctx context.Context) ([]Project, error) {
	list, err := s.store.List(ctx)
	if err != nil {
		return nil, err
	}
	if list == nil {
		list = []Project{}
	}
	return list, nil
}

// Update changes the named fields of one project. Field checks run first.
// A malformed or unknown id is ErrNotFound. An empty patch returns the
// project unchanged.
func (s *Service) Update(ctx context.Context, id string, in Patch) (Project, error) {
	var name string
	var err error
	if in.HasName {
		if in.Name == nil {
			return Project{}, &Invalid{Message: "invalid request"}
		}
		name, err = normalizeName(*in.Name)
		if err != nil {
			return Project{}, err
		}
	}
	var desc *string
	if in.HasDescription {
		desc, err = normalizeDescription(in.Description)
		if err != nil {
			return Project{}, err
		}
	}
	if !canonicalUUID(id) {
		return Project{}, ErrNotFound
	}
	id = strings.ToLower(id)
	patch := Patch{HasName: in.HasName, HasDescription: in.HasDescription}
	if in.HasName {
		patch.Name = &name
	}
	if in.HasDescription {
		patch.Description = desc
	}
	return s.store.Update(ctx, id, patch)
}

func normalizeName(name string) (string, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" || utf8.RuneCountInString(trimmed) > MaxName {
		return "", &Invalid{Message: "invalid request"}
	}
	return trimmed, nil
}

func normalizeDescription(description *string) (*string, error) {
	if description == nil || *description == "" {
		return nil, nil
	}
	if utf8.RuneCountInString(*description) > MaxDescription {
		return nil, &Invalid{Message: "invalid request"}
	}
	value := *description
	return &value, nil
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
