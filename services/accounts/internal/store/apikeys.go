package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/Izmno/assemble/services/accounts/internal/apikeys" // pragma: allowlist secret
)

// WithUser implements apikeys.Store. The user row is locked for the whole
// callback so creates for that user run one after another.
func (m *MySQL) WithUser(ctx context.Context, userID string, fn func(apikeys.Tx) error) error {
	tx, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	q := New(tx)
	if _, err := q.LockAccountsUser(ctx, userID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return apikeys.ErrNotFound
		}
		return err
	}
	if err := fn(&apiKeyTx{q: q}); err != nil {
		return err
	}
	return tx.Commit()
}

// List implements apikeys.Store.
func (m *MySQL) List(ctx context.Context, userID string) ([]apikeys.Key, error) {
	if _, err := m.q.GetUser(ctx, userID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, apikeys.ErrNotFound
		}
		return nil, err
	}
	rows, err := m.q.ListApiKeysByUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]apikeys.Key, 0, len(rows))
	for _, row := range rows {
		out = append(out, toAPIKey(row.ID, row.UserID, row.Name, row.Prefix, row.CreatedAt, row.ExpiresAt, row.LastUsedAt))
	}
	return out, nil
}

// Delete implements apikeys.Store. Zero rows is ErrNotFound.
func (m *MySQL) Delete(ctx context.Context, userID, keyID string, deletedAt time.Time) error {
	n, err := m.q.SoftDeleteApiKey(ctx, SoftDeleteApiKeyParams{
		DeletedAt: sql.NullTime{Time: deletedAt, Valid: true},
		ID:        keyID,
		UserID:    userID,
	})
	if err != nil {
		return err
	}
	if n == 0 {
		return apikeys.ErrNotFound
	}
	return nil
}

// FindActive implements apikeys.Store. sql.ErrNoRows is ErrNotFound.
func (m *MySQL) FindActive(ctx context.Context, keyHash string, now time.Time) (apikeys.Key, string, error) {
	row, err := m.q.GetActiveApiKeyByHash(ctx, GetActiveApiKeyByHashParams{
		KeyHash:   keyHash,
		ExpiresAt: now,
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return apikeys.Key{}, "", apikeys.ErrNotFound
		}
		return apikeys.Key{}, "", err
	}
	return toAPIKey(row.ID, row.UserID, row.Name, row.Prefix, row.CreatedAt, row.ExpiresAt, row.LastUsedAt), row.KeyHash, nil
}

// Touch implements apikeys.Store. Zero rows is a nil error, so replicas can
// skip a write that landed inside the last minute.
func (m *MySQL) Touch(ctx context.Context, keyID string, at, notAfter time.Time) error {
	return m.q.TouchApiKey(ctx, TouchApiKeyParams{
		LastUsedAt:   sql.NullTime{Time: at, Valid: true},
		ID:           keyID,
		LastUsedAt_2: sql.NullTime{Time: notAfter, Valid: true},
	})
}

type apiKeyTx struct {
	q *Queries
}

func (t *apiKeyTx) CountActive(ctx context.Context, userID string, now time.Time) (int, error) {
	n, err := t.q.CountActiveApiKeys(ctx, CountActiveApiKeysParams{UserID: userID, ExpiresAt: now})
	if err != nil {
		return 0, err
	}
	return int(n), nil
}

func (t *apiKeyTx) Insert(ctx context.Context, k apikeys.Key, keyHash string) error {
	return t.q.InsertApiKey(ctx, InsertApiKeyParams{
		ID:        k.ID,
		UserID:    k.UserID,
		Name:      k.Name,
		Prefix:    k.Prefix,
		KeyHash:   keyHash,
		CreatedAt: k.CreatedAt,
		ExpiresAt: k.ExpiresAt,
	})
}

func toAPIKey(id, userID, name, prefix string, createdAt, expiresAt time.Time, last sql.NullTime) apikeys.Key {
	var used *time.Time
	if last.Valid {
		t := last.Time.UTC()
		used = &t
	}
	return apikeys.Key{
		ID:         id,
		UserID:     userID,
		Name:       name,
		Prefix:     prefix,
		CreatedAt:  createdAt.UTC(),
		ExpiresAt:  expiresAt.UTC(),
		LastUsedAt: used,
	}
}

var (
	_ apikeys.Store = (*MySQL)(nil)
	_ apikeys.Tx    = (*apiKeyTx)(nil)
)
