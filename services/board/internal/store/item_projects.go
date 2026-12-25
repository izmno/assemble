package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/Izmno/assemble/services/board/internal/items" // pragma: allowlist secret
)

// lookupProject returns the stored project. A missing id is found=false.
func lookupProject(ctx context.Context, db DBTX, id string) (items.ProjectRef, bool, error) {
	var rec items.ProjectRef
	err := db.QueryRowContext(ctx, `SELECT id, name FROM board_projects WHERE id = ?`, id).Scan(&rec.ID, &rec.Name)
	if errors.Is(err, sql.ErrNoRows) {
		return items.ProjectRef{}, false, nil
	}
	if err != nil {
		return items.ProjectRef{}, false, err
	}
	return rec, true, nil
}

// attachProjects fills ProjectID and Project from board_items joined to
// board_projects, so a rename is visible on the next read.
func attachProjects(ctx context.Context, db DBTX, recs []items.Record) error {
	if len(recs) == 0 {
		return nil
	}
	args := make([]any, len(recs))
	holders := make([]string, len(recs))
	index := make(map[string]int, len(recs))
	for i := range recs {
		args[i] = recs[i].ID
		holders[i] = "?"
		index[recs[i].ID] = i
		recs[i].ProjectID = nil
		recs[i].Project = nil
	}
	rows, err := db.QueryContext(ctx, `SELECT i.id, i.project_id, p.name
		FROM board_items i
		LEFT JOIN board_projects p ON p.id = i.project_id
		WHERE i.id IN (`+strings.Join(holders, ",")+`)`, args...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id string
		var projectID, name sql.NullString
		if err := rows.Scan(&id, &projectID, &name); err != nil {
			return err
		}
		i, ok := index[id]
		if !ok {
			continue
		}
		if !projectID.Valid || projectID.String == "" {
			continue
		}
		pid := projectID.String
		recs[i].ProjectID = &pid
		if name.Valid {
			recs[i].Project = &items.ProjectRef{ID: pid, Name: name.String}
		}
	}
	return rows.Err()
}

func setItemProject(ctx context.Context, db DBTX, itemID string, projectID *string) error {
	_, err := db.ExecContext(ctx, `UPDATE board_items SET project_id = ? WHERE id = ?`, nullString(projectID), itemID)
	return err
}

func sameProject(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}
