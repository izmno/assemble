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

	"github.com/Izmno/assemble/services/stations/internal/line" // pragma: allowlist secret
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
		out = append(out, toStation(row.ID, row.Name, row.Artifact, row.Position, row.CreatedAt, row.WipLimit, row.WorkerID, row.WorkerName))
	}
	return out, nil
}

// Update implements line.Store. The stations_line_lock row is locked for the whole
// callback so concurrent changes run one after another.
func (m *MySQL) Update(ctx context.Context, fn func(line.Tx) error) error {
	tx, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var lockID int
	if err := tx.QueryRowContext(ctx, "SELECT id FROM stations_line_lock WHERE id = 1 FOR UPDATE").Scan(&lockID); err != nil {
		return fmt.Errorf("lock line: %w", err)
	}
	if err := fn(&mysqlTx{q: New(tx)}); err != nil {
		return err
	}
	return tx.Commit()
}

type mysqlTx struct {
	q *Queries
}

func (t *mysqlTx) Stations(ctx context.Context) ([]line.Station, error) {
	rows, err := t.q.ListStationsForUpdate(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]line.Station, 0, len(rows))
	for _, row := range rows {
		out = append(out, toStation(row.ID, row.Name, row.Artifact, row.Position, row.CreatedAt, row.WipLimit, row.WorkerID, row.WorkerName))
	}
	return out, nil
}

func (t *mysqlTx) ShiftFrom(ctx context.Context, position int) error {
	// Increment from the highest position down so the unique position index
	// never sees two active rows with the same value mid-update.
	_, err := t.q.db.ExecContext(ctx, `
		UPDATE stations_stations
		SET position = position + 1
		WHERE deleted_at IS NULL AND position >= ?
		ORDER BY position DESC`, position)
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
		if err := t.setWorker(ctx, id, in.WorkerID); err != nil {
			return err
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
	return t.moveStation(ctx, id, cur.Position, *in.Position)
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
		WHERE deleted_at IS NULL AND position > ?
		ORDER BY position ASC`, cur.Position)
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

func (t *mysqlTx) moveStation(ctx context.Context, id string, from, to int) error {
	if err := t.setPosition(ctx, id, 0); err != nil {
		return err
	}
	var err error
	if to > from {
		_, err = t.q.db.ExecContext(ctx, `
			UPDATE stations_stations
			SET position = position - 1
			WHERE deleted_at IS NULL AND id <> ? AND position > ? AND position <= ?
			ORDER BY position ASC`, id, from, to)
	} else {
		_, err = t.q.db.ExecContext(ctx, `
			UPDATE stations_stations
			SET position = position + 1
			WHERE deleted_at IS NULL AND id <> ? AND position >= ? AND position < ?
			ORDER BY position DESC`, id, to, from)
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

func toStation(id, name, artifact string, position int32, created time.Time, wip sql.NullInt16, workerID, workerName sql.NullString) line.Station {
	s := line.Station{
		ID:        id,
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
func (m *MySQL) ReadConfig(ctx context.Context, id string) (line.Config, bool, error) {
	if _, err := m.q.StationID(ctx, id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return line.Config{}, false, nil
		}
		return line.Config{}, false, err
	}
	row, err := m.q.GetStationConfig(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return line.DefaultConfig(), true, nil
		}
		return line.Config{}, false, err
	}
	return lineConfig(row), true, nil
}

// SaveConfig implements line.Store. The station row is locked so two saves of
// the same revision cannot both succeed. The revision row is inserted in the
// same transaction, so a rejected save stores nothing.
func (m *MySQL) SaveConfig(ctx context.Context, id string, expectedRevision int, next line.Config, savedBy *string) error {
	if next.UpdatedAt == nil {
		return errors.New("station config is missing updatedAt")
	}
	tx, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var stationID string
	err = tx.QueryRowContext(ctx, `SELECT id FROM stations_stations WHERE id = ? AND deleted_at IS NULL FOR UPDATE`, id).Scan(&stationID)
	if errors.Is(err, sql.ErrNoRows) {
		return line.ErrNotFound
	}
	if err != nil {
		return err
	}
	if err := writeConfig(ctx, New(tx), stationID, expectedRevision, next, savedBy); err != nil {
		return err
	}
	return tx.Commit()
}

func writeConfig(ctx context.Context, q *Queries, id string, expectedRevision int, next line.Config, savedBy *string) error {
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
