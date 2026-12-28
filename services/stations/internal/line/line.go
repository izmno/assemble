package line

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/Izmno/assemble/services/stations/internal/lines" // pragma: allowlist secret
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

// WorkerRef is the agent assigned to a station. Name is the agent's current name.
type WorkerRef struct {
	ID   string
	Name string
}

// Station is one step on the line. WipLimit is nil when the station has no limit.
// Worker is nil when no agent is assigned. LineID is the line the station belongs to.
type Station struct {
	ID        string
	LineID    string
	Name      string
	Artifact  string
	Position  int
	CreatedAt time.Time
	WipLimit  *int
	Worker    *WorkerRef
}

// AllLines is the list query value that asks for the stations of every line.
const AllLines = "all"

// Create is a request to add a station. A nil Position means the end of the
// line. A nil WipLimit means the station has no limit. A nil LineID means
// the first line.
type Create struct {
	Name     string
	Artifact string
	Position *int
	WipLimit *int
	LineID   *string
}

// OptionalInt is a partial edit of an integer field.
// Set is false when the caller omitted the field. Set with a nil Value clears it.
type OptionalInt struct {
	Set   bool
	Value *int
}

// UpdateStation is an edit to one station. A nil Name, Artifact, or Position
// is left unchanged. WipLimit.Set reports whether that field was sent.
// HasWorkerID reports whether workerId was sent. A nil WorkerID with
// HasWorkerID set clears the worker.
type UpdateStation struct {
	Name        *string
	Artifact    *string
	Position    *int
	WipLimit    OptionalInt
	WorkerID    *string
	HasWorkerID bool
	// SavedBy is the caller user id recorded when a worker change alters
	// the station's effective builder text. Nil when the caller is unknown.
	SavedBy *string
}

// Tx is the locked view of the line used while changing stations.
type Tx interface {
	Stations(ctx context.Context) ([]Station, error)
	ShiftFrom(ctx context.Context, lineID string, position int) error
	Insert(ctx context.Context, s Station) error
	Update(ctx context.Context, id string, in UpdateStation) error
	Remove(ctx context.Context, id string, deletedAt time.Time) error
}

// Store is the persistence needed by Service.
type Store interface {
	List(ctx context.Context) ([]Station, error)
	Update(ctx context.Context, fn func(Tx) error) error
	ReadConfig(ctx context.Context, id string) (Config, bool, error)
	SaveConfig(ctx context.Context, id string, expectedRevision int, next Config, savedBy *string) error
	// ListRevisions returns revisions newest first, at most 100.
	// The bool is false when the station does not exist.
	ListRevisions(ctx context.Context, id string) ([]Revision, bool, error)
	// ReadRevision returns the configuration saved at revision.
	// The bools report whether the station exists and whether the revision does.
	ReadRevision(ctx context.Context, id string, revision int) (Config, bool, bool, error)
}

// Service lists and changes stations.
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

// List returns the stations of the first line ordered by position. The
// slice is empty when that line has no stations.
func (s *Service) List(ctx context.Context) ([]Station, error) {
	return s.ListLine(ctx, lines.FirstID)
}

// ListLine returns the stations of one line ordered by position. The slice
// is empty when that line has no stations.
func (s *Service) ListLine(ctx context.Context, lineID string) ([]Station, error) {
	rows, err := s.store.List(ctx)
	if err != nil {
		return nil, err
	}
	out := stationsOn(rows, lineID)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Position < out[j].Position })
	return out, nil
}

// ListAll returns the stations of every line. Lines follow order, and
// stations on the same line follow position. Stations whose line is not in
// order are left out.
func (s *Service) ListAll(ctx context.Context, order []string) ([]Station, error) {
	rows, err := s.store.List(ctx)
	if err != nil {
		return nil, err
	}
	rank := make(map[string]int, len(order))
	for i, id := range order {
		rank[id] = i
	}
	out := make([]Station, 0, len(rows))
	for _, row := range rows {
		if _, ok := rank[row.LineID]; ok {
			out = append(out, row)
		}
	}
	sortStations(out, rank)
	return out, nil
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
	wip, err := cleanWip(in.WipLimit)
	if err != nil {
		return Station{}, err
	}
	lineID := lines.FirstID
	if in.LineID != nil && *in.LineID != "" {
		lineID = *in.LineID
	}
	var created Station
	err = s.store.Update(ctx, func(tx Tx) error {
		rows, err := tx.Stations(ctx)
		if err != nil {
			return err
		}
		onLine := stationsOn(rows, lineID)
		for _, row := range onLine {
			if strings.EqualFold(row.Name, name) {
				return ErrNameTaken
			}
		}
		if len(onLine) >= MaxStations {
			return &Invalid{Message: "the line already has 20 stations"}
		}
		k := len(onLine) + 1
		if in.Position != nil {
			k = *in.Position
		}
		if k < 1 || k > len(onLine)+1 {
			return &Invalid{Message: "position is out of range"}
		}
		if err := tx.ShiftFrom(ctx, lineID, k); err != nil {
			return err
		}
		created = Station{
			ID:        s.ids(),
			LineID:    lineID,
			Name:      name,
			Artifact:  artifact,
			Position:  k,
			CreatedAt: s.now(),
			WipLimit:  wip,
		}
		return tx.Insert(ctx, created)
	})
	if err != nil {
		return Station{}, err
	}
	return created, nil
}

