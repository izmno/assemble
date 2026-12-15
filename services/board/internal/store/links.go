package store

import (
	"context"
	"database/sql"
	"errors"
	"sort"
	"time"

	"github.com/go-sql-driver/mysql"

	"github.com/Izmno/assemble/services/board/internal/links" // pragma: allowlist secret
)

// Add implements links.Store. The two items are locked in id order, then
// every link row, so the cycle check and the insert commit together. Two
// links that would form a cycle cannot both be stored.
func (m *MySQL) Add(ctx context.Context, itemID, targetID, typ, userID string, at time.Time) (links.Link, error) {
	if itemID == targetID {
		return links.Link{}, &links.Invalid{Message: "item cannot link to itself"}
	}
	tx, q, err := beginTx(ctx, m.q)
	if err != nil {
		return links.Link{}, err
	}
	defer func() { _ = tx.Rollback() }()
	locked, err := lockItems(ctx, q, itemID, targetID)
	if err != nil {
		return links.Link{}, err
	}
	if !locked[itemID].ok {
		return links.Link{}, links.ErrItemNotFound
	}
	if !locked[targetID].ok {
		return links.Link{}, links.ErrTargetNotFound
	}
	rows, err := q.LockLinks(ctx)
	if err != nil {
		return links.Link{}, err
	}
	if err := links.Check(lockEdges(rows), itemID, typ, targetID); err != nil {
		return links.Link{}, err
	}
	at = at.UTC().Truncate(time.Microsecond)
	if err := q.InsertItemLink(ctx, InsertItemLinkParams{
		ItemID: itemID, LinkType: typ, TargetID: targetID, CreatedBy: userID, CreatedAt: at,
	}); err != nil {
		if dupLink(err) {
			return links.Link{}, links.ErrExists
		}
		return links.Link{}, err
	}
	if err := recordChanges(ctx, q,
		itemChanged(itemID, locked[itemID].station, at),
		itemChanged(targetID, locked[targetID].station, at),
	); err != nil {
		return links.Link{}, err
	}
	if err := tx.Commit(); err != nil {
		return links.Link{}, err
	}
	return links.Link{Type: typ, TargetID: targetID, CreatedAt: at}, nil
}

// Remove implements links.Store. A missing edge deletes nothing and writes
// no change entries.
func (m *MySQL) Remove(ctx context.Context, itemID, typ, targetID string, at time.Time) error {
	tx, q, err := beginTx(ctx, m.q)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	locked, err := lockItems(ctx, q, itemID, targetID)
	if err != nil {
		return err
	}
	if !locked[itemID].ok {
		return links.ErrItemNotFound
	}
	if !locked[targetID].ok {
		return links.ErrTargetNotFound
	}
	n, err := q.DeleteItemLink(ctx, DeleteItemLinkParams{ItemID: itemID, LinkType: typ, TargetID: targetID})
	if err != nil {
		return err
	}
	if n == 0 {
		return links.ErrMissing
	}
	at = at.UTC().Truncate(time.Microsecond)
	if err := recordChanges(ctx, q,
		itemChanged(itemID, locked[itemID].station, at),
		itemChanged(targetID, locked[targetID].station, at),
	); err != nil {
		return err
	}
	return tx.Commit()
}

// Lists implements links.Store. The rows are oldest first.
func (m *MySQL) Lists(ctx context.Context, itemID string) (links.Lists, error) {
	rows, err := m.q.ListLinksTouching(ctx, ListLinksTouchingParams{ItemID: itemID, TargetID: itemID})
	if err != nil {
		return links.Lists{}, err
	}
	edges := make([]links.Edge, len(rows))
	for i, row := range rows {
		edges[i] = links.Edge{ItemID: row.ItemID, Type: row.LinkType, TargetID: row.TargetID, CreatedAt: row.CreatedAt.UTC()}
	}
	return links.Group(itemID, edges), nil
}

type heldItem struct {
	station *string
	ok      bool
}

func lockItems(ctx context.Context, q *Queries, ids ...string) (map[string]heldItem, error) {
	order := append([]string(nil), ids...)
	sort.Strings(order)
	out := make(map[string]heldItem, len(order))
	var prev string
	for _, id := range order {
		if id == prev {
			continue
		}
		prev = id
		row, err := q.LockItem(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			out[id] = heldItem{}
			continue
		}
		if err != nil {
			return nil, err
		}
		out[id] = heldItem{station: stringPtr(row.StationID), ok: true}
	}
	return out, nil
}

func lockEdges(rows []LockLinksRow) []links.Edge {
	out := make([]links.Edge, len(rows))
	for i, row := range rows {
		out[i] = links.Edge{ItemID: row.ItemID, Type: row.LinkType, TargetID: row.TargetID, CreatedAt: row.CreatedAt.UTC()}
	}
	return out
}

func dupLink(err error) bool {
	var me *mysql.MySQLError
	return errors.As(err, &me) && me.Number == 1062
}

var _ links.Store = (*MySQL)(nil)
