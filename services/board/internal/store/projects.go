package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"time"

	"github.com/go-sql-driver/mysql"

	"github.com/Izmno/assemble/services/board/internal/projects" // pragma: allowlist secret
)

// Projects is the project store. board_projects is not in the query
// generator's schema, so its statements are written here.
type Projects struct {
	db *sql.DB
}

// NewProjects wraps a pool opened with Open.
func NewProjects(db *sql.DB) *Projects {
	return &Projects{db: db}
}

// Create implements projects.Store. The table is locked, the 100-project
// limit is checked before a taken name, and the unique index keeps two
// concurrent inserts of the same name from both succeeding.
func (p *Projects) Create(ctx context.Context, rec projects.Project) error {
	return retryDeadlock(func() error {
		tx, err := p.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }()
		held, err := lockProjects(ctx, tx)
		if err != nil {
			return err
		}
		if len(held) >= projects.MaxProjects {
			return &projects.Invalid{Message: "invalid request"}
		}
		if nameTaken(held, rec.Name, "") {
			return projects.ErrNameTaken
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO board_projects (id, name, description, line_id, created_at) VALUES (?, ?, ?, ?, ?)`,
			rec.ID, rec.Name, nullString(rec.Description), nullString(rec.LineID), rec.CreatedAt.UTC())
		if dupProject(err) {
			return projects.ErrNameTaken
		}
		if err != nil {
			return err
		}
		return tx.Commit()
	})
}

// List implements projects.Store.
func (p *Projects) List(ctx context.Context) ([]projects.Project, error) {
	rows, err := p.db.QueryContext(ctx, `SELECT id, name, description, line_id, created_at FROM board_projects ORDER BY name, id`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []projects.Project{}
	for rows.Next() {
		rec, err := scanProject(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

// LineIDs implements claims.ProjectLines and artifacts project-line lookup.
func (p *Projects) LineIDs(ctx context.Context, ids []string) (map[string]*string, error) {
	return ProjectLineIDs(ctx, p.db, ids)
}

// Get implements projects.Store.
func (p *Projects) Get(ctx context.Context, id string) (projects.Project, error) {
	rec, err := scanProject(p.db.QueryRowContext(ctx, `SELECT id, name, description, line_id, created_at FROM board_projects WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return projects.Project{}, projects.ErrNotFound
	}
	return rec, err
}

// Update implements projects.Store. The write lock is taken first, then
// omitted fields are copied from the row as it is at that moment, so two
// PATCHes of different fields cannot overwrite each other.
func (p *Projects) Update(ctx context.Context, id string, in projects.Patch) (projects.Project, error) {
	var out projects.Project
	err := retryDeadlock(func() error {
		tx, err := p.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }()
		held, err := lockProjects(ctx, tx)
		if err != nil {
			return err
		}
		var cur projects.Project
		found := false
		for _, rec := range held {
			if rec.ID == id {
				cur = rec
				found = true
				break
			}
		}
		if !found {
			return projects.ErrNotFound
		}
		name := cur.Name
		if in.HasName && in.Name != nil {
			name = *in.Name
		}
		desc := cur.Description
		if in.HasDescription {
			desc = in.Description
		}
		lineID := cur.LineID
		if in.HasLineID {
			lineID = in.LineID
		}
		if nameTaken(held, name, id) {
			return projects.ErrNameTaken
		}
		if name != cur.Name || !sameOptional(desc, cur.Description) || !sameOptional(lineID, cur.LineID) {
			_, err = tx.ExecContext(ctx, `UPDATE board_projects SET name = ?, description = ?, line_id = ? WHERE id = ?`,
				name, nullString(desc), nullString(lineID), id)
			if dupProject(err) {
				return projects.ErrNameTaken
			}
			if err != nil {
				return err
			}
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		cur.Name = name
		cur.Description = desc
		cur.LineID = lineID
		out = cur
		return nil
	})
	return out, err
}

func sameOptional(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

type projectScanner interface {
	Scan(dest ...any) error
}

func scanProject(row projectScanner) (projects.Project, error) {
	var rec projects.Project
	var desc, lineID sql.NullString
	if err := row.Scan(&rec.ID, &rec.Name, &desc, &lineID, &rec.CreatedAt); err != nil {
		return projects.Project{}, err
	}
	rec.Description = stringPtr(desc)
	rec.LineID = stringPtr(lineID)
	rec.CreatedAt = rec.CreatedAt.UTC()
	return rec, nil
}

func lockProjects(ctx context.Context, tx *sql.Tx) ([]projects.Project, error) {
	var lockID int
	if err := tx.QueryRowContext(ctx, `SELECT id FROM board_project_lock WHERE id = 1 FOR UPDATE`).Scan(&lockID); err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT id, name, description, line_id, created_at FROM board_projects FOR UPDATE`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var held []projects.Project
	for rows.Next() {
		rec, err := scanProject(rows)
		if err != nil {
			return nil, err
		}
		held = append(held, rec)
	}
	return held, rows.Err()
}

func nameTaken(held []projects.Project, name, skipID string) bool {
	for _, rec := range held {
		if rec.ID != skipID && strings.EqualFold(rec.Name, name) {
			return true
		}
	}
	return false
}

func dupProject(err error) bool {
	var me *mysql.MySQLError
	return errors.As(err, &me) && me.Number == 1062
}

func deadlock(err error) bool {
	var me *mysql.MySQLError
	return errors.As(err, &me) && me.Number == 1213
}

func retryDeadlock(fn func() error) error {
	var err error
	for i := 0; i < 8; i++ {
		err = fn()
		if !deadlock(err) {
			return err
		}
		time.Sleep(time.Duration(i+1) * time.Millisecond)
	}
	return err
}

var _ projects.Store = (*Projects)(nil)
