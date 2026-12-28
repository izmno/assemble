package line

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Izmno/assemble/services/stations/internal/lines" // pragma: allowlist secret
)

// MemoryLines stores named lines and copies stations in memory. Create,
// List, and Update use the line store. CopyLine holds the line mutex and
// then the station mutex so a copy is stored completely or not at all.
type MemoryLines struct {
	named     *lines.Memory
	stations  *Memory
	failAfter int
}

// NewMemoryLines returns a line store that can copy stations.
func NewMemoryLines(named *lines.Memory, stations *Memory) *MemoryLines {
	return &MemoryLines{named: named, stations: stations}
}

// SetCopyFailAfter makes the next copies fail after n stations have been
// written. Tests use it to check that a failed copy stores nothing.
func (m *MemoryLines) SetCopyFailAfter(n int) {
	m.failAfter = n
}

// Create implements lines.Store.
func (m *MemoryLines) Create(ctx context.Context, rec lines.Line) error {
	return m.named.Create(ctx, rec)
}

// List implements lines.Store.
func (m *MemoryLines) List(ctx context.Context) ([]lines.Line, error) {
	return m.named.List(ctx)
}

// Update implements lines.Store.
func (m *MemoryLines) Update(ctx context.Context, id string, in lines.Patch) (lines.Line, error) {
	return m.named.Update(ctx, id, in)
}

// CopyLine implements lines.Copier.
func (m *MemoryLines) CopyLine(ctx context.Context, rec lines.Line, sourceID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.named.Lock()
	defer m.named.Unlock()
	m.stations.Lock()
	defer m.stations.Unlock()
	held := m.named.Snapshot()
	if len(held) >= lines.MaxLines {
		return &lines.Invalid{Message: "invalid request"}
	}
	if lineNameTaken(held, rec.Name) {
		return lines.ErrNameTaken
	}
	if !lineStored(held, sourceID) {
		return &lines.Invalid{Message: "invalid request"}
	}
	if err := m.named.Append(rec); err != nil {
		return err
	}
	if err := m.stations.copyStationsLocked(sourceID, rec.ID, rec.CreatedAt, m.failAfter); err != nil {
		m.stations.dropLineLocked(rec.ID)
		m.named.Drop(rec.ID)
		return err
	}
	return nil
}

func lineStored(held []lines.Line, id string) bool {
	for _, row := range held {
		if row.ID == id {
			return true
		}
	}
	return false
}

func lineNameTaken(held []lines.Line, name string) bool {
	key := strings.ToLower(name)
	for _, row := range held {
		if strings.ToLower(row.Name) == key {
			return true
		}
	}
	return false
}

func (m *Memory) copyStationsLocked(sourceID, destID string, now time.Time, failAfter int) error {
	src := stationsOn(m.rows, sourceID)
	sort.SliceStable(src, func(i, j int) bool { return src[i].Position < src[j].Position })
	now = now.UTC().Truncate(time.Microsecond)
	copied := 0
	for _, row := range src {
		next := row
		next.ID = uuid.NewString()
		next.LineID = destID
		next.CreatedAt = now
		next.WipLimit = cloneWip(row.WipLimit)
		if row.Worker != nil {
			w := *row.Worker
			next.Worker = &w
		}
		m.rows = append(m.rows, next)
		m.storeCopiedConfig(row.ID, next.ID, now)
		copied++
		if failAfter > 0 && copied >= failAfter {
			return errCopyFailed
		}
	}
	return nil
}

func (m *Memory) storeCopiedConfig(sourceID, destID string, now time.Time) {
	if m.configs == nil {
		m.configs = map[string]Config{}
	}
	if m.revisions == nil {
		m.revisions = map[string][]storedRevision{}
	}
	prev := DefaultConfig()
	prev.Builder.Instructions = m.workerText(sourceID)
	cfg := m.configLocked(sourceID)
	cfg.Revision = 1
	saved := now.UTC()
	cfg.UpdatedAt = &saved
	stored := cloneConfig(cfg)
	m.configs[destID] = stored
	m.revisions[destID] = []storedRevision{{
		cfg:     stored,
		changed: ChangedSections(prev, stored),
	}}
}

func (m *Memory) configLocked(id string) Config {
	cfg, ok := m.configs[id]
	if !ok {
		cfg = DefaultConfig()
	} else {
		cfg = cloneConfig(cfg)
	}
	cfg.Builder.Instructions = m.workerText(id)
	return cfg
}

func (m *Memory) dropLineLocked(lineID string) {
	kept := make([]Station, 0, len(m.rows))
	for _, row := range m.rows {
		if row.LineID == lineID {
			delete(m.configs, row.ID)
			delete(m.revisions, row.ID)
			continue
		}
		kept = append(kept, row)
	}
	m.rows = kept
}

func cloneWip(v *int) *int {
	if v == nil {
		return nil
	}
	n := *v
	return &n
}

var errCopyFailed = &copyFailed{}

type copyFailed struct{}

func (e *copyFailed) Error() string { return "copy failed" }

var _ lines.Store = (*MemoryLines)(nil)
var _ lines.Copier = (*MemoryLines)(nil)
