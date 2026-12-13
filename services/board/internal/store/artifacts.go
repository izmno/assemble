package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/Izmno/assemble/services/board/internal/artifacts" // pragma: allowlist secret
)

// Artifacts is the version store. It keeps the pool so Submit can run a transaction.
type Artifacts struct {
	db *sql.DB
	q  *Queries
}

// NewArtifacts wraps a pool opened with Open.
func NewArtifacts(db *sql.DB) *Artifacts {
	return &Artifacts{db: db, q: New(db)}
}

// ItemExists implements artifacts.Store. A missing row is false, not an error.
func (a *Artifacts) ItemExists(ctx context.Context, id string) (bool, error) {
	_, err := a.q.ItemExists(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// List implements artifacts.Store. Rows are newest first. Content is empty.
func (a *Artifacts) List(ctx context.Context, itemID string) ([]artifacts.Record, error) {
	rows, err := a.q.ListItemArtifacts(ctx, itemID)
	if err != nil {
		return nil, err
	}
	out := make([]artifacts.Record, 0, len(rows))
	for _, row := range rows {
		out = append(out, artifactRecord(row.Version, row.StationID, row.Type, row.Status, row.Note, row.CreatedBy, row.CreatedAt, ""))
	}
	return out, nil
}

// Get implements artifacts.Store. A missing version is artifacts.ErrNotFound.
func (a *Artifacts) Get(ctx context.Context, itemID, stationID string, version int) (artifacts.Record, error) {
	row, err := a.q.GetItemArtifact(ctx, GetItemArtifactParams{
		ItemID:    itemID,
		StationID: stationID,
		Version:   uint32(version),
	})
	if errors.Is(err, sql.ErrNoRows) {
		return artifacts.Record{}, artifacts.ErrNotFound
	}
	if err != nil {
		return artifacts.Record{}, err
	}
	return artifactRecord(row.Version, row.StationID, row.Type, row.Status, row.Note, row.CreatedBy, row.CreatedAt, row.Content), nil
}

func artifactRecord(version uint32, stationID, typ, status string, note sql.NullString, createdBy string, createdAt time.Time, content string) artifacts.Record {
	return artifacts.Record{
		Version:   int(version),
		StationID: stationID,
		Type:      typ,
		Status:    status,
		Content:   content,
		Note:      stringPtr(note),
		UserID:    createdBy,
		CreatedAt: createdAt.UTC(),
	}
}

// Submit implements artifacts.Store. It locks the item, passes that row and
// the latest version at its station to build, then supersedes the current
// version, inserts the new one, and sets the item to awaiting_review.
// An error from build is returned unchanged and the transaction rolls back.
func (a *Artifacts) Submit(ctx context.Context, itemID string, build func(artifacts.ItemState, int) (artifacts.Record, error)) (artifacts.Record, error) {
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return artifacts.Record{}, err
	}
	defer func() { _ = tx.Rollback() }()

	q := a.q.WithTx(tx)
	row, err := q.LockItem(ctx, itemID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return artifacts.Record{}, artifacts.ErrItemNotFound
		}
		return artifacts.Record{}, err
	}
	state := artifacts.ItemState{
		ID:        row.ID,
		StationID: stringPtr(row.StationID),
		Status:    row.Status,
	}
	latest := 0
	if state.StationID != nil {
		version, err := q.MaxArtifactVersion(ctx, MaxArtifactVersionParams{
			ItemID:    state.ID,
			StationID: *state.StationID,
		})
		if err != nil {
			return artifacts.Record{}, err
		}
		latest = int(version)
	}
	rec, err := build(state, latest)
	if err != nil {
		return artifacts.Record{}, err
	}
	if err := q.SupersedeArtifacts(ctx, SupersedeArtifactsParams{
		ItemID:    rec.ItemID,
		StationID: rec.StationID,
	}); err != nil {
		return artifacts.Record{}, err
	}
	if err := q.InsertArtifact(ctx, InsertArtifactParams{
		ID:        rec.ID,
		ItemID:    rec.ItemID,
		StationID: rec.StationID,
		Version:   uint32(rec.Version),
		Type:      rec.Type,
		Status:    rec.Status,
		Content:   rec.Content,
		Note:      nullString(rec.Note),
		CreatedBy: rec.UserID,
		CreatedAt: rec.CreatedAt,
	}); err != nil {
		return artifacts.Record{}, err
	}
	if err := q.SetItemStatus(ctx, SetItemStatusParams{
		Status:          "awaiting_review",
		StatusChangedAt: rec.CreatedAt,
		ID:              rec.ItemID,
	}); err != nil {
		return artifacts.Record{}, err
	}
	if err := tx.Commit(); err != nil {
		return artifacts.Record{}, err
	}
	return rec, nil
}

var _ artifacts.Store = (*Artifacts)(nil)
