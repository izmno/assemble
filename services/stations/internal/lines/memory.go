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

// Lock holds the line mutex. A copy takes this before the station mutex.
func (m *Memory) Lock() { m.mu.Lock() }

// Unlock releases the line mutex.
func (m *Memory) Unlock() { m.mu.Unlock() }

// Snapshot returns the stored lines. The caller must hold Lock.
func (m *Memory) Snapshot() []Line {
	return append([]Line(nil), m.rows...)
}

// Append stores rec. The caller must hold Lock. Limit and taken names
// match Create.
func (m *Memory) Append(rec Line) error {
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

// Drop removes the line with id. The caller must hold Lock. The first
// line is left in place.
func (m *Memory) Drop(id string) {
	if id == FirstID {
		return
	}
	out := make([]Line, 0, len(m.rows))
	for _, row := range m.rows {
		if row.ID != id {
			out = append(out, row)
		}
	}
	m.rows = out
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

// Update implements Store. The lock serializes a rename against concurrent
// creates and patches so unique names stay correct and the last write wins.
func (m *Memory) Update(ctx context.Context, id string, in Patch) (Line, error) {
	if err := ctx.Err(); err != nil {
		return Line{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	idx := -1
	for i, row := range m.rows {
		if row.ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return Line{}, ErrNotFound
	}
	cur := m.rows[idx]
	if !in.HasName || in.Name == nil {
		return cur, nil
	}
	name := *in.Name
	key := strings.ToLower(name)
	for i, row := range m.rows {
		if i != idx && strings.ToLower(row.Name) == key {
			return Line{}, ErrNameTaken
		}
	}
	cur.Name = name
	m.rows[idx] = cur
	return cur, nil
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
