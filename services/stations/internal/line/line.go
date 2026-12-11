package line

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

const (
	// MaxStations is the most stations a line can hold.
	MaxStations = 20
	maxRunes    = 64
)

// Sentinel errors returned by Service. Callers map them to HTTP statuses.
var (
	ErrInvalid   = errors.New("invalid")
	ErrNameTaken = errors.New("name taken")
)

// Invalid is a rejected add. errors.Is(err, ErrInvalid) is true.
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

// Station is one step on the line.
type Station struct {
	ID        string
	Name      string
	Artifact  string
	Position  int
	CreatedAt time.Time
}

// Create is a request to add a station. A nil Position means the end of the line.
type Create struct {
	Name     string
	Artifact string
	Position *int
}

// Tx is the locked view of the line used while adding a station.
type Tx interface {
	Stations(ctx context.Context) ([]Station, error)
	ShiftFrom(ctx context.Context, position int) error
	Insert(ctx context.Context, s Station) error
}

// Store is the persistence needed by Service.
type Store interface {
	List(ctx context.Context) ([]Station, error)
	Update(ctx context.Context, fn func(Tx) error) error
	ReadConfig(ctx context.Context, id string) (Config, bool, error)
	SaveConfig(ctx context.Context, id string, expectedRevision int, next Config) error
}

// Service lists and adds stations.
type Service struct {
	store Store
	now   func() time.Time
	ids   func() string
}

// New returns a service that stores trimmed names and artifacts.
func New(store Store) *Service {
	return &Service{
		store: store,
		now:   func() time.Time { return time.Now().UTC().Truncate(time.Microsecond) },
		ids:   func() string { return uuid.NewString() },
	}
}

// List returns every station ordered by position. The slice is empty when
// the line has no stations.
func (s *Service) List(ctx context.Context) ([]Station, error) {
	rows, err := s.store.List(ctx)
	if err != nil {
		return nil, err
	}
	if rows == nil {
		return []Station{}, nil
	}
	return rows, nil
}

// Add creates a station. Later positions shift up by one so the line stays
// contiguous. The stored name and artifact are the trimmed values.
func (s *Service) Add(ctx context.Context, in Create) (Station, error) {
	name, err := cleanLabel("name", in.Name)
	if err != nil {
		return Station{}, err
	}
	artifact, err := cleanLabel("artifact", in.Artifact)
	if err != nil {
		return Station{}, err
	}
	var created Station
	err = s.store.Update(ctx, func(tx Tx) error {
		rows, err := tx.Stations(ctx)
		if err != nil {
			return err
		}
		for _, row := range rows {
			if strings.EqualFold(row.Name, name) {
				return ErrNameTaken
			}
		}
		if len(rows) >= MaxStations {
			return &Invalid{Message: "the line already has 20 stations"}
		}
		k := len(rows) + 1
		if in.Position != nil {
			k = *in.Position
		}
		if k < 1 || k > len(rows)+1 {
			return &Invalid{Message: "position is out of range"}
		}
		if err := tx.ShiftFrom(ctx, k); err != nil {
			return err
		}
		created = Station{
			ID:        s.ids(),
			Name:      name,
			Artifact:  artifact,
			Position:  k,
			CreatedAt: s.now(),
		}
		return tx.Insert(ctx, created)
	})
	if err != nil {
		return Station{}, err
	}
	return created, nil
}

func cleanLabel(field, value string) (string, error) {
	v := strings.TrimSpace(value)
	n := utf8.RuneCountInString(v)
	if n < 1 || n > maxRunes {
		return "", &Invalid{Message: field + " must be 1 to 64 characters"}
	}
	return v, nil
}
