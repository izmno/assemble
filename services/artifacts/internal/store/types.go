package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/go-sql-driver/mysql"

	"github.com/Izmno/assemble/services/artifacts/internal/types" // pragma: allowlist secret
)

// duplicateKey is the MySQL ER_DUP_ENTRY error number.
const duplicateKey uint16 = 1062

// Types implements types.Store.
type Types struct {
	q *Queries
}

// NewTypes wraps a pool.
func NewTypes(db *sql.DB) *Types {
	return &Types{q: New(db)}
}

// Create implements types.Store.
func (t *Types) Create(ctx context.Context, row types.Type) error {
	err := t.q.InsertType(ctx, InsertTypeParams{
		ID:        row.ID,
		Name:      row.Name,
		Kind:      row.Kind,
		Version:   int32(row.Version),
		MediaType: row.MediaType,
		MaxBytes:  nullInt64(row.MaxBytes),
		CreatedBy: nullString(row.CreatedBy),
		CreatedAt: row.CreatedAt,
	})
	if isDuplicate(err) {
		return types.ErrNameTaken
	}
	return err
}

// List implements types.Store.
func (t *Types) List(ctx context.Context) ([]types.Type, error) {
	rows, err := t.q.ListTypes(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]types.Type, 0, len(rows))
	for _, row := range rows {
		out = append(out, toType(row))
	}
	return out, nil
}

// Get implements types.Store.
func (t *Types) Get(ctx context.Context, id string) (types.Type, error) {
	row, err := t.q.GetType(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return types.Type{}, types.ErrNotFound
	}
	if err != nil {
		return types.Type{}, err
	}
	return toType(row), nil
}

func toType(row ArtifactsType) types.Type {
	return types.Type{
		ID:        row.ID,
		Name:      row.Name,
		Kind:      row.Kind,
		Version:   int(row.Version),
		MediaType: row.MediaType,
		MaxBytes:  int64Ptr(row.MaxBytes),
		CreatedBy: stringPtr(row.CreatedBy),
		CreatedAt: row.CreatedAt.UTC(),
	}
}

func nullInt64(v *int64) sql.NullInt64 {
	if v == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: *v, Valid: true}
}

func nullString(v *string) sql.NullString {
	if v == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: *v, Valid: true}
}

func int64Ptr(v sql.NullInt64) *int64 {
	if !v.Valid {
		return nil
	}
	n := v.Int64
	return &n
}

func stringPtr(v sql.NullString) *string {
	if !v.Valid {
		return nil
	}
	s := v.String
	return &s
}

func isDuplicate(err error) bool {
	var me *mysql.MySQLError
	return errors.As(err, &me) && me.Number == duplicateKey
}
