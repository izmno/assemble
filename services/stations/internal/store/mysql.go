package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/google/uuid"

	"github.com/Izmno/assemble/services/stations/internal/agents" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/stations/internal/line"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/stations/internal/lines"  // pragma: allowlist secret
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
		out = append(out, toStation(row.ID, row.LineID, row.Name, row.Artifact, row.Position, row.CreatedAt, row.WipLimit, row.WorkerID, row.WorkerName))
	}
	return out, nil
}

// Update implements line.Store. stations_agent_lock is taken before
// stations_line_lock so worker assignment and agent edits share one lock order.
// The line lock is held for the whole callback so concurrent changes run one
// after another.
func (m *MySQL) Update(ctx context.Context, fn func(line.Tx) error) error {
	return retryDeadlock(func() error {
		tx, err := m.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }()

		if err := lockAgentLock(ctx, tx); err != nil {
			return fmt.Errorf("lock agents: %w", err)
		}
		var lockID int
		if err := tx.QueryRowContext(ctx, "SELECT id FROM stations_line_lock WHERE id = 1 FOR UPDATE").Scan(&lockID); err != nil {
			return fmt.Errorf("lock line: %w", err)
		}
		if err := fn(&mysqlTx{q: New(tx), tx: tx}); err != nil {
			return err
		}
		return tx.Commit()
	})
}

type mysqlTx struct {
	q  *Queries
	tx *sql.Tx
}

func (t *mysqlTx) Stations(ctx context.Context) ([]line.Station, error) {
	rows, err := t.q.ListStationsForUpdate(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]line.Station, 0, len(rows))
	for _, row := range rows {
		out = append(out, toStation(row.ID, row.LineID, row.Name, row.Artifact, row.Position, row.CreatedAt, row.WipLimit, row.WorkerID, row.WorkerName))
	}
	return out, nil
}

func (t *mysqlTx) ShiftFrom(ctx context.Context, lineID string, position int) error {
	// Increment from the highest position down so the unique position index
	// never sees two active rows with the same value mid-update.
	_, err := t.q.db.ExecContext(ctx, `
		UPDATE stations_stations
		SET position = position + 1
		WHERE deleted_at IS NULL AND line_id = ? AND position >= ?
		ORDER BY position DESC`, lineID, position)
	return err
}

func (t *mysqlTx) Update(ctx context.Context, id string, in line.UpdateStation) error {
	cur, ok, err := t.station(ctx, id)
	if err != nil {
		return err
	}
	if !ok {
		return line.ErrNotFound
	}
	if in.HasWorkerID {
		oldWorker, err := stationWorkerID(ctx, t.tx, id)
		if err != nil {
			return err
		}
		newWorker := sql.NullString{}
		if in.WorkerID != nil {
			newWorker = sql.NullString{String: *in.WorkerID, Valid: true}
		}
		if err := lockWorkers(ctx, t.tx, oldWorker, newWorker); err != nil {
			return err
		}
		oldText, err := workerInstructions(ctx, t.tx, oldWorker)
		if err != nil {
			return err
		}
		if err := t.setWorker(ctx, id, in.WorkerID); err != nil {
			return err
		}
		newWorker, err = stationWorkerID(ctx, t.tx, id)
		if err != nil {
			return err
		}
		newText, err := workerInstructions(ctx, t.tx, newWorker)
		if err != nil {
			return err
		}
		if newText != oldText {
			now := time.Now().UTC().Truncate(time.Microsecond)
			if err := recordBuilderHistory(ctx, t.tx, id, newText, in.SavedBy, now); err != nil {
				return err
			}
		}
	}
	if in.Name != nil || in.Artifact != nil {
		name, artifact := cur.Name, cur.Artifact
		if in.Name != nil {
			name = *in.Name
		}
		if in.Artifact != nil {
			artifact = *in.Artifact
		}
		err := t.q.UpdateStationLabels(ctx, UpdateStationLabelsParams{
			Name:     name,
			NameKey:  strings.ToLower(name),
			Artifact: artifact,
			ID:       id,
		})
		if isNameDuplicate(err) {
			return line.ErrNameTaken
		}
		if err != nil {
			return err
		}
	}
	if in.WipLimit.Set {
		if err := t.q.SetStationWipLimit(ctx, SetStationWipLimitParams{
			WipLimit: nullWip(in.WipLimit.Value),
			ID:       id,
		}); err != nil {
			return err
		}
	}
	if in.Position == nil || *in.Position == cur.Position {
		return nil
	}
	return t.moveStation(ctx, id, cur.LineID, cur.Position, *in.Position)
}

