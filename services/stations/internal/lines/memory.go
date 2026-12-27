package lines

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"
)

// Memory is an in-memory Store. It starts with the first line named
// Main line. Create holds a lock for the whole write, so concurrent
// creates keep the 20-line cap and unique names the same way MySQL does.
type Memory struct {
	mu   sync.Mutex
	rows []Line
}

// NewMemory returns a store that already holds the first line.
func NewMemory() *Memory {
	return &Memory{rows: []Line{{
		ID:        FirstID,
		Name:      FirstName,
		CreatedAt: time.Now().UTC().Truncate(time.Microsecond),
		First:     true,
		Seq:       1,
	}}}
}

// Create implements Store.
func (m *Memory) Create(ctx context.Context, rec Line) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.rows) >= MaxLines {
		return &Invalid{Message: "invalid request"}
	}
	key := strings.ToLower(rec.Name)
	for _, row := range m.rows {
		if strings.ToLower(row.Name) == key {
			return ErrNameTaken
		}
	}
	rec.First = false
	rec.Seq = len(m.rows) + 1
	m.rows = append(m.rows, rec)
	return nil
}

// List implements Store.
func (m *Memory) List(ctx context.Context) ([]Line, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	out := append([]Line(nil), m.rows...)
	sortLines(out)
	return out, nil
}

// Rename changes a stored line name. Tests use it to prove list order
// does not depend on the first line still being named Main line.
func (m *Memory) Rename(id, name string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, row := range m.rows {
		if row.ID == id {
			m.rows[i].Name = name
			return
		}
	}
}

func sortLines(rows []Line) {
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].Seq != rows[j].Seq {
			return rows[i].Seq < rows[j].Seq
		}
		return rows[i].ID < rows[j].ID
	})
}

var _ Store = (*Memory)(nil)
