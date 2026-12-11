package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/go-sql-driver/mysql"

	"github.com/Izmno/assemble/services/board/internal/items" // pragma: allowlist secret
)

// noReferencedRow is MySQL ER_NO_REFERENCED_ROW_2.
const noReferencedRow uint16 = 1452

// MySQL implements items.Store.
type MySQL struct {
	q *Queries
}

// NewMySQL wraps a pool. The pool must be opened with parseTime enabled;
// Open does that.
func NewMySQL(db *sql.DB) *MySQL {
	return &MySQL{q: New(db)}
}

// Open returns a pool. parseTime and a UTC location are forced so DATETIME
// values scan as time.Time. multiStatements stays off for request queries.
func Open(dsn string) (*sql.DB, error) {
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil {
		return nil, fmt.Errorf("parse dsn: %w", err)
	}
	cfg.ParseTime = true
	if cfg.Loc == nil {
		cfg.Loc = time.UTC
	}
	if cfg.Collation == "" {
		cfg.Collation = "utf8mb4_unicode_ci"
	}
	cfg.MultiStatements = false
	db, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(10)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(30 * time.Minute)
	return db, nil
}

// Wait pings until the database answers or the timeout elapses.
func Wait(ctx context.Context, db *sql.DB, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var last error
	for {
		last = db.PingContext(ctx)
		if last == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("mysql not ready: %w", last)
		case <-time.After(time.Second):
		}
	}
}

// Insert implements items.Store.
func (m *MySQL) Insert(ctx context.Context, rec items.Record) error {
	err := m.q.InsertItem(ctx, InsertItemParams{
		ID:          rec.ID,
		Title:       rec.Title,
		Description: nullString(rec.Description),
		Source:      nullString(rec.Source),
		CreatedBy:   rec.UserID,
		CreatedAt:   rec.CreatedAt,
	})
	if isNoReference(err) {
		return items.ErrNotFound
	}
	return err
}

// Get implements items.Store.
func (m *MySQL) Get(ctx context.Context, id string) (items.Item, error) {
	row, err := m.q.GetItem(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return items.Item{}, items.ErrNotFound
	}
	if err != nil {
		return items.Item{}, err
	}
	return toItem(row.ID, row.Title, row.Description, row.Source, row.DisplayName, row.CreatedAt), nil
}

// List implements items.Store. The query already returns at most 200 rows,
// newest first, with later inserts first when created_at ties.
func (m *MySQL) List(ctx context.Context) ([]items.Item, error) {
	rows, err := m.q.ListItems(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]items.Item, 0, len(rows))
	for _, row := range rows {
		out = append(out, toItem(row.ID, row.Title, row.Description, row.Source, row.DisplayName, row.CreatedAt))
	}
	return out, nil
}

func toItem(id, title string, description, source sql.NullString, displayName string, createdAt time.Time) items.Item {
	return items.Item{
		ID:          id,
		Title:       title,
		Description: stringPtr(description),
		Source:      stringPtr(source),
		CreatedBy:   displayName,
		CreatedAt:   createdAt.UTC(),
	}
}

func nullString(v *string) sql.NullString {
	if v == nil || *v == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: *v, Valid: true}
}

func stringPtr(v sql.NullString) *string {
	if !v.Valid || v.String == "" {
		return nil
	}
	s := v.String
	return &s
}

func isNoReference(err error) bool {
	var me *mysql.MySQLError
	return errors.As(err, &me) && me.Number == noReferencedRow
}

var _ items.Store = (*MySQL)(nil)
