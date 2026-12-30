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

// attachProjects fills ProjectID, Project, and ProjectLineID from board_items
// joined to board_projects, so a rename or a line change is visible on the
// next read.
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
		recs[i].ProjectLineID = nil
	}
	rows, err := db.QueryContext(ctx, `SELECT i.id, i.project_id, p.name, p.line_id
		FROM board_items i
		LEFT JOIN board_projects p ON p.id = i.project_id
		WHERE i.id IN (`+strings.Join(holders, ",")+`)`, args...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id string
		var projectID, name, lineID sql.NullString
		if err := rows.Scan(&id, &projectID, &name, &lineID); err != nil {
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
		if lineID.Valid && lineID.String != "" {
			lid := lineID.String
			recs[i].ProjectLineID = &lid
		}
	}
	return rows.Err()
}

// ItemProjectLine returns the item's project id and that project's line.
// A missing item is found false. A nil line means no project, or the first line.
func ItemProjectLine(ctx context.Context, db DBTX, itemID string) (found bool, projectID, lineID *string, err error) {
	var pid, lid sql.NullString
	err = db.QueryRowContext(ctx, `SELECT i.project_id, p.line_id
		FROM board_items i
		LEFT JOIN board_projects p ON p.id = i.project_id
		WHERE i.id = ?`, itemID).Scan(&pid, &lid)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil, nil, nil
	}
	if err != nil {
		return false, nil, nil, err
	}
	if pid.Valid && pid.String != "" {
		id := pid.String
		projectID = &id
	}
	if lid.Valid && lid.String != "" {
		id := lid.String
		lineID = &id
	}
	return true, projectID, lineID, nil
}

// ProjectLineIDs returns each project's stored line. A null line is omitted,
// which means the first line. Unknown ids are omitted.
func ProjectLineIDs(ctx context.Context, db DBTX, ids []string) (map[string]*string, error) {
	out := map[string]*string{}
	if len(ids) == 0 {
		return out, nil
	}
	args := make([]any, len(ids))
	holders := make([]string, len(ids))
	for i, id := range ids {
		args[i] = id
		holders[i] = "?"
	}
	rows, err := db.QueryContext(ctx, `SELECT id, line_id FROM board_projects WHERE id IN (`+strings.Join(holders, ",")+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id string
		var lineID sql.NullString
		if err := rows.Scan(&id, &lineID); err != nil {
			return nil, err
		}
		if lineID.Valid && lineID.String != "" {
			lid := lineID.String
			out[id] = &lid
			continue
		}
		out[id] = nil
	}
	return out, rows.Err()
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
