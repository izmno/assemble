package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Izmno/assemble/services/board/internal/flags"    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/links"    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/messages" // pragma: allowlist secret
)

// Flags is the flag store. board_item_flags is not in the query generator's
// schema, so its statements are written here.
type Flags struct {
	db *sql.DB
	q  *Queries
}

// NewFlags wraps a pool opened with Open.
func NewFlags(db *sql.DB) *Flags {
	return &Flags{db: db, q: New(db)}
}

// ForItems implements flags.Store. One query reads every named item.
func (f *Flags) ForItems(ctx context.Context, ids []string) (map[string][]flags.Flag, error) {
	out := map[string][]flags.Flag{}
	if len(ids) == 0 {
		return out, nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := f.db.QueryContext(ctx, `SELECT id, item_id, kind, message, source_item_id, reason, raised_at
FROM board_item_flags
WHERE item_id IN (?`+strings.Repeat(",?", len(ids)-1)+`)
ORDER BY item_id, raised_at, id`, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var fl flags.Flag
		if err := rows.Scan(&fl.ID, &fl.ItemID, &fl.Kind, &fl.Message, &fl.SourceItemID, &fl.Reason, &fl.At); err != nil {
			return nil, err
		}
		fl.At = fl.At.UTC()
		out[fl.ItemID] = append(out[fl.ItemID], fl)
	}
	return out, rows.Err()
}

// Clear implements flags.Store. The item is locked first, then the flag row.
func (f *Flags) Clear(ctx context.Context, itemID, flagID, userID, messageID string, at time.Time) error {
	tx, err := f.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := f.q.WithTx(tx)
	item, err := q.LockItem(ctx, itemID)
	if errors.Is(err, sql.ErrNoRows) {
		return flags.ErrItemNotFound
	}
	if err != nil {
		return err
	}
	var message string
	err = tx.QueryRowContext(ctx, `SELECT message FROM board_item_flags WHERE id = ? AND item_id = ? FOR UPDATE`, flagID, item.ID).Scan(&message)
	if errors.Is(err, sql.ErrNoRows) {
		return flags.ErrNotFound
	}
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM board_item_flags WHERE id = ?`, flagID); err != nil {
		return err
	}
	at = at.UTC().Truncate(time.Microsecond)
	if err := q.InsertMessage(ctx, InsertMessageParams{
		ID: messageID, ItemID: item.ID, Kind: messages.KindComment, Role: messages.RoleHuman,
		StationID: item.StationID, CreatedBy: userID,
		Body: "Cleared: " + message, CreatedAt: at,
	}); err != nil {
		return err
	}
	station := stringPtr(item.StationID)
	if err := recordChanges(ctx, q, itemChanged(item.ID, station, at), messageCreated(item.ID, station, at)); err != nil {
		return err
	}
	return tx.Commit()
}

// raiseFlags writes one flag for sourceID on every item that depends on it,
// directly or transitively, each once, in the caller's transaction. An
// existing flag for the same source keeps its id and gets the new reason,
// message, and time. Each flagged item gets one item.changed entry. Links
// are read without locks, so a concurrent link change cannot deadlock with it.
func raiseFlags(ctx context.Context, q *Queries, sourceID, reason, message string, at time.Time) error {
	at = at.UTC().Truncate(time.Microsecond)
	seen := map[string]bool{sourceID: true}
	queue := []string{sourceID}
	var entries []changeEntry
	for len(queue) > 0 {
		next, err := dependedOnBy(ctx, q, queue[0])
		if err != nil {
			return err
		}
		queue = queue[1:]
		for _, id := range next {
			if seen[id] {
				continue
			}
			seen[id] = true
			queue = append(queue, id)
			row, err := q.GetItemPlacement(ctx, id)
			if err != nil {
				return err
			}
			if _, err := q.db.ExecContext(ctx, `INSERT INTO board_item_flags (id, item_id, kind, message, source_item_id, reason, raised_at)
VALUES (?, ?, ?, ?, ?, ?, ?)
ON DUPLICATE KEY UPDATE message = VALUES(message), reason = VALUES(reason), raised_at = VALUES(raised_at)`,
				uuid.NewString(), row.ID, flags.KindUpstreamChanged, message, sourceID, reason, at); err != nil {
				return err
			}
			entries = append(entries, itemChanged(row.ID, stringPtr(row.StationID), at))
		}
	}
	return recordChanges(ctx, q, entries...)
}

// dependedOnBy lists the items with a depends_on link to id, oldest link first.
func dependedOnBy(ctx context.Context, q *Queries, id string) ([]string, error) {
	rows, err := q.db.QueryContext(ctx, `SELECT item_id FROM board_item_links
WHERE target_id = ? AND link_type = ?
ORDER BY created_at, seq`, id, links.TypeDependsOn)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var itemID string
		if err := rows.Scan(&itemID); err != nil {
			return nil, err
		}
		out = append(out, itemID)
	}
	return out, rows.Err()
}

var _ flags.Store = (*Flags)(nil)
