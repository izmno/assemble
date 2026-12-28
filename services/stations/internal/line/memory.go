package line

import (
	"context"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// AgentLookup returns the current name of an agent. The bool is false when
// no agent has that id.
type AgentLookup func(id string) (name string, ok bool)

// WorkerAccess reads and writes the agents that back builder.instructions.
type WorkerAccess interface {
	Instructions(id string) (string, bool)
	Count() int
	NameTaken(name string) bool
	CreateWorker(name, instructions string, now time.Time) (string, error)
	SetInstructions(id, instructions string, now time.Time) error
}

type localWorker struct {
	name         string
	instructions string
}

// Memory is an in-memory Store. Update holds a lock for the whole callback,
// so concurrent adds keep positions contiguous the same way the MySQL store does.
type Memory struct {
	mu        sync.Mutex
	rows      []Station
	configs   map[string]Config
	revisions map[string][]storedRevision
	agents    AgentLookup
	workers   WorkerAccess
	local     map[string]localWorker
}

// SetAgents looks up worker names in the agents store. List and Update use
// the current name, so a rename is visible without rewriting stations.
func (m *Memory) SetAgents(lookup AgentLookup) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.agents = lookup
}

// SetWorkers binds the agent store used when config reads and writes
// builder.instructions. When unset, Memory keeps workers of its own.
func (m *Memory) SetWorkers(workers WorkerAccess) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.workers = workers
}

type storedRevision struct {
	cfg     Config
	savedBy *string
	changed []string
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
	return m.resolve(cloneStations(m.rows)), nil
}

// Update implements Store.
func (m *Memory) Update(ctx context.Context, fn func(Tx) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	configs, revisions := cloneConfigs(m.configs), cloneRevisions(m.revisions)
	tx := &memTx{rows: cloneStations(m.rows), agents: m.agents, mem: m}
	if err := fn(tx); err != nil {
		m.configs, m.revisions = configs, revisions
		return err
	}
	m.rows = tx.rows
	return nil
}

type memTx struct {
	rows   []Station
	agents AgentLookup
	mem    *Memory
}

func (t *memTx) Stations(ctx context.Context) ([]Station, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return resolveWorkers(cloneStations(t.rows), t.agents), nil
}