func (t *mysqlTx) Remove(ctx context.Context, id string, deletedAt time.Time) error {
	cur, ok, err := t.station(ctx, id)
	if err != nil {
		return err
	}
	if !ok {
		return line.ErrNotFound
	}
	n, err := t.q.SoftDeleteStation(ctx, SoftDeleteStationParams{
		DeletedAt: sql.NullTime{Time: deletedAt.UTC(), Valid: true},
		ID:        id,
	})
	if err != nil {
		return err
	}
	if n == 0 {
		return line.ErrNotFound
	}
	_, err = t.q.db.ExecContext(ctx, `
		UPDATE stations_stations
		SET position = position - 1
		WHERE deleted_at IS NULL AND line_id = ? AND position > ?
		ORDER BY position ASC`, cur.LineID, cur.Position)
	return err
}

func (t *mysqlTx) station(ctx context.Context, id string) (line.Station, bool, error) {
	rows, err := t.Stations(ctx)
	if err != nil {
		return line.Station{}, false, err
	}
	for _, row := range rows {
		if row.ID == id {
			return row, true, nil
		}
	}
	return line.Station{}, false, nil
}

func (t *mysqlTx) moveStation(ctx context.Context, id, lineID string, from, to int) error {
	if err := t.setPosition(ctx, id, 0); err != nil {
		return err
	}
	var err error
	if to > from {
		_, err = t.q.db.ExecContext(ctx, `
			UPDATE stations_stations
			SET position = position - 1
			WHERE deleted_at IS NULL AND line_id = ? AND id <> ? AND position > ? AND position <= ?
			ORDER BY position ASC`, lineID, id, from, to)
	} else {
		_, err = t.q.db.ExecContext(ctx, `
			UPDATE stations_stations
			SET position = position + 1
			WHERE deleted_at IS NULL AND line_id = ? AND id <> ? AND position >= ? AND position < ?
			ORDER BY position DESC`, lineID, id, to, from)
	}
	if err != nil {
		return err
	}
	return t.setPosition(ctx, id, to)
}

func (t *mysqlTx) setPosition(ctx context.Context, id string, position int) error {
	return t.q.SetStationPosition(ctx, SetStationPositionParams{Position: int32(position), ID: id})
}

func (t *mysqlTx) Insert(ctx context.Context, s line.Station) error {
	err := t.q.InsertStation(ctx, InsertStationParams{
		ID:        s.ID,
		Name:      s.Name,
		NameKey:   strings.ToLower(s.Name),
		Artifact:  s.Artifact,
		Position:  int32(s.Position),
		CreatedAt: s.CreatedAt,
		WipLimit:  nullWip(s.WipLimit),
		LineID:    stationLineID(s.LineID),
	})
	if isNameDuplicate(err) {
		return line.ErrNameTaken
	}
	return err
}

func (t *mysqlTx) setWorker(ctx context.Context, stationID string, workerID *string) error {
	if workerID != nil {
		id, err := canonicalWorkerID(*workerID)
		if err != nil {
			return err
		}
		if _, err := t.q.AgentID(ctx, id); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return &line.Invalid{Message: "invalid request"}
			}
			return err
		}
		workerID = &id
	}
	return t.q.SetStationWorker(ctx, SetStationWorkerParams{
		WorkerID: nullWorker(workerID),
		ID:       stationID,
	})
}

func canonicalWorkerID(id string) (string, error) {
	if len(id) != 36 {
		return "", &line.Invalid{Message: "invalid request"}
	}
	parsed, err := uuid.Parse(id)
	if err != nil {
		return "", &line.Invalid{Message: "invalid request"}
	}
	return parsed.String(), nil
}

func toStation(id, lineID, name, artifact string, position int32, created time.Time, wip sql.NullInt16, workerID, workerName sql.NullString) line.Station {
	s := line.Station{
		ID:        id,
		LineID:    lineID,
		Name:      name,
		Artifact:  artifact,
		Position:  int(position),
		CreatedAt: created.UTC(),
		WipLimit:  wipPtr(wip),
	}
	if workerID.Valid && workerName.Valid {
		s.Worker = &line.WorkerRef{ID: workerID.String, Name: workerName.String}
	}
	return s
}

func stationLineID(id string) string {
	if id == "" {
		return lines.FirstID
	}
	return id
}

func nullWorker(v *string) sql.NullString {
	if v == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: *v, Valid: true}
}

