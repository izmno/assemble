package line

import (
	"context"
	"slices"
	"sync"
	"time"
)

// Memory is an in-memory Store. Update holds a lock for the whole callback,
// so concurrent adds keep positions contiguous the same way the MySQL store does.
type Memory struct {
	mu      sync.Mutex
	rows    []Station
	configs map[string]Config
}

// NewMemory returns an empty line.
func NewMemory() *Memory {
	return &Memory{}
}

// List implements Store.
func (m *Memory) List(ctx context.Context) ([]Station, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return cloneStations(m.rows), nil
}

// Update implements Store.
func (m *Memory) Update(ctx context.Context, fn func(Tx) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	tx := &memTx{rows: cloneStations(m.rows)}
	if err := fn(tx); err != nil {
		return err
	}
	m.rows = tx.rows
	return nil
}

type memTx struct {
	rows []Station
}

func (t *memTx) Stations(ctx context.Context) ([]Station, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return cloneStations(t.rows), nil
}

func (t *memTx) ShiftFrom(ctx context.Context, position int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	for i := range t.rows {
		if t.rows[i].Position >= position {
			t.rows[i].Position++
		}
	}
	return nil
}

func (t *memTx) Insert(ctx context.Context, s Station) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	t.rows = append(t.rows, s)
	slices.SortFunc(t.rows, func(a, b Station) int { return a.Position - b.Position })
	return nil
}

func (t *memTx) Update(ctx context.Context, id string, in UpdateStation) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	idx := stationIndex(t.rows, id)
	if idx < 0 {
		return ErrNotFound
	}
	if in.Name != nil {
		t.rows[idx].Name = *in.Name
	}
	if in.Artifact != nil {
		t.rows[idx].Artifact = *in.Artifact
	}
	if in.WipLimit.Set {
		t.rows[idx].WipLimit = in.WipLimit.Value
	}
	if in.Position != nil {
		reposition(t.rows, idx, *in.Position)
	}
	return nil
}

func (t *memTx) Remove(ctx context.Context, id string, _ time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	idx := stationIndex(t.rows, id)
	if idx < 0 {
		return ErrNotFound
	}
	pos := t.rows[idx].Position
	t.rows = slices.Delete(t.rows, idx, idx+1)
	for i := range t.rows {
		if t.rows[i].Position > pos {
			t.rows[i].Position--
		}
	}
	return nil
}

func stationIndex(rows []Station, id string) int {
	for i, row := range rows {
		if row.ID == id {
			return i
		}
	}
	return -1
}

// ReadConfig implements Store. The bool is false when the station does not exist.
func (m *Memory) ReadConfig(ctx context.Context, id string) (Config, bool, error) {
	if err := ctx.Err(); err != nil {
		return Config{}, false, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if !hasStation(m.rows, id) {
		return Config{}, false, nil
	}
	cfg, ok := m.configs[id]
	if !ok {
		return DefaultConfig(), true, nil
	}
	return cloneConfig(cfg), true, nil
}

// SaveConfig implements Store.
func (m *Memory) SaveConfig(ctx context.Context, id string, expectedRevision int, next Config) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if !hasStation(m.rows, id) {
		return ErrNotFound
	}
	current := 0
	if cfg, ok := m.configs[id]; ok {
		current = cfg.Revision
	}
	if expectedRevision != current {
		return ErrRevisionConflict
	}
	if m.configs == nil {
		m.configs = map[string]Config{}
	}
	m.configs[id] = cloneConfig(next)
	return nil
}

func hasStation(rows []Station, id string) bool {
	for _, row := range rows {
		if row.ID == id {
			return true
		}
	}
	return false
}

func cloneStations(in []Station) []Station {
	out := make([]Station, len(in))
	copy(out, in)
	slices.SortFunc(out, func(a, b Station) int { return a.Position - b.Position })
	return out
}