func (t *memTx) ShiftFrom(ctx context.Context, lineID string, position int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	for i := range t.rows {
		if t.rows[i].LineID == lineID && t.rows[i].Position >= position {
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
	if in.HasWorkerID {
		oldText := t.mem.workerText(id)
		if err := t.setWorker(idx, in.WorkerID); err != nil {
			return err
		}
		newText := t.workerText(idx)
		if newText != oldText {
			now := time.Now().UTC().Truncate(time.Microsecond)
			t.mem.recordBuilderHistory(id, newText, in.SavedBy, now)
		}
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

func (t *memTx) setWorker(idx int, workerID *string) error {
	if workerID == nil {
		t.rows[idx].Worker = nil
		return nil
	}
	id, err := cleanWorkerID(*workerID)
	if err != nil {
		return err
	}
	if t.agents == nil {
		return &Invalid{Message: "invalid request"}
	}
	name, ok := t.agents(id)
	if !ok {
		return &Invalid{Message: "invalid request"}
	}
	t.rows[idx].Worker = &WorkerRef{ID: id, Name: name}
	return nil
}

func (m *Memory) resolve(rows []Station) []Station {
	return resolveWorkers(rows, m.agents)
}

func resolveWorkers(rows []Station, lookup AgentLookup) []Station {
	if lookup == nil {
		return rows
	}
	for i := range rows {
		if rows[i].Worker == nil {
			continue
		}
		name, ok := lookup(rows[i].Worker.ID)
		if !ok {
			continue
		}
		w := *rows[i].Worker
		w.Name = name
		rows[i].Worker = &w
	}
	return rows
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
	lineID := t.rows[idx].LineID
	t.rows = slices.Delete(t.rows, idx, idx+1)
	for i := range t.rows {
		if t.rows[i].LineID == lineID && t.rows[i].Position > pos {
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
		cfg = DefaultConfig()
	} else {
		cfg = cloneConfig(cfg)
	}
	cfg.Builder.Instructions = m.workerText(id)
	return cfg, true, nil
}

// SaveConfig implements Store.
func (m *Memory) SaveConfig(ctx context.Context, id string, expectedRevision int, next Config, savedBy *string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	idx := stationIndex(m.rows, id)
	if idx < 0 {
		return ErrNotFound
	}
	prev := DefaultConfig()
	current := 0
	if cfg, ok := m.configs[id]; ok {
		prev = cfg
		current = cfg.Revision
	}
	prev.Builder.Instructions = m.workerText(id)
	if expectedRevision != current {
		return ErrRevisionConflict
	}
	hadWorker := m.rows[idx].Worker != nil
	workerID := ""
	if hadWorker {
		workerID = m.rows[idx].Worker.ID
	}
	if err := m.writeWorker(idx, next); err != nil {
		return err
	}
	if m.configs == nil {
		m.configs = map[string]Config{}
	}
	if m.revisions == nil {
		m.revisions = map[string][]storedRevision{}
	}
	stored := cloneConfig(next)
	m.configs[id] = stored
	m.revisions[id] = append(m.revisions[id], storedRevision{
		cfg:     stored,
		savedBy: cloneSavedBy(savedBy),
		changed: ChangedSections(prev, next),
	})
	if hadWorker && next.Builder.Instructions != prev.Builder.Instructions {
		now := time.Now().UTC()
		if next.UpdatedAt != nil {
			now = next.UpdatedAt.UTC()
		}
		m.propagateBuilderHistory(workerID, id, next.Builder.Instructions, savedBy, now)
	}
	return nil
}

func (t *memTx) workerText(idx int) string {
	if idx < 0 || idx >= len(t.rows) || t.rows[idx].Worker == nil {
		return ""
	}
	id := t.rows[idx].Worker.ID
	if t.mem.workers != nil {
		text, ok := t.mem.workers.Instructions(id)
		if !ok {
			return ""
		}
		return text
	}
	return t.mem.local[id].instructions
}

// Lock holds the line mutex. Agent updates take this before the agent mutex.
func (m *Memory) Lock() { m.mu.Lock() }

// Unlock releases the line mutex.
func (m *Memory) Unlock() { m.mu.Unlock() }

// RecordAgentBuilderChange appends a builder revision on every active station
// assigned to agentID. The caller must hold Lock.
func (m *Memory) RecordAgentBuilderChange(agentID, text string, savedBy *string, now time.Time) {
	m.propagateBuilderHistory(agentID, "", text, savedBy, now)
}

func (m *Memory) propagateBuilderHistory(workerID, exceptID, text string, savedBy *string, now time.Time) {
	ids := make([]string, 0)
	for _, row := range m.rows {
		if row.Worker != nil && row.Worker.ID == workerID && row.ID != exceptID {
			ids = append(ids, row.ID)
		}
	}
	sort.Strings(ids)
	for _, id := range ids {
		m.recordBuilderHistory(id, text, savedBy, now)
	}
}

func (m *Memory) recordBuilderHistory(stationID, newBuilderText string, savedBy *string, now time.Time) {
	if m.configs == nil {
		m.configs = map[string]Config{}
	}
	if m.revisions == nil {
		m.revisions = map[string][]storedRevision{}
	}
	now = now.UTC()
	cfg, saved := m.configs[stationID]
	if !saved {
		cfg = Config{SendBack: sendBackNone}
		cfg.Revision = 1
	} else {
		cfg = cloneConfig(cfg)
		cfg.Revision++
	}
	cfg.Builder.Instructions = newBuilderText
	cfg.UpdatedAt = &now
	m.configs[stationID] = cfg
	m.revisions[stationID] = append(m.revisions[stationID], storedRevision{
		cfg:     cloneConfig(cfg),
		savedBy: cloneSavedBy(savedBy),
		changed: []string{"builder"},
	})
}

func (m *Memory) workerText(stationID string) string {
	idx := stationIndex(m.rows, stationID)
	if idx < 0 || m.rows[idx].Worker == nil {
		return ""
	}
	id := m.rows[idx].Worker.ID
	if m.workers != nil {
		text, ok := m.workers.Instructions(id)
		if !ok {
			return ""
		}
		return text
	}
	return m.local[id].instructions
}

func (m *Memory) writeWorker(idx int, next Config) error {
	now := time.Now().UTC()
	if next.UpdatedAt != nil {
		now = next.UpdatedAt.UTC()
	}
	if m.rows[idx].Worker != nil {
		id := m.rows[idx].Worker.ID
		if m.workers != nil {
			current, ok := m.workers.Instructions(id)
			if !ok || current == next.Builder.Instructions {
				return nil
			}
			return m.workers.SetInstructions(id, next.Builder.Instructions, now)
		}
		cur := m.local[id]
		if cur.instructions == next.Builder.Instructions {
			return nil
		}
		cur.instructions = next.Builder.Instructions
		m.local[id] = cur
		return nil
	}
	if next.Builder.Instructions == "" {
		return nil
	}
	if m.workerCount() >= maxWorkers {
		return &Invalid{Message: "invalid request"}
	}
	var id, name string
	var err error
	for i := 0; i < 8; i++ {
		if m.workerCount() >= maxWorkers {
			return &Invalid{Message: "invalid request"}
		}
		name = AutoWorkerName(m.rows[idx].Name, m.workerNameTaken)
		id, err = m.createWorker(name, next.Builder.Instructions, now)
		if err == nil {
			m.rows[idx].Worker = &WorkerRef{ID: id, Name: name}
			return nil
		}
		if m.workerCount() >= maxWorkers {
			return &Invalid{Message: "invalid request"}
		}
	}
	return err
}

func (m *Memory) workerCount() int {
	if m.workers != nil {
		return m.workers.Count()
	}
	return len(m.local)
}

func (m *Memory) workerNameTaken(name string) bool {
	if m.workers != nil {
		return m.workers.NameTaken(name)
	}
	for _, worker := range m.local {
		if strings.EqualFold(worker.name, name) {
			return true
		}
	}
	return false
}

func (m *Memory) createWorker(name, instructions string, now time.Time) (string, error) {
	if m.workers != nil {
		id, err := m.workers.CreateWorker(name, instructions, now)
		if err != nil && m.workers.Count() >= maxWorkers {
			return "", &Invalid{Message: "invalid request"}
		}
		return id, err
	}
	if m.local == nil {
		m.local = map[string]localWorker{}
	}
	id := uuid.NewString()
	m.local[id] = localWorker{name: name, instructions: instructions}
	return id, nil
}

// ListRevisions implements Store.
func (m *Memory) ListRevisions(ctx context.Context, id string) ([]Revision, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if !hasStation(m.rows, id) {
		return nil, false, nil
	}
	rows := m.revisions[id]
	start := 0
	if len(rows) > 100 {
		start = len(rows) - 100
	}
	out := make([]Revision, 0, len(rows)-start)
	for i := len(rows) - 1; i >= start; i-- {
		out = append(out, toRevision(rows[i]))
	}
	return out, true, nil
}

// ReadRevision implements Store.
func (m *Memory) ReadRevision(ctx context.Context, id string, revision int) (Config, bool, bool, error) {
	if err := ctx.Err(); err != nil {
		return Config{}, false, false, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if !hasStation(m.rows, id) {
		return Config{}, false, false, nil
	}
	for _, row := range m.revisions[id] {
		if row.cfg.Revision == revision {
			return cloneConfig(row.cfg), true, true, nil
		}
	}
	return Config{}, true, false, nil
}

func toRevision(row storedRevision) Revision {
	rev := Revision{
		Number:  row.cfg.Revision,
		SavedBy: cloneSavedBy(row.savedBy),
		Changed: cloneStrings(row.changed),
	}
	if row.cfg.UpdatedAt != nil {
		rev.SavedAt = row.cfg.UpdatedAt.UTC()
	}
	return rev
}

func cloneSavedBy(savedBy *string) *string {
	if savedBy == nil {
		return nil
	}
	v := *savedBy
	return &v
}

func cloneStrings(in []string) []string {
	out := make([]string, len(in))
	copy(out, in)
	return out
}

func hasStation(rows []Station, id string) bool {
	for _, row := range rows {
		if row.ID == id {
			return true
		}
	}
	return false
}

func cloneConfigs(in map[string]Config) map[string]Config {
	if in == nil {
		return nil
	}
	out := make(map[string]Config, len(in))
	for id, cfg := range in {
		out[id] = cloneConfig(cfg)
	}
	return out
}

func cloneRevisions(in map[string][]storedRevision) map[string][]storedRevision {
	if in == nil {
		return nil
	}
	out := make(map[string][]storedRevision, len(in))
	for id, rows := range in {
		copied := make([]storedRevision, len(rows))
		for i, row := range rows {
			copied[i] = storedRevision{cfg: cloneConfig(row.cfg), savedBy: cloneSavedBy(row.savedBy), changed: cloneStrings(row.changed)}
		}
		out[id] = copied
	}
	return out
}

func cloneStations(in []Station) []Station {
	out := make([]Station, len(in))
	for i, row := range in {
		out[i] = row
		if row.Worker != nil {
			w := *row.Worker
			out[i].Worker = &w
		}
	}
	slices.SortFunc(out, func(a, b Station) int { return a.Position - b.Position })
	return out
}