func nullWip(v *int) sql.NullInt16 {
	if v == nil {
		return sql.NullInt16{}
	}
	return sql.NullInt16{Int16: int16(*v), Valid: true}
}

func wipPtr(v sql.NullInt16) *int {
	if !v.Valid {
		return nil
	}
	n := int(v.Int16)
	return &n
}

func isNameDuplicate(err error) bool {
	var me *mysql.MySQLError
	return errors.As(err, &me) && me.Number == duplicateKey && strings.Contains(me.Message, "stations_name_key")
}

func isDuplicateKey(err error) bool {
	var me *mysql.MySQLError
	return errors.As(err, &me) && me.Number == duplicateKey
}

// ReadConfig implements line.Store. The bool is false when the station does not exist.
// builder.instructions comes from the assigned worker, or "" when none is assigned.
func (m *MySQL) ReadConfig(ctx context.Context, id string) (line.Config, bool, error) {
	var workerID, instructions sql.NullString
	err := m.db.QueryRowContext(ctx, `
		SELECT s.worker_id, a.instructions
		FROM stations_stations s
		LEFT JOIN stations_agents a ON a.id = s.worker_id
		WHERE s.id = ? AND s.deleted_at IS NULL`, id).Scan(&workerID, &instructions)
	if errors.Is(err, sql.ErrNoRows) {
		return line.Config{}, false, nil
	}
	if err != nil {
		return line.Config{}, false, err
	}
	cfg := line.DefaultConfig()
	row, err := m.q.GetStationConfig(ctx, id)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return line.Config{}, false, err
	}
	if err == nil {
		cfg = lineConfig(row)
	}
	if workerID.Valid && instructions.Valid {
		cfg.Builder.Instructions = instructions.String
	} else {
		cfg.Builder.Instructions = ""
	}
	return cfg, true, nil
}

// SaveConfig implements line.Store. stations_agent_lock and the worker row are
// locked before station rows, matching agent updates. Station rows are locked
// in ascending id order. The revision row is inserted in the same transaction,
// so a rejected save stores nothing.
func (m *MySQL) SaveConfig(ctx context.Context, id string, expectedRevision int, next line.Config, savedBy *string) error {
	if next.UpdatedAt == nil {
		return errors.New("station config is missing updatedAt")
	}
	return retryDeadlock(func() error {
		return m.saveConfigTx(ctx, id, expectedRevision, next, savedBy)
	})
}

