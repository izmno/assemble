// Package agents stores named workers owned by the stations service.
// A name is trimmed, 1 to 80 Unicode code points, and unique ignoring case.
// Instructions are stored verbatim and are at most 10000 code points.
// At most 100 agents are stored.
package agents

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

const (
	// MaxName is the longest name, counted after trimming.
	MaxName = 80
	// MaxInstructions is the longest instructions string.
	MaxInstructions = 10000
	// MaxAgents is the most agents the service stores.
	MaxAgents = 100
)

var (
	// ErrNameTaken means another agent already has that name, ignoring case.
	ErrNameTaken = errors.New("name taken")
	// ErrInvalid is a failed field check. The concrete type is *Invalid.
	ErrInvalid = errors.New("invalid")
	// ErrNotFound means the agent id is not stored.
	ErrNotFound = errors.New("not found")
	// ErrRevisionConflict means a patch did not match the stored revision.
	ErrRevisionConflict = errors.New("revision conflict")
)

// Patch is a partial edit of one agent. HasName and HasInstructions report
// whether that field was sent. A nil Instructions with HasInstructions set
// clears instructions to "".
type Patch struct {
	Revision        int
	Name            *string
	HasName         bool
	Instructions    *string
	HasInstructions bool
	// SavedBy is the caller user id recorded on station history when
	// instructions change. Nil when the caller is unknown.
	SavedBy *string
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

// Agent is a stored named worker.
type Agent struct {
	ID           string
	Name         string
	Instructions string
	Revision     int
	UpdatedAt    time.Time
}

// Store is the persistence used by Service.
type Store interface {
	// Create stores a. When 100 agents are already stored it returns
	// *Invalid, even if the name is taken. A taken name is ErrNameTaken.
	Create(ctx context.Context, a Agent) error
	// List returns every agent sorted by name ascending ignoring case.
	List(ctx context.Context) ([]Agent, error)
	// Update applies in to the agent with id. A missing id is ErrNotFound.
	// A revision mismatch is ErrRevisionConflict. A taken name is ErrNameTaken.
	Update(ctx context.Context, id string, in Patch) (Agent, error)
}

// Service creates, lists, and updates agents.
type Service struct {
	store Store
	now   func() time.Time
}

// New returns a service that reads the current time.
func New(store Store) *Service {
	return &Service{store: store, now: func() time.Time { return time.Now().UTC().Truncate(time.Microsecond) }}
}

// SetClock replaces the clock. Tests use it to fix updatedAt.
func (s *Service) SetClock(now func() time.Time) {
	s.now = now
}

// Create stores an agent with a trimmed name. Empty instructions are stored
// as "". The stored revision is 1.
func (s *Service) Create(ctx context.Context, name, instructions string) (Agent, error) {
	trimmed, err := normalizeName(name)
	if err != nil {
		return Agent{}, err
	}
	if utf8.RuneCountInString(instructions) > MaxInstructions {
		return Agent{}, &Invalid{Message: "invalid request"}
	}
	a := Agent{
		ID:           uuid.NewString(),
		Name:         trimmed,
		Instructions: instructions,
		Revision:     1,
		UpdatedAt:    s.now().UTC().Truncate(time.Microsecond),
	}
	if err := s.store.Create(ctx, a); err != nil {
		return Agent{}, err
	}
	return a, nil
}

// Update changes name, instructions, or both. Omitted fields stay as stored.
// A matching revision with no field change leaves revision and updatedAt.
func (s *Service) Update(ctx context.Context, id string, in Patch) (Agent, error) {
	next, err := cleanPatch(in)
	if err != nil {
		return Agent{}, err
	}
	if !canonicalID(id) {
		return Agent{}, ErrNotFound
	}
	return s.store.Update(ctx, strings.ToLower(id), next)
}

// List returns every agent sorted by name ascending ignoring case.
func (s *Service) List(ctx context.Context) ([]Agent, error) {
	list, err := s.store.List(ctx)
	if err != nil {
		return nil, err
	}
	if list == nil {
		list = []Agent{}
	}
	sort.Slice(list, func(i, j int) bool {
		a, b := strings.ToLower(list[i].Name), strings.ToLower(list[j].Name)
		if a == b {
			return list[i].ID < list[j].ID
		}
		return a < b
	})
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

func cleanPatch(in Patch) (Patch, error) {
	if in.Revision < 1 {
		return Patch{}, &Invalid{Message: "invalid request"}
	}
	out := Patch{Revision: in.Revision, HasName: in.HasName, HasInstructions: in.HasInstructions, SavedBy: in.SavedBy}
	if in.HasName {
		if in.Name == nil {
			return Patch{}, &Invalid{Message: "invalid request"}
		}
		trimmed, err := normalizeName(*in.Name)
		if err != nil {
			return Patch{}, err
		}
		out.Name = &trimmed
	}
	if in.HasInstructions {
		val := ""
		if in.Instructions != nil {
			val = *in.Instructions
		}
		if utf8.RuneCountInString(val) > MaxInstructions {
			return Patch{}, &Invalid{Message: "invalid request"}
		}
		out.Instructions = &val
	}
	return out, nil
}

func canonicalID(id string) bool {
	if len(id) != 36 {
		return false
	}
	_, err := uuid.Parse(id)
	return err == nil
}

// patched returns the name and instructions after applying in to cur.
func patched(cur Agent, in Patch) (string, string) {
	name, instructions := cur.Name, cur.Instructions
	if in.HasName && in.Name != nil {
		name = *in.Name
	}
	if in.HasInstructions {
		instructions = ""
		if in.Instructions != nil {
			instructions = *in.Instructions
		}
	}
	return name, instructions
}
