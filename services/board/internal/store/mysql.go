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
	tx, q, err := beginTx(ctx, m.q)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := q.InsertItem(ctx, InsertItemParams{
		ID:              rec.ID,
		Title:           rec.Title,
		Description:     nullString(rec.Description),
		Source:          nullString(rec.Source),
		CreatedBy:       rec.UserID,
		CreatedAt:       rec.CreatedAt,
		StationID:       nullString(rec.StationID),
		Status:          rec.Status,
		StatusChangedAt: rec.StatusChangedAt,
	}); err != nil {
		return err
	}
	if err := recordChanges(ctx, q, itemChanged(rec.ID, nil, rec.CreatedAt)); err != nil {
		return err
	}
	return tx.Commit()
}

// Get implements items.Store. A missing id is items.ErrItemNotFound.
func (m *MySQL) Get(ctx context.Context, id string) (items.Record, error) {
	row, err := m.q.GetItem(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return items.Record{}, items.ErrItemNotFound
	}
	if err != nil {
		return items.Record{}, err
	}
	return recordFrom(row.ID, row.Title, row.Description, row.Source, row.CreatedBy,
		row.CreatedAt, row.StationID, row.Status, row.StatusChangedAt), nil
}

// List implements items.Store. Inbox wins when both Inbox and StationID are
// set. Each query returns at most 200 rows, newest first, with later inserts
// first when created_at ties.
func (m *MySQL) List(ctx context.Context, f items.Filter) ([]items.Record, error) {
	switch {
	case f.Inbox:
		rows, err := m.q.ListInboxItems(ctx)
		return records(rows, err, func(row ListInboxItemsRow) items.Record {
			return recordFrom(row.ID, row.Title, row.Description, row.Source, row.CreatedBy,
				row.CreatedAt, row.StationID, row.Status, row.StatusChangedAt)
		})
	case f.StationID != "":
		rows, err := m.q.ListStationItems(ctx, sql.NullString{String: f.StationID, Valid: true})
		return records(rows, err, func(row ListStationItemsRow) items.Record {
			return recordFrom(row.ID, row.Title, row.Description, row.Source, row.CreatedBy,
				row.CreatedAt, row.StationID, row.Status, row.StatusChangedAt)
		})
	default:
		rows, err := m.q.ListItems(ctx)
		return records(rows, err, func(row ListItemsRow) items.Record {
			return recordFrom(row.ID, row.Title, row.Description, row.Source, row.CreatedBy,
				row.CreatedAt, row.StationID, row.Status, row.StatusChangedAt)
		})
	}
}

func records[T any](rows []T, err error, conv func(T) items.Record) ([]items.Record, error) {
	if err != nil {
		return nil, err
	}
	out := make([]items.Record, 0, len(rows))
	for _, row := range rows {
		out = append(out, conv(row))
	}
	return out, nil
}

func recordFrom(id, title string, description, source sql.NullString, createdBy string, createdAt time.Time, stationID sql.NullString, status string, statusChangedAt time.Time) items.Record {
	return items.Record{
		ID:              id,
		Title:           title,
		Description:     stringPtr(description),
		Source:          stringPtr(source),
		UserID:          createdBy,
		CreatedAt:       createdAt.UTC(),
		StationID:       stringPtr(stationID),
		Status:          status,
		StatusChangedAt: statusChangedAt.UTC(),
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

var _ items.Store = (*MySQL)(nil)
