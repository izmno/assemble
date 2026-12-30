package store

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"strings"
	"time"

	"github.com/Izmno/assemble/services/board/internal/projects" // pragma: allowlist secret
)

// RulesByProjectIDs loads rules for the given project ids in one query.
// A project with no row in board_project_rules is omitted; callers treat
// that as empty rules. An empty id list returns an empty map.
func (p *Projects) RulesByProjectIDs(ctx context.Context, ids []string) (map[string]string, error) {
	return rulesByProjectIDs(ctx, p.db, ids)
}

func rulesByProjectIDs(ctx context.Context, db DBTX, ids []string) (map[string]string, error) {
	out := map[string]string{}
	if len(ids) == 0 {
		return out, nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := db.QueryContext(ctx, `SELECT project_id, rules FROM board_project_rules WHERE project_id IN (?`+strings.Repeat(",?", len(ids)-1)+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id, rules string
		if err := rows.Scan(&id, &rules); err != nil {
			return nil, err
		}
		out[id] = rules
	}
	return out, rows.Err()
}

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
// two writes at the same revision cannot both succeed. A text change
// records the new rules text in board_project_rules_revisions in the same
// transaction.
func (p *Projects) PutRules(ctx context.Context, id, rules string, revision int, savedBy *string) (projects.ProjectRules, error) {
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
		var saved any
		if savedBy != nil {
			saved = *savedBy
		}
		_, err = tx.ExecContext(ctx, `
			INSERT INTO board_project_rules_revisions (project_id, revision, rules, saved_by, saved_at)
			VALUES (?, ?, ?, ?, ?)`,
			id, next.Revision, next.Rules, saved, now)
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

// ListRulesHistory implements projects.Store. The project must exist.
// Entries are newest first and capped at 100. The rules text is not loaded.
func (p *Projects) ListRulesHistory(ctx context.Context, id string) ([]projects.ProjectRulesRevision, error) {
	var locked string
	err := p.db.QueryRowContext(ctx, `SELECT id FROM board_projects WHERE id = ?`, id).Scan(&locked)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, projects.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	rows, err := p.db.QueryContext(ctx, `
		SELECT revision, saved_by, saved_at
		FROM board_project_rules_revisions
		WHERE project_id = ?
		ORDER BY revision DESC
		LIMIT ?`, id, projects.MaxRulesHistory)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []projects.ProjectRulesRevision{}
	for rows.Next() {
		var rec projects.ProjectRulesRevision
		var savedBy sql.NullString
		if err := rows.Scan(&rec.Revision, &savedBy, &rec.SavedAt); err != nil {
			return nil, err
		}
		if savedBy.Valid {
			value := savedBy.String
			rec.SavedBy = &value
		}
		rec.SavedAt = rec.SavedAt.UTC()
		out = append(out, rec)
	}
	return out, rows.Err()
}

// GetRulesHistoryRevision implements projects.Store. The project must
// exist. A revision that was not kept, including 0 and a negative
// number, is ErrNotFound. The stored text is returned verbatim.
func (p *Projects) GetRulesHistoryRevision(ctx context.Context, id string, revision int) (projects.ProjectRules, error) {
	var locked string
	err := p.db.QueryRowContext(ctx, `SELECT id FROM board_projects WHERE id = ?`, id).Scan(&locked)
	if errors.Is(err, sql.ErrNoRows) {
		return projects.ProjectRules{}, projects.ErrNotFound
	}
	if err != nil {
		return projects.ProjectRules{}, err
	}
	if revision < 1 || revision > math.MaxInt32 {
		return projects.ProjectRules{}, projects.ErrNotFound
	}
	var rec projects.ProjectRules
	err = p.db.QueryRowContext(ctx, `
		SELECT rules, revision
		FROM board_project_rules_revisions
		WHERE project_id = ? AND revision = ?`, id, revision).Scan(&rec.Rules, &rec.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		return projects.ProjectRules{}, projects.ErrNotFound
	}
	if err != nil {
		return projects.ProjectRules{}, err
	}
	return rec, nil
}
