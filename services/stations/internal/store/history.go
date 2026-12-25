package store

import (
	"context"
	"database/sql"
	"errors"
	"sort"
	"time"
)

// recordBuilderHistory appends a builder revision for stationID and stores
// newBuilderText as the station's builder snapshot. A station that has never
// been saved is initialized at revision 1 with empty guidelines, a disabled
// inspector, and send_back none. An existing row keeps those fields and
// advances revision by 1.
func recordBuilderHistory(ctx context.Context, tx *sql.Tx, stationID, newBuilderText string, savedBy *string, now time.Time) error {
	now = now.UTC()
	var (
		guidelines, inspectorInstructions, sendBack string
		inspectorEnabled, inspectorBlocks           bool
		revision                                    int
	)
	err := tx.QueryRowContext(ctx, `
		SELECT guidelines, inspector_enabled, inspector_instructions, inspector_blocks_approval, send_back, revision
		FROM stations_station_configs WHERE station_id = ? FOR UPDATE`, stationID).Scan(
		&guidelines, &inspectorEnabled, &inspectorInstructions, &inspectorBlocks, &sendBack, &revision)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		guidelines, inspectorInstructions, sendBack = "", "", "none"
		inspectorEnabled, inspectorBlocks = false, false
		revision = 1
		_, err = tx.ExecContext(ctx, `
			INSERT INTO stations_station_configs (
				station_id, guidelines, builder_instructions, inspector_enabled,
				inspector_instructions, inspector_blocks_approval, send_back, revision, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			stationID, guidelines, newBuilderText, inspectorEnabled, inspectorInstructions, inspectorBlocks, sendBack, revision, now)
		if err != nil {
			return err
		}
	case err != nil:
		return err
	default:
		revision++
		_, err = tx.ExecContext(ctx, `
			UPDATE stations_station_configs
			SET builder_instructions = ?, revision = ?, updated_at = ?
			WHERE station_id = ?`, newBuilderText, revision, now, stationID)
		if err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO stations_config_revisions (
			station_id, revision, guidelines, builder_instructions, inspector_enabled,
			inspector_instructions, inspector_blocks_approval, send_back, saved_by, saved_at, changed
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		stationID, revision, guidelines, newBuilderText, inspectorEnabled, inspectorInstructions, inspectorBlocks, sendBack, nullSavedBy(savedBy), now, "builder")
	return err
}

func lockStations(ctx context.Context, tx *sql.Tx, ids []string) error {
	ordered := append([]string(nil), ids...)
	sort.Strings(ordered)
	for _, id := range ordered {
		var locked string
		err := tx.QueryRowContext(ctx, `SELECT id FROM stations_stations WHERE id = ? AND deleted_at IS NULL FOR UPDATE`, id).Scan(&locked)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func activeStationsForWorker(ctx context.Context, tx *sql.Tx, workerID, exceptID string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT id FROM stations_stations
		WHERE worker_id = ? AND deleted_at IS NULL AND id <> ?
		ORDER BY id ASC`, workerID, exceptID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func lockAgentLock(ctx context.Context, tx *sql.Tx) error {
	var lockID int
	return tx.QueryRowContext(ctx, `SELECT id FROM stations_agent_lock WHERE id = 1 FOR UPDATE`).Scan(&lockID)
}

func lockWorkers(ctx context.Context, tx *sql.Tx, ids ...sql.NullString) error {
	seen := map[string]struct{}{}
	ordered := make([]string, 0, len(ids))
	for _, id := range ids {
		if !id.Valid || id.String == "" {
			continue
		}
		if _, ok := seen[id.String]; ok {
			continue
		}
		seen[id.String] = struct{}{}
		ordered = append(ordered, id.String)
	}
	sort.Strings(ordered)
	for _, id := range ordered {
		var locked string
		err := tx.QueryRowContext(ctx, `SELECT id FROM stations_agents WHERE id = ? FOR UPDATE`, id).Scan(&locked)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func workerInstructions(ctx context.Context, tx *sql.Tx, workerID sql.NullString) (string, error) {
	if !workerID.Valid {
		return "", nil
	}
	var text string
	err := tx.QueryRowContext(ctx, `SELECT instructions FROM stations_agents WHERE id = ? FOR UPDATE`, workerID.String).Scan(&text)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return text, err
}

func stationWorkerID(ctx context.Context, tx *sql.Tx, stationID string) (sql.NullString, error) {
	var workerID sql.NullString
	err := tx.QueryRowContext(ctx, `SELECT worker_id FROM stations_stations WHERE id = ? AND deleted_at IS NULL`, stationID).Scan(&workerID)
	return workerID, err
}
