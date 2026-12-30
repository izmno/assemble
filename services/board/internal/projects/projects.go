// Package projects stores named projects that board items can later belong to.
// A name is trimmed, 1 to 64 Unicode code points, and unique ignoring case.
// At most 100 projects are stored. Each project also has free-text rules of
// 0 to 10,000 Unicode code points, stored verbatim, with a revision that
// starts at 0 and increments when the text changes. A project may name a
// stored line. A null line means the first line.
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
	LineID      *string
	CreatedAt   time.Time
}

// Patch is a change to a project. HasName, HasDescription, and HasLineID
// report whether the request named that field. A description that is nil or
// empty clears it. A nil LineID stores null, which means the first line.
type Patch struct {
	Name           *string
	Description    *string
	LineID         *string
	HasName        bool
	HasDescription bool
	HasLineID      bool
}

// Lines lists stored line ids. A nil value means the stations service is
// unavailable. Do not store a typed nil.
type Lines interface {
	Lines(ctx context.Context) ([]string, error)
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
	// leaves the stored row unchanged. A text change also records a
	// permanent history entry with savedBy.
	PutRules(ctx context.Context, id, rules string, revision int, savedBy *string) (ProjectRules, error)
	// ListRulesHistory returns saved rules revisions newest first, at most
	// 100, without the rules text. A missing project is ErrNotFound.
	ListRulesHistory(ctx context.Context, id string) ([]ProjectRulesRevision, error)
	// GetRulesHistoryRevision returns the kept rules text of one revision.
	// A missing project or a revision that was not kept is ErrNotFound.
	GetRulesHistoryRevision(ctx context.Context, id string, revision int) (ProjectRules, error)
}

// Service creates, lists, and changes projects.
type Service struct {
	store Store
	lines Lines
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

// SetLines sets the stations client used when a request names a line.
// A nil client leaves lines unavailable. Do not pass a typed nil.
func (s *Service) SetLines(lines Lines) {
	s.lines = lines
}

// Create stores a project with a trimmed name, an optional description, and
// an optional line. A nil lineID stores null and does not call stations.
func (s *Service) Create(ctx context.Context, name string, description *string, lineID *string) (Project, error) {
	trimmed, err := normalizeName(name)
	if err != nil {
		return Project{}, err
	}
	desc, err := normalizeDescription(description)
	if err != nil {
		return Project{}, err
	}
	line, err := s.resolveLine(ctx, lineID)
	if err != nil {
		return Project{}, err
	}
	p := Project{
		ID:          uuid.NewString(),
		Name:        trimmed,
		Description: desc,
		LineID:      line,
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
	var line *string
	if in.HasLineID {
		line, err = s.resolveLine(ctx, in.LineID)
		if err != nil {
			return Project{}, err
		}
	}
	if !canonicalUUID(id) {
		return Project{}, ErrNotFound
	}
	id = strings.ToLower(id)
	patch := Patch{HasName: in.HasName, HasDescription: in.HasDescription, HasLineID: in.HasLineID}
	if in.HasName {
		patch.Name = &name
	}
	if in.HasDescription {
		patch.Description = desc
	}
	if in.HasLineID {
		patch.LineID = line
	}
	return s.store.Update(ctx, id, patch)
}

// resolveLine returns the stored line id. A nil lineID stores null and does
// not call stations. An empty string, or a string that names no stored line,
// is *Invalid. When stations is unavailable the error is returned as-is.
func (s *Service) resolveLine(ctx context.Context, lineID *string) (*string, error) {
	if lineID == nil {
		return nil, nil
	}
	if *lineID == "" {
		return nil, &Invalid{Message: "invalid request"}
	}
	if s.lines == nil {
		return nil, errors.New("stations client is not configured")
	}
	ids, err := s.lines.Lines(ctx)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		if strings.EqualFold(id, *lineID) {
			found := id
			return &found, nil
		}
	}
	return nil, &Invalid{Message: "invalid request"}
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