// Update changes the name, artifact, or position. An empty change returns the station as it is.
func (s *Service) Update(ctx context.Context, id string, in UpdateStation) (Station, error) {
	next, err := cleanUpdate(in)
	if err != nil {
		return Station{}, err
	}
	var updated Station
	err = s.store.Update(ctx, func(tx Tx) error {
		rows, err := tx.Stations(ctx)
		if err != nil {
			return err
		}
		idx := stationIndex(rows, id)
		if idx < 0 {
			return ErrNotFound
		}
		cur := rows[idx]
		if err := checkUpdate(stationsOn(rows, cur.LineID), cur, next); err != nil {
			return err
		}
		if err := tx.Update(ctx, id, next); err != nil {
			return err
		}
		rows, err = tx.Stations(ctx)
		if err != nil {
			return err
		}
		idx = stationIndex(rows, id)
		if idx < 0 {
			return ErrNotFound
		}
		updated = rows[idx]
		return nil
	})
	if err != nil {
		return Station{}, err
	}
	return updated, nil
}

// Remove drops a station from the line and shifts later positions down by one.
func (s *Service) Remove(ctx context.Context, id string) error {
	return s.store.Update(ctx, func(tx Tx) error {
		return tx.Remove(ctx, id, s.now())
	})
}

func cleanUpdate(in UpdateStation) (UpdateStation, error) {
	out := UpdateStation{Position: in.Position, SavedBy: in.SavedBy}
	if in.Name != nil {
		v, err := cleanLabel("name", *in.Name)
		if err != nil {
			return UpdateStation{}, err
		}
		out.Name = &v
	}
	if in.Artifact != nil {
		v, err := cleanLabel("artifact", *in.Artifact)
		if err != nil {
			return UpdateStation{}, err
		}
		out.Artifact = &v
	}
	if in.WipLimit.Set {
		v, err := cleanWip(in.WipLimit.Value)
		if err != nil {
			return UpdateStation{}, err
		}
		out.WipLimit = OptionalInt{Set: true, Value: v}
	}
	if in.HasWorkerID {
		out.HasWorkerID = true
		if in.WorkerID != nil {
			id, err := cleanWorkerID(*in.WorkerID)
			if err != nil {
				return UpdateStation{}, err
			}
			out.WorkerID = &id
		}
	}
	return out, nil
}

func cleanWorkerID(id string) (string, error) {
	if len(id) != 36 {
		return "", &Invalid{Message: "invalid request"}
	}
	parsed, err := uuid.Parse(id)
	if err != nil {
		return "", &Invalid{Message: "invalid request"}
	}
	return parsed.String(), nil
}

func cleanWip(v *int) (*int, error) {
	if v == nil {
		return nil, nil
	}
	if *v < 1 || *v > 99 {
		return nil, &Invalid{Message: "wipLimit must be 1 to 99"}
	}
	n := *v
	return &n, nil
}

func checkUpdate(rows []Station, cur Station, in UpdateStation) error {
	if in.Name != nil {
		for _, row := range rows {
			if row.ID != cur.ID && strings.EqualFold(row.Name, *in.Name) {
				return ErrNameTaken
			}
		}
	}
	if in.Position != nil && (*in.Position < 1 || *in.Position > len(rows)) {
		return &Invalid{Message: "position is out of range"}
	}
	return nil
}

// reposition moves rows[index] to to and shifts stations between the two positions.
func reposition(rows []Station, index, to int) {
	from := rows[index].Position
	if from == to {
		return
	}
	lineID := rows[index].LineID
	for i := range rows {
		if i == index || rows[i].LineID != lineID {
			continue
		}
		p := rows[i].Position
		switch {
		case to > from && p > from && p <= to:
			rows[i].Position--
		case to < from && p >= to && p < from:
			rows[i].Position++
		}
	}
	rows[index].Position = to
}

func stationsOn(rows []Station, lineID string) []Station {
	out := make([]Station, 0, len(rows))
	for _, row := range rows {
		if row.LineID == lineID {
			out = append(out, row)
		}
	}
	return out
}

func sortStations(rows []Station, rank map[string]int) {
	sort.SliceStable(rows, func(i, j int) bool {
		if rank[rows[i].LineID] != rank[rows[j].LineID] {
			return rank[rows[i].LineID] < rank[rows[j].LineID]
		}
		return rows[i].Position < rows[j].Position
	})
}

func cleanLabel(field, value string) (string, error) {
	v := strings.TrimSpace(value)
	n := utf8.RuneCountInString(v)
	if n < 1 || n > maxRunes {
		return "", &Invalid{Message: field + " must be 1 to 64 characters"}
	}
	return v, nil
}
