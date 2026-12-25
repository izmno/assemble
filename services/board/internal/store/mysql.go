package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/go-sql-driver/mysql"

	"github.com/Izmno/assemble/pkg/item"                      // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items" // pragma: allowlist secret
)

// errUnknownProject is returned when a project id does not name a stored project.
var errUnknownProject = item.Invalid{Message: "projectId must name a stored project"}

// MySQL implements items.Store.
type MySQL struct {
	q *Queries
}

// NewMySQL wraps a pool. The pool must be opened with parseTime enabled;
// Open does that.
func NewMySQL(db *sql.DB) *MySQL {
	return &MySQL{q: New(db)}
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

// Insert implements items.Store. The number is assigned by this insert and
// read before later writes on the same transaction.
func (m *MySQL) Insert(ctx context.Context, rec items.Record) (int64, error) {
	tx, q, err := beginTx(ctx, m.q)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	number, err := q.InsertItem(ctx, InsertItemParams{
		ID:              rec.ID,
		Title:           rec.Title,
		Description:     nullString(rec.Description),
		Source:          nullString(rec.Source),
		CreatedBy:       rec.UserID,
		CreatedAt:       rec.CreatedAt,
		StationID:       nullString(rec.StationID),
		Status:          rec.Status,
		StatusChangedAt: rec.StatusChangedAt,
		Revision:        int32(rec.Revision),
	})
	if err != nil {
		return 0, err
	}
	if rec.ProjectID != nil {
		if _, found, err := lookupProject(ctx, tx, *rec.ProjectID); err != nil {
			return 0, err
		} else if !found {
			return 0, &errUnknownProject
		}
		if err := setItemProject(ctx, tx, rec.ID, rec.ProjectID); err != nil {
			return 0, err
		}
	}
	if err := recordChanges(ctx, q, itemChanged(rec.ID, rec.StationID, rec.CreatedAt)); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return number, nil
}

// Get implements items.Store. A missing id is items.ErrItemNotFound.
func (m *MySQL) Get(ctx context.Context, id string) (items.Record, error) {
	row, err := m.q.GetItem(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return items.Record{}, items.ErrItemNotFound
	}
	if err != nil {
		return items.Record{}, err
	}
	return m.withProperties(ctx, recordFrom(row.ID, row.Title, row.Description, row.Source, row.CreatedBy,
		row.CreatedAt, row.StationID, row.Status, row.StatusChangedAt, row.Revision, row.RejectedAt, row.Seq))
}

// LookupProject implements items.Store.
func (m *MySQL) LookupProject(ctx context.Context, id string) (items.ProjectRef, bool, error) {
	db, ok := m.q.db.(*sql.DB)
	if !ok {
		return items.ProjectRef{}, false, errors.New("board store requires a pool")
	}
	return lookupProject(ctx, db, id)
}

// GetByNumber implements items.Store. A missing number is items.ErrItemNotFound.
// The lookup uses the unique key on the item number.
func (m *MySQL) GetByNumber(ctx context.Context, number int64) (items.Record, error) {
	row, err := m.q.GetItemByNumber(ctx, uint64(number))
	if errors.Is(err, sql.ErrNoRows) {
		return items.Record{}, items.ErrItemNotFound
	}
	if err != nil {
		return items.Record{}, err
	}
	return m.withProperties(ctx, recordFrom(row.ID, row.Title, row.Description, row.Source, row.CreatedBy,
		row.CreatedAt, row.StationID, row.Status, row.StatusChangedAt, row.Revision, row.RejectedAt, row.Seq))
}

// UpdateText implements items.Store. The revision check and the write are
// one transaction, so two edits of the same revision cannot both succeed.
func (m *MySQL) UpdateText(ctx context.Context, id string, expect int, editor string, at time.Time, apply func(items.Record) (items.EditResult, error)) (items.Record, error) {
	tx, q, err := beginTx(ctx, m.q)
	if err != nil {
		return items.Record{}, err
	}
	defer func() { _ = tx.Rollback() }()
	row, err := q.LockItemForEdit(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return items.Record{}, items.ErrItemNotFound
	}
	if err != nil {
		return items.Record{}, err
	}
	cur := recordFrom(row.ID, row.Title, row.Description, row.Source, row.CreatedBy,
		row.CreatedAt, row.StationID, row.Status, row.StatusChangedAt, row.Revision, row.RejectedAt, row.Seq)
	held := []items.Record{cur}
	if err := attachProjects(ctx, tx, held); err != nil {
		return items.Record{}, err
	}
	cur = held[0]
	if cur.Revision != expect {
		return items.Record{}, items.ErrStaleRevision
	}
	next, err := apply(cur)
	if err != nil {
		return items.Record{}, err
	}
	projectID := cur.ProjectID
	projectChanged := false
	if next.HasProject {
		if next.ProjectID != nil {
			if _, found, err := lookupProject(ctx, tx, *next.ProjectID); err != nil {
				return items.Record{}, err
			} else if !found {
				return items.Record{}, &errUnknownProject
			}
		}
		projectChanged = !sameProject(cur.ProjectID, next.ProjectID)
		projectID = next.ProjectID
	}
	if !next.TextChanged && !projectChanged {
		if err := tx.Commit(); err != nil {
			return items.Record{}, err
		}
		return m.withProperties(ctx, cur)
	}
	when := at.UTC().Truncate(time.Microsecond)
	if next.TextChanged {
		if err := q.InsertItemRevision(ctx, InsertItemRevisionParams{
			ItemID: id, Revision: row.Revision, Title: cur.Title,
			Description: nullString(cur.Description), Source: nullString(cur.Source),
			EditedBy: editor, EditedAt: when,
		}); err != nil {
			return items.Record{}, err
		}
		n, err := q.UpdateItemText(ctx, UpdateItemTextParams{
			Title: next.Text.Title, Description: nullString(next.Text.Description), Source: nullString(next.Text.Source),
			ID: id, Revision: row.Revision,
		})
		if err != nil {
			return items.Record{}, err
		}
		if n != 1 {
			return items.Record{}, items.ErrStaleRevision
		}
		cur.Title = next.Text.Title
		cur.Description = next.Text.Description
		cur.Source = next.Text.Source
		cur.Revision++
	}
	if projectChanged {
		if err := setItemProject(ctx, tx, id, projectID); err != nil {
			return items.Record{}, err
		}
		cur.ProjectID = projectID
	}
	if err := recordChanges(ctx, q, itemChanged(id, cur.StationID, when)); err != nil {
		return items.Record{}, err
	}
	if err := tx.Commit(); err != nil {
		return items.Record{}, err
	}
	return m.withProperties(ctx, cur)
}

// ListRevisions implements items.Store. Rows are newest first, at most 100.
func (m *MySQL) ListRevisions(ctx context.Context, id string) ([]items.StoredRevision, error) {
	if _, err := m.Get(ctx, id); err != nil {
		return nil, err
	}
	rows, err := m.q.ListItemRevisions(ctx, id)
	if err != nil {
		return nil, err
	}
	out := make([]items.StoredRevision, 0, len(rows))
	for _, row := range rows {
		out = append(out, items.StoredRevision{
			Revision: int(row.Revision), Title: row.Title,
			Description: stringPtr(row.Description), Source: stringPtr(row.Source),
			UserID: row.EditedBy, EditedAt: row.EditedAt.UTC(),
		})
	}
	return out, nil
}

// List implements items.Store. Inbox wins when both Inbox and StationID are
// set. Rows are newest first, with later inserts first when created_at ties.
// q is a bound substring. A zero BeforeAt starts at the newest row.
func (m *MySQL) List(ctx context.Context, sel items.Selection) ([]items.Record, error) {
	rows, err := m.q.ListItems(ctx, listParams(sel))
	recs, err := records(rows, err, func(row ListItemsRow) items.Record {
		return recordFrom(row.ID, row.Title, row.Description, row.Source, row.CreatedBy,
			row.CreatedAt, row.StationID, row.Status, row.StatusChangedAt, row.Revision, row.RejectedAt, row.Seq)
	})
	if err != nil {
		return nil, err
	}
	return m.attachProperties(ctx, m.q, recs)
}

func listParams(sel items.Selection) ListItemsParams {
	scope := "all"
	stationID := sql.NullString{}
	switch {
	case sel.Inbox:
		scope = "inbox"
	case sel.StationID != "":
		scope = "station"
		stationID = sql.NullString{String: sel.StationID, Valid: true}
	}
	beforeAt := sel.BeforeAt.UTC()
	beforeSeq := sel.BeforeSeq
	if sel.BeforeAt.IsZero() {
		beforeAt = time.Date(9999, 12, 31, 23, 59, 59, 999999000, time.UTC)
		beforeSeq = 0
	}
	hasStatus := int32(0)
	if len(sel.Statuses) > 0 {
		hasStatus = 1
	}
	hasNumber := int32(0)
	if sel.MatchNumber {
		hasNumber = 1
	}
	limit := sel.Limit
	if limit < 1 {
		limit = items.MaxList
	}
	if limit > items.MaxList+1 {
		limit = items.MaxList + 1
	}
	projectScope := "all"
	projectID := sql.NullString{}
	switch {
	case sel.ProjectNone:
		projectScope = "none"
	case sel.ProjectID != "":
		projectScope = "id"
		projectID = sql.NullString{String: sel.ProjectID, Valid: true}
	}
	return ListItemsParams{
		Scope:        scope,
		StationID:    stationID,
		HasStatus:    hasStatus,
		Statuses:     sel.Statuses,
		Q:            sel.Text,
		HasNumber:    hasNumber,
		ItemNumber:   uint64(sel.Number),
		ProjectScope: projectScope,
		ProjectID:    projectID,
		BeforeAt:     beforeAt,
		BeforeSeq:    beforeSeq,
		Limit:        int32(limit),
	}
}

func records[T any](rows []T, err error, conv func(T) items.Record) ([]items.Record, error) {
	if err != nil {
		return nil, err
	}
	out := make([]items.Record, 0, len(rows))
	for _, row := range rows {
		out = append(out, conv(row))
	}
	return out, nil
}

func recordFrom(id, title string, description, source sql.NullString, createdBy string, createdAt time.Time, stationID sql.NullString, status string, statusChangedAt time.Time, revision int32, rejectedAt sql.NullTime, number uint64) items.Record {
	return items.Record{
		ID:              id,
		Number:          int64(number),
		Title:           title,
		Description:     stringPtr(description),
		Source:          stringPtr(source),
		UserID:          createdBy,
		CreatedAt:       createdAt.UTC(),
		StationID:       stringPtr(stationID),
		Status:          status,
		StatusChangedAt: statusChangedAt.UTC(),
		RejectedAt:      timePtr(rejectedAt),
		Revision:        int(revision),
	}
}

func timePtr(v sql.NullTime) *time.Time {
	if !v.Valid {
		return nil
	}
	t := v.Time.UTC()
	return &t
}

func nullString(v *string) sql.NullString {
	if v == nil || *v == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: *v, Valid: true}
}

func stringPtr(v sql.NullString) *string {
	if !v.Valid || v.String == "" {
		return nil
	}
	s := v.String
	return &s
}

var _ items.Store = (*MySQL)(nil)
