package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/Izmno/assemble/services/board/internal/changes" // pragma: allowlist secret
)

const changeRetain = 24 * time.Hour

type changeEntry struct {
	kind      string
	itemID    string
	stationID *string
	at        time.Time
}

func itemChanged(itemID string, stationID *string, at time.Time) changeEntry {
	return changeEntry{kind: changes.KindItemChanged, itemID: itemID, stationID: stationID, at: at}
}

func messageCreated(itemID string, stationID *string, at time.Time) changeEntry {
	return changeEntry{kind: changes.KindMessageCreated, itemID: itemID, stationID: stationID, at: at}
}

func stationPtr(id string) *string {
	if id == "" {
		return nil
	}
	return &id
}

func recordChanges(ctx context.Context, q *Queries, entries ...changeEntry) error {
	if len(entries) == 0 {
		return nil
	}
	if _, err := q.LockChangeLog(ctx); err != nil {
		return err
	}
	for _, e := range entries {
		if err := q.InsertChange(ctx, InsertChangeParams{
			Kind: e.kind, ItemID: e.itemID, StationID: nullString(e.stationID), CreatedAt: e.at.UTC(),
		}); err != nil {
			return err
		}
	}
	return nil
}

func beginTx(ctx context.Context, q *Queries) (*sql.Tx, *Queries, error) {
	db, ok := q.db.(*sql.DB)
	if !ok {
		return nil, nil, errors.New("board store requires a pool")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, err
	}
	return tx, q.WithTx(tx), nil
}

// ChangeFeed reads board_changes. Clean-up runs in the read transaction.
type ChangeFeed struct {
	db *sql.DB
	q  *Queries
}

// NewChangeFeed wraps a pool opened with Open.
func NewChangeFeed(db *sql.DB) *ChangeFeed {
	return &ChangeFeed{db: db, q: New(db)}
}

// Read deletes entries older than 24 hours, then lists seq greater than after.
func (f *ChangeFeed) Read(ctx context.Context, after int64, limit int, now time.Time) (int64, []changes.Entry, error) {
	tx, err := f.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = tx.Rollback() }()
	q := f.q.WithTx(tx)
	wm, err := retainChanges(ctx, q, now)
	if err != nil {
		return 0, nil, err
	}
	if after < wm {
		if err := tx.Commit(); err != nil {
			return 0, nil, err
		}
		return wm, []changes.Entry{}, nil
	}
	rows, err := q.ListChangesAfter(ctx, ListChangesAfterParams{Seq: uint64(after), Limit: int32(limit)})
	if err != nil {
		return 0, nil, err
	}
	if err := tx.Commit(); err != nil {
		return 0, nil, err
	}
	out := make([]changes.Entry, 0, len(rows))
	for _, row := range rows {
		out = append(out, changes.Entry{
			Seq: row.Seq, Kind: row.Kind, ItemID: row.ItemID,
			StationID: stringPtr(row.StationID), At: row.CreatedAt.UTC(),
		})
	}
	return wm, out, nil
}

// Latest runs retention, then returns the highest remaining seq, or the watermark when none remain.
func (f *ChangeFeed) Latest(ctx context.Context, now time.Time) (int64, error) {
	tx, err := f.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	q := f.q.WithTx(tx)
	wm, err := retainChanges(ctx, q, now)
	if err != nil {
		return 0, err
	}
	seq, err := q.MaxChangeSeq(ctx)
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	if seq < wm {
		return wm, nil
	}
	return seq, nil
}

// retainChanges locks the log, deletes entries older than 24 hours, and returns the watermark.
func retainChanges(ctx context.Context, q *Queries, now time.Time) (int64, error) {
	wm, err := q.LockChangeLog(ctx)
	if err != nil {
		return 0, err
	}
	cutoff := now.UTC().Truncate(time.Microsecond).Add(-changeRetain)
	maxSeq, err := q.MaxExpiredChangeSeq(ctx, cutoff)
	if err != nil {
		return 0, err
	}
	if maxSeq > wm {
		if err := q.DeleteExpiredChanges(ctx, cutoff); err != nil {
			return 0, err
		}
		if err := q.SetChangeWatermark(ctx, uint64(maxSeq)); err != nil {
			return 0, err
		}
		wm = maxSeq
	}
	return wm, nil
}

var _ changes.Store = (*ChangeFeed)(nil)
