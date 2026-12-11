package line

import (
	"context"
	"slices"
	"sync"
)

// Memory is an in-memory Store. Update holds a lock for the whole callback,
// so concurrent adds keep positions contiguous the same way the MySQL store does.
type Memory struct {
	mu   sync.Mutex
	rows []Station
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

func cloneStations(in []Station) []Station {
	out := make([]Station, len(in))
	copy(out, in)
	slices.SortFunc(out, func(a, b Station) int { return a.Position - b.Position })
	return out
}
