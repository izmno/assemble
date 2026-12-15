package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/Izmno/assemble/services/board/internal/items"    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/messages" // pragma: allowlist secret
)

// Reject implements items.Store. The status change, claim release, comment,
// item.changed entry, and message.created entry commit together. A second
// reject finds the row already rejected and stores nothing.
func (m *MySQL) Reject(ctx context.Context, id string, note items.Note) (items.Record, error) {
	tx, q, err := beginTx(ctx, m.q)
	if err != nil {
		return items.Record{}, err
	}
	defer func() { _ = tx.Rollback() }()
	cur, err := lockForEdit(ctx, q, id)
	if err != nil {
		return items.Record{}, err
	}
	if cur.Status == items.StatusRejected {
		return items.Record{}, items.ErrAlreadyRejected
	}
	at := note.At.UTC().Truncate(time.Microsecond)
	n, err := q.RejectItem(ctx, RejectItemParams{
		RejectedAt:      sql.NullTime{Time: at, Valid: true},
		StatusChangedAt: at,
		ID:              id,
	})
	if err != nil {
		return items.Record{}, err
	}
	if n != 1 {
		return items.Record{}, items.ErrAlreadyRejected
	}
	if err := q.DeleteClaim(ctx, id); err != nil {
		return items.Record{}, err
	}
	if err := q.InsertMessage(ctx, InsertMessageParams{
		ID: note.ID, ItemID: id, StationID: nullString(cur.StationID),
		Kind: messages.KindComment, Role: messages.RoleHuman, CreatedBy: note.UserID,
		Body: note.Body, CreatedAt: at,
	}); err != nil {
		return items.Record{}, err
	}
	if err := recordChanges(ctx, q, itemChanged(id, cur.StationID, at), messageCreated(id, cur.StationID, at)); err != nil {
		return items.Record{}, err
	}
	if err := tx.Commit(); err != nil {
		return items.Record{}, err
	}
	cur.Status = items.StatusRejected
	cur.StatusChangedAt = at
	cur.RejectedAt = &at
	return m.withProperties(ctx, cur)
}

// Reopen implements items.Store. The restored status is the one recorded
// when the item was rejected. The station is left as it is.
func (m *MySQL) Reopen(ctx context.Context, id string, at time.Time) (items.Record, error) {
	tx, q, err := beginTx(ctx, m.q)
	if err != nil {
		return items.Record{}, err
	}
	defer func() { _ = tx.Rollback() }()
	cur, err := lockForEdit(ctx, q, id)
	if err != nil {
		return items.Record{}, err
	}
	if cur.Status != items.StatusRejected {
		return items.Record{}, items.ErrNotRejected
	}
	at = at.UTC().Truncate(time.Microsecond)
	n, err := q.ReopenItem(ctx, ReopenItemParams{StatusChangedAt: at, ID: id})
	if err != nil {
		return items.Record{}, err
	}
	if n != 1 {
		return items.Record{}, errors.New("rejected item has no recorded status")
	}
	row, err := q.GetItem(ctx, id)
	if err != nil {
		return items.Record{}, err
	}
	cur = recordFrom(row.ID, row.Title, row.Description, row.Source, row.CreatedBy,
		row.CreatedAt, row.StationID, row.Status, row.StatusChangedAt, row.Revision, row.RejectedAt, row.Seq)
	if err := recordChanges(ctx, q, itemChanged(id, cur.StationID, at)); err != nil {
		return items.Record{}, err
	}
	if err := tx.Commit(); err != nil {
		return items.Record{}, err
	}
	return m.withProperties(ctx, cur)
}

// Delete implements items.Store. Messages, claims, text revisions, and links
// go with the item. Each other item on those links gets one item.changed
// entry. An artifact, decision, or inspection refuses the delete and leaves
// every row in place.
func (m *MySQL) Delete(ctx context.Context, id string, at time.Time) error {
	tx, q, err := beginTx(ctx, m.q)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	cur, err := lockForEdit(ctx, q, id)
	if err != nil {
		return err
	}
	if err := itemHistory(ctx, q, id); err != nil {
		return err
	}
	peers, err := linkedPeers(ctx, q, id)
	if err != nil {
		return err
	}
	if err := q.ClearItemReplies(ctx, id); err != nil {
		return err
	}
	if err := q.DeleteItemMessages(ctx, id); err != nil {
		return err
	}
	if err := q.DeleteClaim(ctx, id); err != nil {
		return err
	}
	if err := q.DeleteItemRevisions(ctx, id); err != nil {
		return err
	}
	if err := q.DeleteItemRow(ctx, id); err != nil {
		return err
	}
	at = at.UTC().Truncate(time.Microsecond)
	entries := make([]changeEntry, 0, 1+len(peers))
	entries = append(entries, itemChanged(cur.ID, cur.StationID, at))
	for _, peer := range peers {
		entries = append(entries, itemChanged(peer.id, peer.station, at))
	}
	if err := recordChanges(ctx, q, entries...); err != nil {
		return err
	}
	return tx.Commit()
}

// linkedPeers are the other ends of links that touch id. The caller holds
// the row lock on id, so a link add or remove that touches id waits.
func linkedPeers(ctx context.Context, q *Queries, id string) ([]linkedPeer, error) {
	rows, err := q.ListLinksTouching(ctx, ListLinksTouchingParams{ItemID: id, TargetID: id})
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	out := make([]linkedPeer, 0)
	for _, row := range rows {
		other := row.TargetID
		if strings.EqualFold(row.TargetID, id) {
			other = row.ItemID
		}
		key := strings.ToLower(other)
		if key == "" || strings.EqualFold(other, id) || seen[key] {
			continue
		}
		seen[key] = true
		place, err := q.GetItemPlacement(ctx, other)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, linkedPeer{id: place.ID, station: stringPtr(place.StationID)})
	}
	return out, nil
}

type linkedPeer struct {
	id      string
	station *string
}

func lockForEdit(ctx context.Context, q *Queries, id string) (items.Record, error) {
	row, err := q.LockItemForEdit(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return items.Record{}, items.ErrItemNotFound
	}
	if err != nil {
		return items.Record{}, err
	}
	return recordFrom(row.ID, row.Title, row.Description, row.Source, row.CreatedBy,
		row.CreatedAt, row.StationID, row.Status, row.StatusChangedAt, row.Revision, row.RejectedAt, row.Seq), nil
}

// itemHistory reads at most one row from each related table.
func itemHistory(ctx context.Context, q *Queries, id string) error {
	checks := []func(context.Context, string) (string, error){
		q.ItemHasArtifact,
		q.ItemHasDecision,
		q.ItemHasInspection,
	}
	for _, check := range checks {
		_, err := check(ctx, id)
		if err == nil {
			return items.ErrHasHistory
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	}
	return nil
}
