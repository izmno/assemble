package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/Izmno/assemble/services/board/internal/projects" // pragma: allowlist secret
)

// GetRules implements projects.Store. The project must exist. A missing
// rules row reads as empty text at revision 0.
func (p *Projects) GetRules(ctx context.Context, id string) (projects.ProjectRules, error) {
	var rec projects.ProjectRules
	var rules sql.NullString
	var revision sql.NullInt64
	err := p.db.QueryRowContext(ctx, `
		SELECT r.rules, r.revision
		FROM board_projects p
		LEFT JOIN board_project_rules r ON r.project_id = p.id
		WHERE p.id = ?`, id).Scan(&rules, &revision)
	if errors.Is(err, sql.ErrNoRows) {
		return projects.ProjectRules{}, projects.ErrNotFound
	}
	if err != nil {
		return projects.ProjectRules{}, err
	}
	if rules.Valid {
		rec.Rules = rules.String
	}
	if revision.Valid {
		rec.Revision = int(revision.Int64)
	}
	return rec, nil
}

// PutRules implements projects.Store. The project row is locked first so
// two writes at the same revision cannot both succeed.
func (p *Projects) PutRules(ctx context.Context, id, rules string, revision int) (projects.ProjectRules, error) {
	var out projects.ProjectRules
	err := retryDeadlock(func() error {
		tx, err := p.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }()
		var locked string
		err = tx.QueryRowContext(ctx, `SELECT id FROM board_projects WHERE id = ? FOR UPDATE`, id).Scan(&locked)
		if errors.Is(err, sql.ErrNoRows) {
			return projects.ErrNotFound
		}
		if err != nil {
			return err
		}
		cur := projects.ProjectRules{}
		err = tx.QueryRowContext(ctx, `SELECT rules, revision FROM board_project_rules WHERE project_id = ?`, id).Scan(&cur.Rules, &cur.Revision)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if revision != cur.Revision {
			return projects.ErrStaleRevision
		}
		if rules == cur.Rules {
			if err := tx.Commit(); err != nil {
				return err
			}
			out = cur
			return nil
		}
		next := projects.ProjectRules{Rules: rules, Revision: cur.Revision + 1}
		now := time.Now().UTC().Truncate(time.Microsecond)
		_, err = tx.ExecContext(ctx, `
			INSERT INTO board_project_rules (project_id, rules, revision, updated_at)
			VALUES (?, ?, ?, ?)
			ON DUPLICATE KEY UPDATE rules = VALUES(rules), revision = VALUES(revision), updated_at = VALUES(updated_at)`,
			id, next.Rules, next.Revision, now)
		if err != nil {
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		out = next
		return nil
	})
	return out, err
}
