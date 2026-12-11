package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"

	"github.com/Izmno/assemble/services/stations/internal/line" // pragma: allowlist secret
)

// duplicateKey is the MySQL ER_DUP_ENTRY error number.
const duplicateKey uint16 = 1062

// MySQL implements line.Store.
type MySQL struct {
	db *sql.DB
	q  *Queries
}

// NewMySQL wraps a pool. The pool must be opened with parseTime enabled;
// Open does that.
func NewMySQL(db *sql.DB) *MySQL {
	return &MySQL{db: db, q: New(db)}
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

// List implements line.Store.
func (m *MySQL) List(ctx context.Context) ([]line.Station, error) {
	rows, err := m.q.ListStations(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]line.Station, 0, len(rows))
	for _, row := range rows {
		out = append(out, toStation(row.ID, row.Name, row.Artifact, row.Position, row.CreatedAt))
	}
	return out, nil
}

// Update implements line.Store. The line_lock row is locked for the whole
// callback so concurrent adds run one after another.
func (m *MySQL) Update(ctx context.Context, fn func(line.Tx) error) error {
	tx, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var lockID int
	if err := tx.QueryRowContext(ctx, "SELECT id FROM line_lock WHERE id = 1 FOR UPDATE").Scan(&lockID); err != nil {
		return fmt.Errorf("lock line: %w", err)
	}
	if err := fn(&mysqlTx{q: New(tx)}); err != nil {
		return err
	}
	return tx.Commit()
}

type mysqlTx struct {
	q *Queries
}

func (t *mysqlTx) Stations(ctx context.Context) ([]line.Station, error) {
	rows, err := t.q.ListStationsForUpdate(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]line.Station, 0, len(rows))
	for _, row := range rows {
		out = append(out, toStation(row.ID, row.Name, row.Artifact, row.Position, row.CreatedAt))
	}
	return out, nil
}

func (t *mysqlTx) ShiftFrom(ctx context.Context, position int) error {
	// Increment from the highest position down so the unique position index
	// never sees two rows with the same value mid-update.
	_, err := t.q.db.ExecContext(ctx, `
		UPDATE stations
		SET position = position + 1
		WHERE position >= ?
		ORDER BY position DESC`, position)
	return err
}

func (t *mysqlTx) Insert(ctx context.Context, s line.Station) error {
	err := t.q.InsertStation(ctx, InsertStationParams{
		ID:        s.ID,
		Name:      s.Name,
		NameKey:   strings.ToLower(s.Name),
		Artifact:  s.Artifact,
		Position:  int32(s.Position),
		CreatedAt: s.CreatedAt,
	})
	if isNameDuplicate(err) {
		return line.ErrNameTaken
	}
	return err
}

func toStation(id, name, artifact string, position int32, created time.Time) line.Station {
	return line.Station{
		ID:        id,
		Name:      name,
		Artifact:  artifact,
		Position:  int(position),
		CreatedAt: created.UTC(),
	}
}

func isNameDuplicate(err error) bool {
	var me *mysql.MySQLError
	return errors.As(err, &me) && me.Number == duplicateKey && strings.Contains(me.Message, "stations_name_key")
}

var _ line.Store = (*MySQL)(nil)
