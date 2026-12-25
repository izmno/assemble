package agents

import (
	"context"
	"sort"
	"strings"
	"sync"
)

// Memory is an in-memory Store. Create holds a lock for the whole write,
// so concurrent creates keep the 100-agent cap and unique names the same
// way the MySQL store does.
type Memory struct {
	mu   sync.Mutex
	rows []Agent
}

// NewMemory returns an empty agent store.
func NewMemory() *Memory {
	return &Memory{}
}

// Create implements Store.
func (m *Memory) Create(ctx context.Context, a Agent) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.rows) >= MaxAgents {
		return &Invalid{Message: "invalid request"}
	}
	key := strings.ToLower(a.Name)
	for _, row := range m.rows {
		if strings.ToLower(row.Name) == key {
			return ErrNameTaken
		}
	}
	m.rows = append(m.rows, a)
	return nil
}

// List implements Store.
func (m *Memory) List(ctx context.Context) ([]Agent, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	out := append([]Agent(nil), m.rows...)
	sort.Slice(out, func(i, j int) bool {
		a, b := strings.ToLower(out[i].Name), strings.ToLower(out[j].Name)
		if a == b {
			return out[i].ID < out[j].ID
		}
		return a < b
	})
	if out == nil {
		return []Agent{}, nil
	}
	return out, nil
}

var _ Store = (*Memory)(nil)
