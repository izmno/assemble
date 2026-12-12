package apikeys

import (
	"context"
	"sort"
	"sync"
	"time"
)

// Memory is an in-memory Store. WithUser holds a lock for the whole callback,
// so concurrent creates for one user run one after another.
type Memory struct {
	mu    sync.Mutex
	users map[string]struct{}
	rows  []record
}

type record struct {
	key       Key
	hash      string
	deletedAt *time.Time
}

// NewMemory returns an empty store.
func NewMemory() *Memory {
	return &Memory{users: map[string]struct{}{}}
}

// AddUser records a user the accounts service already knows.
func (m *Memory) AddUser(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.users[id] = struct{}{}
}

// WithUser implements Store.
func (m *Memory) WithUser(ctx context.Context, userID string, fn func(Tx) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.users[userID]; !ok {
		return ErrNotFound
	}
	tx := &memTx{rows: append([]record(nil), m.rows...)}
	if err := fn(tx); err != nil {
		return err
	}
	m.rows = tx.rows
	return nil
}

// List implements Store.
func (m *Memory) List(ctx context.Context, userID string) ([]Key, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.users[userID]; !ok {
		return nil, ErrNotFound
	}
	out := []Key{}
	for _, row := range m.rows {
		if row.key.UserID == userID && row.deletedAt == nil {
			out = append(out, row.key)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	return out, nil
}

// Delete implements Store.
func (m *Memory) Delete(ctx context.Context, userID, keyID string, deletedAt time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.rows {
		row := &m.rows[i]
		if row.key.ID == keyID && row.key.UserID == userID && row.deletedAt == nil {
			at := deletedAt
			row.deletedAt = &at
			return nil
		}
	}
	return ErrNotFound
}

// FindActive implements Store.
func (m *Memory) FindActive(ctx context.Context, keyHash string, now time.Time) (Key, string, error) {
	if err := ctx.Err(); err != nil {
		return Key{}, "", err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, row := range m.rows {
		if row.hash == keyHash && row.deletedAt == nil && row.key.ExpiresAt.After(now) {
			return row.key, row.hash, nil
		}
	}
	return Key{}, "", ErrNotFound
}

// Touch implements Store. Zero matching rows is a nil error.
func (m *Memory) Touch(ctx context.Context, keyID string, at, notAfter time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.rows {
		row := &m.rows[i]
		if row.key.ID != keyID || row.deletedAt != nil {
			continue
		}
		if row.key.LastUsedAt == nil || !row.key.LastUsedAt.After(notAfter) {
			used := at
			row.key.LastUsedAt = &used
		}
		return nil
	}
	return nil
}

type memTx struct {
	rows []record
}

func (t *memTx) CountActive(ctx context.Context, userID string, now time.Time) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	n := 0
	for _, row := range t.rows {
		if row.key.UserID == userID && row.deletedAt == nil && row.key.ExpiresAt.After(now) {
			n++
		}
	}
	return n, nil
}

func (t *memTx) Insert(ctx context.Context, k Key, keyHash string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	t.rows = append(t.rows, record{key: k, hash: keyHash})
	return nil
}

var _ Store = (*Memory)(nil)
var _ Tx = (*memTx)(nil)
