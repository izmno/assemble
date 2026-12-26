package store

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"time"

	"github.com/go-sql-driver/mysql"

	"github.com/Izmno/assemble/services/artifacts/internal/types" // pragma: allowlist secret
)

// duplicateKey is the MySQL ER_DUP_ENTRY error number.
const duplicateKey uint16 = 1062

// Types implements types.Store.
type Types struct {
	db *sql.DB
	q  *Queries
}

// NewTypes wraps a pool.
func NewTypes(db *sql.DB) *Types {
	return &Types{db: db, q: New(db)}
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

// Get implements types.Store. It returns the latest version of the type.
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

// GetVersion implements types.Store.
func (t *Types) GetVersion(ctx context.Context, id string, version int) (types.Type, error) {
	if version < 1 || version > math.MaxInt32 {
		return types.Type{}, types.ErrNotFound
	}
	row, err := t.q.GetTypeVersion(ctx, GetTypeVersionParams{ID: id, Version: int32(version)})
	if errors.Is(err, sql.ErrNoRows) {
		return types.Type{}, types.ErrNotFound
	}
	if err != nil {
		return types.Type{}, err
	}
	return toType(row), nil
}

// AddVersion implements types.Store. It locks every stored row of the type,
// checks the built-in id and baseVersion, then inserts latest+1.
func (t *Types) AddVersion(ctx context.Context, in types.AddVersion, createdAt time.Time) (types.Type, error) {
	tx, err := t.db.BeginTx(ctx, nil)
	if err != nil {
		return types.Type{}, err
	}
	defer func() { _ = tx.Rollback() }()
	q := t.q.WithTx(tx)
	rows, err := q.LockTypeVersions(ctx, in.TypeID)
	if err != nil {
		return types.Type{}, err
	}
	if len(rows) == 0 {
		return types.Type{}, types.ErrNotFound
	}
	latest := toType(rows[0])
	for _, row := range rows[1:] {
		if int(row.Version) > latest.Version {
			latest = toType(row)
		}
	}
	if latest.ID == types.BuiltinID {
		return types.Type{}, types.ErrReadOnly
	}
	if in.BaseVersion != nil && *in.BaseVersion != latest.Version {
		return types.Type{}, types.ErrVersionConflict
	}
	caller := in.Caller
	created := types.Type{
		ID:        latest.ID,
		Name:      latest.Name,
		Kind:      latest.Kind,
		Version:   latest.Version + 1,
		MediaType: latest.MediaType,
		MaxBytes:  in.MaxBytes,
		CreatedBy: &caller,
		CreatedAt: createdAt,
	}
	if err := q.InsertType(ctx, InsertTypeParams{
		ID:        created.ID,
		Name:      created.Name,
		Kind:      created.Kind,
		Version:   int32(created.Version),
		MediaType: created.MediaType,
		MaxBytes:  nullInt64(created.MaxBytes),
		CreatedBy: nullString(created.CreatedBy),
		CreatedAt: created.CreatedAt,
	}); err != nil {
		return types.Type{}, err
	}
	if err := tx.Commit(); err != nil {
		return types.Type{}, err
	}
	return created, nil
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
