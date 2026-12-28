package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/go-sql-driver/mysql"

	"github.com/Izmno/assemble/services/stations/internal/lines" // pragma: allowlist secret
)

// Lines is the line store. stations_lines is queried here rather than
// through sqlc, matching stations_agents.
type Lines struct {
	db        *sql.DB
	failAfter int
}

// NewLines wraps a pool opened with Open.
func NewLines(db *sql.DB) *Lines {
	return &Lines{db: db}
}

// Create implements lines.Store. The table is locked, the 20-line
// limit is checked before a taken name, and the unique index keeps two
// concurrent inserts of the same name from both succeeding.
func (s *Lines) Create(ctx context.Context, rec lines.Line) error {
	return retryDeadlock(func() error {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }()
		held, err := lockLines(ctx, tx)
		if err != nil {
			return err
		}
		if len(held) >= lines.MaxLines {
			return &lines.Invalid{Message: "invalid request"}
		}
		if lineNameTaken(held, rec.Name) {
			return lines.ErrNameTaken
		}
		var seq int
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(seq), 0) + 1 FROM stations_lines`).Scan(&seq); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO stations_lines (id, name, name_key, is_first, seq, created_at) VALUES (?, ?, ?, 0, ?, ?)`,
			rec.ID, rec.Name, strings.ToLower(rec.Name), seq, rec.CreatedAt.UTC())
		if dupLine(err) {
			return lines.ErrNameTaken
		}
		if err != nil {
			return err
		}
		return tx.Commit()
	})
}

// List implements lines.Store. The first line is first even if its name
// later changes. The others follow in creation order.
func (s *Lines) List(ctx context.Context) ([]lines.Line, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, name, created_at, is_first, seq
		FROM stations_lines
		ORDER BY seq ASC`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []lines.Line{}
	for rows.Next() {
		rec, err := scanLine(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

type lineScanner interface {
	Scan(dest ...any) error
}

func scanLine(row lineScanner) (lines.Line, error) {
	var rec lines.Line
	var first int
	if err := row.Scan(&rec.ID, &rec.Name, &rec.CreatedAt, &first, &rec.Seq); err != nil {
		return lines.Line{}, err
	}
	rec.CreatedAt = rec.CreatedAt.UTC()
	rec.First = first == 1
	return rec, nil
}

func lockLines(ctx context.Context, tx *sql.Tx) ([]lines.Line, error) {
	var lockID int
	if err := tx.QueryRowContext(ctx, `SELECT id FROM stations_lines_lock WHERE id = 1 FOR UPDATE`).Scan(&lockID); err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT id, name, created_at, is_first, seq FROM stations_lines FOR UPDATE`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var held []lines.Line
	for rows.Next() {
		rec, err := scanLine(rows)
		if err != nil {
			return nil, err
		}
		held = append(held, rec)
	}
	return held, rows.Err()
}

// Update implements lines.Store. The lock serializes a rename against
// concurrent creates and patches so unique names stay correct and the
// last write of the same line wins.
func (s *Lines) Update(ctx context.Context, id string, in lines.Patch) (lines.Line, error) {
	var out lines.Line
	err := retryDeadlock(func() error {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }()
		held, err := lockLines(ctx, tx)
		if err != nil {
			return err
		}
		idx := -1
		for i, rec := range held {
			if rec.ID == id {
				idx = i
				break
			}
		}
		if idx < 0 {
			return lines.ErrNotFound
		}
		rec := held[idx]
		if !in.HasName || in.Name == nil {
			out = rec
			return tx.Commit()
		}
		name := *in.Name
		if lineNameTakenExcept(held, name, id) {
			return lines.ErrNameTaken
		}
		_, err = tx.ExecContext(ctx, `UPDATE stations_lines SET name = ?, name_key = ? WHERE id = ?`,
			name, strings.ToLower(name), id)
		if dupLine(err) {
			return lines.ErrNameTaken
		}
		if err != nil {
			return err
		}
		rec.Name = name
		out = rec
		return tx.Commit()
	})
	if err != nil {
		return lines.Line{}, err
	}
	return out, nil
}

func lineNameTaken(held []lines.Line, name string) bool {
	return lineNameTakenExcept(held, name, "")
}

func lineNameTakenExcept(held []lines.Line, name, exceptID string) bool {
	key := strings.ToLower(name)
	for _, rec := range held {
		if rec.ID != exceptID && strings.ToLower(rec.Name) == key {
			return true
		}
	}
	return false
}

func dupLine(err error) bool {
	var me *mysql.MySQLError
	return errors.As(err, &me) && me.Number == 1062
}

var _ lines.Store = (*Lines)(nil)
