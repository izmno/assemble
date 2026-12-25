package agents

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// HistorySink records station history after an agent's instructions change.
// Lock is taken before the agent mutex so memory updates share one lock order.
type HistorySink interface {
	Lock()
	Unlock()
	RecordAgentBuilderChange(agentID, text string, savedBy *string, now time.Time)
}

// Memory is an in-memory Store. Create holds a lock for the whole write,
// so concurrent creates keep the 100-agent cap and unique names the same
// way the MySQL store does.
type Memory struct {
	mu      sync.Mutex
	rows    []Agent
	history HistorySink
}

// SetHistory records builder history on stations that use an edited agent.
func (m *Memory) SetHistory(history HistorySink) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.history = history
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

// Update implements Store.
func (m *Memory) Update(ctx context.Context, id string, in Patch) (Agent, error) {
	if err := ctx.Err(); err != nil {
		return Agent{}, err
	}
	m.mu.Lock()
	history := m.history
	m.mu.Unlock()
	if history != nil {
		history.Lock()
		defer history.Unlock()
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
		return Agent{}, ErrNotFound
	}
	cur := m.rows[idx]
	if in.Revision != cur.Revision {
		return Agent{}, ErrRevisionConflict
	}
	name, instructions := patched(cur, in)
	if in.HasName {
		key := strings.ToLower(name)
		for i, row := range m.rows {
			if i != idx && strings.ToLower(row.Name) == key {
				return Agent{}, ErrNameTaken
			}
		}
	}
	if name == cur.Name && instructions == cur.Instructions {
		return cur, nil
	}
	changed := instructions != cur.Instructions
	cur.Name = name
	cur.Instructions = instructions
	cur.Revision++
	cur.UpdatedAt = time.Now().UTC().Truncate(time.Microsecond)
	m.rows[idx] = cur
	if changed && history != nil {
		history.RecordAgentBuilderChange(id, instructions, in.SavedBy, cur.UpdatedAt)
	}
	return cur, nil
}

// Name returns the current name of the agent with id. The bool is false
// when no agent has that id.
func (m *Memory) Name(id string) (string, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, row := range m.rows {
		if row.ID == id {
			return row.Name, true
		}
	}
	return "", false
}

// Instructions returns the current instructions of the agent with id.
func (m *Memory) Instructions(id string) (string, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, row := range m.rows {
		if row.ID == id {
			return row.Instructions, true
		}
	}
	return "", false
}

// Count returns how many agents are stored.
func (m *Memory) Count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.rows)
}

// NameTaken reports whether name is already stored, ignoring case.
func (m *Memory) NameTaken(name string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := strings.ToLower(name)
	for _, row := range m.rows {
		if strings.ToLower(row.Name) == key {
			return true
		}
	}
	return false
}

// CreateWorker stores a worker used by a station config save. The 100-agent
// limit is checked before a taken name.
func (m *Memory) CreateWorker(name, instructions string, now time.Time) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.rows) >= MaxAgents {
		return "", &Invalid{Message: "invalid request"}
	}
	key := strings.ToLower(name)
	for _, row := range m.rows {
		if strings.ToLower(row.Name) == key {
			return "", ErrNameTaken
		}
	}
	id := uuid.NewString()
	m.rows = append(m.rows, Agent{
		ID:           id,
		Name:         name,
		Instructions: instructions,
		Revision:     1,
		UpdatedAt:    now.UTC().Truncate(time.Microsecond),
	})
	return id, nil
}

// SetInstructions replaces instructions when they differ and bumps revision.
func (m *Memory) SetInstructions(id, instructions string, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, row := range m.rows {
		if row.ID != id {
			continue
		}
		if row.Instructions == instructions {
			return nil
		}
		row.Instructions = instructions
		row.Revision++
		row.UpdatedAt = now.UTC().Truncate(time.Microsecond)
		m.rows[i] = row
		return nil
	}
	return ErrNotFound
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
