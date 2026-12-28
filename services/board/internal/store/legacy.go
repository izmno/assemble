package store

import (
	"context"
	"database/sql"
	"fmt"
)

// LegacyText is one artifact version whose text is still stored inline
// and is not yet linked to the artifacts service.
type LegacyText struct {
	ID        string
	CreatedBy string
	Content   string
}

// ContentColumnPresent reports whether board_artifacts still has the
// inline content column from 0.1.5 and earlier.
func ContentColumnPresent(ctx context.Context, db *sql.DB) (bool, error) {
	var n int
	err := db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM information_schema.columns
		WHERE table_schema = DATABASE() AND table_name = 'board_artifacts' AND column_name = 'content'`).Scan(&n)
	if err != nil {
		return false, err
	}
	return n == 1, nil
}

// ListLegacyTexts returns inline texts that have no stored-document
// reference, oldest insert first. A missing content column is an empty list.
func ListLegacyTexts(ctx context.Context, db *sql.DB) ([]LegacyText, error) {
	present, err := ContentColumnPresent(ctx, db)
	if err != nil || !present {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, `
		SELECT id, created_by, content
		FROM board_artifacts
		WHERE artifact_id IS NULL OR artifact_version IS NULL
		ORDER BY seq`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []LegacyText
	for rows.Next() {
		var row LegacyText
		if err := rows.Scan(&row.ID, &row.CreatedBy, &row.Content); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// LinkLegacyText records the stored-document reference for one version
// that still has no reference. It does not change version, status,
// author, timestamps, or decisions. A row that is already linked is left
// unchanged.
func LinkLegacyText(ctx context.Context, db *sql.DB, id, artifactID string, artifactVersion int) error {
	if id == "" || artifactID == "" || artifactVersion < 1 {
		return fmt.Errorf("legacy text link is incomplete")
	}
	_, err := db.ExecContext(ctx, `
		UPDATE board_artifacts
		SET artifact_id = ?, artifact_version = ?
		WHERE id = ? AND (artifact_id IS NULL OR artifact_version IS NULL)`,
		artifactID, artifactVersion, id)
	return err
}
