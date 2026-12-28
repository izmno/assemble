package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Izmno/assemble/services/stations/internal/line"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/stations/internal/lines" // pragma: allowlist secret
)

// SetCopyFailAfter makes the next copies fail after n stations have been
// written. Tests use it to check that a failed copy stores nothing.
func (s *Lines) SetCopyFailAfter(n int) {
	s.failAfter = n
}

// CopyLine implements lines.Copier. The line insert and every copied
// station share one transaction, so a failure stores nothing.
func (s *Lines) CopyLine(ctx context.Context, rec lines.Line, sourceID string) error {
	return retryDeadlock(func() error {
		return s.copyLineTx(ctx, rec, sourceID)
	})
}

func (s *Lines) copyLineTx(ctx context.Context, rec lines.Line, sourceID string) error {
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
	if !storedLine(held, sourceID) {
		return &lines.Invalid{Message: "invalid request"}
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
	if err := lockAgentLock(ctx, tx); err != nil {
		return fmt.Errorf("lock agents: %w", err)
	}
	var lockID int
	if err := tx.QueryRowContext(ctx, "SELECT id FROM stations_line_lock WHERE id = 1 FOR UPDATE").Scan(&lockID); err != nil {
		return fmt.Errorf("lock line: %w", err)
	}
	if err := copyStations(ctx, tx, sourceID, rec.ID, rec.CreatedAt.UTC(), s.failAfter); err != nil {
		return err
	}
	return tx.Commit()
}

func storedLine(held []lines.Line, id string) bool {
	for _, row := range held {
		if row.ID == id {
			return true
		}
	}
	return false
}

type sourceStation struct {
	id       string
	name     string
	artifact string
	position int
	wip      sql.NullInt16
	workerID sql.NullString
}

func copyStations(ctx context.Context, tx *sql.Tx, sourceID, destID string, now time.Time, failAfter int) error {
	rows, err := tx.QueryContext(ctx, `
		SELECT id, name, artifact, position, wip_limit, worker_id
		FROM stations_stations
		WHERE deleted_at IS NULL AND line_id = ?
		ORDER BY position ASC
		FOR UPDATE`, sourceID)
	if err != nil {
		return err
	}
	var src []sourceStation
	for rows.Next() {
		var row sourceStation
		if err := rows.Scan(&row.id, &row.name, &row.artifact, &row.position, &row.wip, &row.workerID); err != nil {
			_ = rows.Close()
			return err
		}
		src = append(src, row)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	copied := 0
	for _, row := range src {
		if err := insertCopiedStation(ctx, tx, row, destID, now); err != nil {
			return err
		}
		copied++
		if failAfter > 0 && copied >= failAfter {
			return errCopyFailed
		}
	}
	return nil
}

func insertCopiedStation(ctx context.Context, tx *sql.Tx, src sourceStation, destID string, now time.Time) error {
	id := uuid.NewString()
	_, err := tx.ExecContext(ctx, `
		INSERT INTO stations_stations (
			id, name, name_key, artifact, position, created_at, wip_limit, line_id, worker_id
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, src.name, strings.ToLower(src.name), src.artifact, src.position, now, src.wip, destID, src.workerID)
	if err != nil {
		return err
	}
	cfg, err := readCopyConfig(ctx, tx, src.id, src.workerID)
	if err != nil {
		return err
	}
	prev := line.DefaultConfig()
	prev.Builder.Instructions = cfg.Builder.Instructions
	cfg.Revision = 1
	saved := now.UTC()
	cfg.UpdatedAt = &saved
	if err := insertCopiedConfig(ctx, tx, id, cfg); err != nil {
		return err
	}
	return insertCopiedRevision(ctx, tx, id, cfg, line.ChangedSections(prev, cfg))
}

func readCopyConfig(ctx context.Context, tx *sql.Tx, stationID string, workerID sql.NullString) (line.Config, error) {
	cfg := line.DefaultConfig()
	var (
		guidelines, builder, inspectorInstructions, sendBack string
		inspectorEnabled, inspectorBlocks                    bool
		revision                                             int
		updated                                              time.Time
	)
	err := tx.QueryRowContext(ctx, `
		SELECT guidelines, builder_instructions, inspector_enabled, inspector_instructions,
		       inspector_blocks_approval, send_back, revision, updated_at
		FROM stations_station_configs WHERE station_id = ?`, stationID).Scan(
		&guidelines, &builder, &inspectorEnabled, &inspectorInstructions, &inspectorBlocks, &sendBack, &revision, &updated)
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return line.Config{}, err
	default:
		cfg = line.Config{
			Guidelines: guidelines,
			Builder:    line.Builder{Instructions: builder},
			Inspector: line.Inspector{
				Enabled:        inspectorEnabled,
				Instructions:   inspectorInstructions,
				BlocksApproval: inspectorBlocks,
			},
			SendBack: sendBack,
			Revision: revision,
		}
	}
	text, err := workerInstructions(ctx, tx, workerID)
	if err != nil {
		return line.Config{}, err
	}
	cfg.Builder.Instructions = text
	return cfg, nil
}

func insertCopiedConfig(ctx context.Context, tx *sql.Tx, stationID string, cfg line.Config) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO stations_station_configs (
			station_id, guidelines, builder_instructions, inspector_enabled,
			inspector_instructions, inspector_blocks_approval, send_back, revision, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		stationID, cfg.Guidelines, cfg.Builder.Instructions, cfg.Inspector.Enabled,
		cfg.Inspector.Instructions, cfg.Inspector.BlocksApproval, cfg.SendBack, cfg.Revision, cfg.UpdatedAt.UTC())
	return err
}

func insertCopiedRevision(ctx context.Context, tx *sql.Tx, stationID string, cfg line.Config, changed []string) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO stations_config_revisions (
			station_id, revision, guidelines, builder_instructions, inspector_enabled,
			inspector_instructions, inspector_blocks_approval, send_back, saved_by, saved_at, changed
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, NULL, ?, ?)`,
		stationID, cfg.Revision, cfg.Guidelines, cfg.Builder.Instructions, cfg.Inspector.Enabled,
		cfg.Inspector.Instructions, cfg.Inspector.BlocksApproval, cfg.SendBack, cfg.UpdatedAt.UTC(), strings.Join(changed, ","))
	return err
}

var errCopyFailed = errors.New("copy failed")

var _ lines.Copier = (*Lines)(nil)
