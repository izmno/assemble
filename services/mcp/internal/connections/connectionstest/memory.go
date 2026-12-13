// Package connectionstest is an in-memory connections.Store for tests.
// The server does not import it.
package connectionstest

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/Izmno/assemble/services/mcp/internal/connections" // pragma: allowlist secret
)

// Memory is an in-memory connections.Store.
type Memory struct {
	mu   sync.Mutex
	rows map[string]map[string]connections.Record
}

// New returns an empty store.
func New() *Memory {
	return &Memory{rows: map[string]map[string]connections.Record{}}
}

// Get implements connections.Store.
func (m *Memory) Get(_ context.Context, userID, clientKey string) (connections.Record, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.rows[userID][clientKey]
	if !ok {
		return connections.Record{}, false, nil
	}
	return clone(rec), true, nil
}

// Upsert implements connections.Store.
// A duplicate user and client keeps the stored id. ended_at is cleared only
// when revoked_before is nil or before issuedAt.
func (m *Memory) Upsert(_ context.Context, rec connections.Record, issuedAt time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	byUser, ok := m.rows[rec.UserID]
	if !ok {
		byUser = map[string]connections.Record{}
		m.rows[rec.UserID] = byUser
	}
	prev, exists := byUser[rec.ClientKey]
	if !exists {
		byUser[rec.ClientKey] = clone(rec)
		return nil
	}
	prev.ClientName = rec.ClientName
	prev.ClientVersion = rec.ClientVersion
	prev.ConnectedAt = rec.ConnectedAt.UTC()
	prev.LastActivityAt = rec.LastActivityAt.UTC()
	if prev.RevokedBefore == nil || prev.RevokedBefore.Before(issuedAt) {
		prev.EndedAt = nil
	}
	byUser[rec.ClientKey] = prev
	return nil
}

// List implements connections.Store.
func (m *Memory) List(_ context.Context, userID string, activeSince time.Time, limit int) ([]connections.Record, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []connections.Record{}
	for _, rec := range m.rows[userID] {
		if rec.EndedAt != nil || rec.LastActivityAt.Before(activeSince) {
			continue
		}
		out = append(out, clone(rec))
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].LastActivityAt.Equal(out[j].LastActivityAt) {
			return out[i].LastActivityAt.After(out[j].LastActivityAt)
		}
		return out[i].ID < out[j].ID
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// End implements connections.Store.
func (m *Memory) End(_ context.Context, userID, id string, at, activeSince time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for key, rec := range m.rows[userID] {
		if rec.ID != id || rec.EndedAt != nil || rec.LastActivityAt.Before(activeSince) {
			continue
		}
		ended := at.UTC()
		revoked := ended
		rec.EndedAt = &ended
		rec.RevokedBefore = &revoked
		m.rows[userID][key] = rec
		return true, nil
	}
	return false, nil
}

func clone(rec connections.Record) connections.Record {
	rec.ConnectedAt = rec.ConnectedAt.UTC()
	rec.LastActivityAt = rec.LastActivityAt.UTC()
	if rec.EndedAt != nil {
		t := rec.EndedAt.UTC()
		rec.EndedAt = &t
	}
	if rec.RevokedBefore != nil {
		t := rec.RevokedBefore.UTC()
		rec.RevokedBefore = &t
	}
	return rec
}

var _ connections.Store = (*Memory)(nil)