func (m *MySQL) saveConfigTx(ctx context.Context, id string, expectedRevision int, next line.Config, savedBy *string) error {
	tx, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var peekedWorker sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT worker_id FROM stations_stations WHERE id = ? AND deleted_at IS NULL`, id).Scan(&peekedWorker)
	if errors.Is(err, sql.ErrNoRows) {
		return line.ErrNotFound
	}
	if err != nil {
		return err
	}
	if err := lockAgentLock(ctx, tx); err != nil {
		return err
	}
	if err := lockWorkers(ctx, tx, peekedWorker); err != nil {
		return err
	}
	lockIDs := []string{id}
	if peekedWorker.Valid {
		siblings, err := activeStationsForWorker(ctx, tx, peekedWorker.String, id)
		if err != nil {
			return err
		}
		lockIDs = append(lockIDs, siblings...)
	}
	if err := lockStations(ctx, tx, lockIDs); err != nil {
		return err
	}
	var stationName string
	var workerID sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT name, worker_id FROM stations_stations WHERE id = ? AND deleted_at IS NULL FOR UPDATE`, id).Scan(&stationName, &workerID)
	if errors.Is(err, sql.ErrNoRows) {
		return line.ErrNotFound
	}
	if err != nil {
		return err
	}
	if workerID.Valid && (!peekedWorker.Valid || workerID.String != peekedWorker.String) {
		if err := lockWorkers(ctx, tx, workerID); err != nil {
			return err
		}
		siblings, err := activeStationsForWorker(ctx, tx, workerID.String, id)
		if err != nil {
			return err
		}
		if err := lockStations(ctx, tx, siblings); err != nil {
			return err
		}
	}
	prevBuilder, err := applyWorkerWrite(ctx, tx, id, stationName, workerID, next)
	if err != nil {
		return err
	}
	if err := writeConfig(ctx, New(tx), id, expectedRevision, next, savedBy, prevBuilder); err != nil {
		return err
	}
	if workerID.Valid && next.Builder.Instructions != prevBuilder {
		siblings, err := activeStationsForWorker(ctx, tx, workerID.String, id)
		if err != nil {
			return err
		}
		if err := lockStations(ctx, tx, siblings); err != nil {
			return err
		}
		for _, sibling := range siblings {
			if err := recordBuilderHistory(ctx, tx, sibling, next.Builder.Instructions, savedBy, next.UpdatedAt.UTC()); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

func applyWorkerWrite(ctx context.Context, tx *sql.Tx, stationID, stationName string, workerID sql.NullString, next line.Config) (string, error) {
	if workerID.Valid {
		var current string
		err := tx.QueryRowContext(ctx, `SELECT instructions FROM stations_agents WHERE id = ? FOR UPDATE`, workerID.String).Scan(&current)
		if err != nil {
			return "", err
		}
		if next.Builder.Instructions != current {
			_, err = tx.ExecContext(ctx, `UPDATE stations_agents SET instructions = ?, revision = revision + 1, updated_at = ? WHERE id = ?`,
				next.Builder.Instructions, next.UpdatedAt.UTC(), workerID.String)
			if err != nil {
				return "", err
			}
		}
		return current, nil
	}
	if next.Builder.Instructions == "" {
		return "", nil
	}
	if err := insertStationWorker(ctx, tx, stationID, stationName, next); err != nil {
		return "", err
	}
	return "", nil
}

func insertStationWorker(ctx context.Context, tx *sql.Tx, stationID, stationName string, next line.Config) error {
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM stations_agents`).Scan(&n); err != nil {
		return err
	}
	if n >= agents.MaxAgents {
		return &line.Invalid{Message: "invalid request"}
	}
	taken, err := agentNames(ctx, tx)
	if err != nil {
		return err
	}
	name := line.AutoWorkerName(stationName, func(candidate string) bool {
		return workerNameTaken(taken, candidate)
	})
	id := uuid.NewString()
	_, err = tx.ExecContext(ctx, `INSERT INTO stations_agents (id, name, name_key, instructions, revision, updated_at) VALUES (?, ?, ?, ?, 1, ?)`,
		id, name, strings.ToLower(name), next.Builder.Instructions, next.UpdatedAt.UTC())
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE stations_stations SET worker_id = ? WHERE id = ? AND deleted_at IS NULL`, id, stationID)
	return err
}

func agentNames(ctx context.Context, tx *sql.Tx) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT name FROM stations_agents`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	return names, rows.Err()
}

func workerNameTaken(names []string, candidate string) bool {
	key := strings.ToLower(candidate)
	for _, name := range names {
		if strings.ToLower(name) == key {
			return true
		}
	}
	return false
}

func writeConfig(ctx context.Context, q *Queries, id string, expectedRevision int, next line.Config, savedBy *string, prevBuilder string) error {
	row, err := q.GetStationConfig(ctx, id)
	prev := line.DefaultConfig()
	saved := true
	if errors.Is(err, sql.ErrNoRows) {
		saved = false
		err = nil
	}
	if err != nil {
		return err
	}
	current := 0
	if saved {
		current = int(row.Revision)
		prev = lineConfig(row)
	}
	prev.Builder.Instructions = prevBuilder
	if expectedRevision != current {
		return line.ErrRevisionConflict
	}
	if err := applyConfig(ctx, q, id, expectedRevision, next, saved); err != nil {
		return err
	}
	return insertRevision(ctx, q, id, next, savedBy, line.ChangedSections(prev, next))
}

func applyConfig(ctx context.Context, q *Queries, id string, expectedRevision int, next line.Config, saved bool) error {
	revision, err := revision32(next.Revision)
	if err != nil {
		return err
	}
	if !saved {
		err = q.InsertStationConfig(ctx, InsertStationConfigParams{
			StationID:               id,
			Guidelines:              next.Guidelines,
			BuilderInstructions:     next.Builder.Instructions,
			InspectorEnabled:        next.Inspector.Enabled,
			InspectorInstructions:   next.Inspector.Instructions,
			InspectorBlocksApproval: next.Inspector.BlocksApproval,
			SendBack:                next.SendBack,
			Revision:                revision,
			UpdatedAt:               next.UpdatedAt.UTC(),
		})
		if isDuplicateKey(err) {
			return line.ErrRevisionConflict
		}
		return err
	}
	expected, err := revision32(expectedRevision)
	if err != nil {
		return err
	}
	n, err := q.UpdateStationConfig(ctx, UpdateStationConfigParams{
		Guidelines:              next.Guidelines,
		BuilderInstructions:     next.Builder.Instructions,
		InspectorEnabled:        next.Inspector.Enabled,
		InspectorInstructions:   next.Inspector.Instructions,
		InspectorBlocksApproval: next.Inspector.BlocksApproval,
		SendBack:                next.SendBack,
		Revision:                revision,
		UpdatedAt:               next.UpdatedAt.UTC(),
		StationID:               id,
		Revision_2:              expected,
	})
	if err != nil {
		return err
	}
	if n == 0 {
		return line.ErrRevisionConflict
	}
	return nil
}

func insertRevision(ctx context.Context, q *Queries, id string, next line.Config, savedBy *string, changed []string) error {
	revision, err := revision32(next.Revision)
	if err != nil {
		return err
	}
	return q.InsertConfigRevision(ctx, InsertConfigRevisionParams{
		StationID:               id,
		Revision:                revision,
		Guidelines:              next.Guidelines,
		BuilderInstructions:     next.Builder.Instructions,
		InspectorEnabled:        next.Inspector.Enabled,
		InspectorInstructions:   next.Inspector.Instructions,
		InspectorBlocksApproval: next.Inspector.BlocksApproval,
		SendBack:                next.SendBack,
		SavedBy:                 nullSavedBy(savedBy),
		SavedAt:                 next.UpdatedAt.UTC(),
		Changed:                 strings.Join(changed, ","),
	})
}

// ListRevisions implements line.Store. A removed station is not found.
func (m *MySQL) ListRevisions(ctx context.Context, id string) ([]line.Revision, bool, error) {
	if _, err := m.q.StationID(ctx, id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, false, nil
		}
		return nil, false, err
	}
	rows, err := m.q.ListConfigRevisions(ctx, id)
	if err != nil {
		return nil, false, err
	}
	out := make([]line.Revision, 0, len(rows))
	for _, row := range rows {
		out = append(out, line.Revision{
			Number:  int(row.Revision),
			SavedBy: savedByPtr(row.SavedBy),
			SavedAt: row.SavedAt.UTC(),
			Changed: splitChanged(row.Changed),
		})
	}
	return out, true, nil
}

// ReadRevision implements line.Store. A removed station is not found.
func (m *MySQL) ReadRevision(ctx context.Context, id string, revision int) (line.Config, bool, bool, error) {
	if _, err := m.q.StationID(ctx, id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return line.Config{}, false, false, nil
		}
		return line.Config{}, false, false, err
	}
	if revision < 1 || revision > math.MaxInt32 {
		return line.Config{}, true, false, nil
	}
	row, err := m.q.GetConfigRevision(ctx, GetConfigRevisionParams{StationID: id, Revision: int32(revision)})
	if errors.Is(err, sql.ErrNoRows) {
		return line.Config{}, true, false, nil
	}
	if err != nil {
		return line.Config{}, false, false, err
	}
	return revisionConfig(row), true, true, nil
}

func revisionConfig(row ConfigRevision) line.Config {
	saved := row.SavedAt.UTC()
	return line.Config{
		Guidelines: row.Guidelines,
		Builder:    line.Builder{Instructions: row.BuilderInstructions},
		Inspector: line.Inspector{
			Enabled:        row.InspectorEnabled,
			Instructions:   row.InspectorInstructions,
			BlocksApproval: row.InspectorBlocksApproval,
		},
		SendBack:  row.SendBack,
		Revision:  int(row.Revision),
		UpdatedAt: &saved,
	}
}

func nullSavedBy(savedBy *string) sql.NullString {
	if savedBy == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: *savedBy, Valid: true}
}

func savedByPtr(v sql.NullString) *string {
	if !v.Valid {
		return nil
	}
	s := v.String
	return &s
}

func splitChanged(value string) []string {
	if value == "" {
		return []string{}
	}
	return strings.Split(value, ",")
}

func lineConfig(row StationConfig) line.Config {
	updated := row.UpdatedAt.UTC()
	return line.Config{
		Guidelines: row.Guidelines,
		Builder:    line.Builder{Instructions: row.BuilderInstructions},
		Inspector: line.Inspector{
			Enabled:        row.InspectorEnabled,
			Instructions:   row.InspectorInstructions,
			BlocksApproval: row.InspectorBlocksApproval,
		},
		SendBack:  row.SendBack,
		Revision:  int(row.Revision),
		UpdatedAt: &updated,
	}
}

func revision32(n int) (int32, error) {
	if n < 0 || n > math.MaxInt32 {
		return 0, fmt.Errorf("revision %d out of range", n)
	}
	return int32(n), nil
}

var _ line.Store = (*MySQL)(nil)
