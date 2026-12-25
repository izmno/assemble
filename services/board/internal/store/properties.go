package store

import (
	"context"
	"time"

	"github.com/Izmno/assemble/services/board/internal/items" // pragma: allowlist secret
)

// MergeProperties implements items.Store. The item row is locked, so the
// check and the write of one request commit together or not at all.
func (m *MySQL) MergeProperties(ctx context.Context, id string, at time.Time, patch map[string]*items.Value) (items.Record, error) {
	tx, q, err := beginTx(ctx, m.q)
	if err != nil {
		return items.Record{}, err
	}
	defer func() { _ = tx.Rollback() }()
	cur, err := lockForEdit(ctx, q, id)
	if err != nil {
		return items.Record{}, err
	}
	grouped, err := propertiesByItem(ctx, q, []string{id})
	if err != nil {
		return items.Record{}, err
	}
	cur.Properties = grouped[id]
	held := []items.Record{cur}
	if err := attachProjects(ctx, tx, held); err != nil {
		return items.Record{}, err
	}
	cur = held[0]
	next, changed, err := items.ApplyProperties(cur.Properties, patch)
	if err != nil {
		return items.Record{}, err
	}
	if !changed {
		cur.Properties = next
		return cur, nil
	}
	for key, value := range patch {
		if value == nil {
			if err := q.DeleteItemProperty(ctx, DeleteItemPropertyParams{ItemID: id, PropKey: key}); err != nil {
				return items.Record{}, err
			}
			continue
		}
		kind, raw := items.EncodeProperty(*value)
		if err := q.UpsertItemProperty(ctx, UpsertItemPropertyParams{
			ItemID: id, PropKey: key, Kind: kind, Value: raw,
		}); err != nil {
			return items.Record{}, err
		}
	}
	when := at.UTC().Truncate(time.Microsecond)
	if err := recordChanges(ctx, q, itemChanged(id, cur.StationID, when)); err != nil {
		return items.Record{}, err
	}
	if err := tx.Commit(); err != nil {
		return items.Record{}, err
	}
	cur.Properties = next
	held = []items.Record{cur}
	if err := attachProjects(ctx, m.q.db, held); err != nil {
		return items.Record{}, err
	}
	return held[0], nil
}

// ListProperties implements items.Store.
func (m *MySQL) ListProperties(ctx context.Context, ids []string) (map[string]items.Properties, error) {
	if len(ids) == 0 {
		return map[string]items.Properties{}, nil
	}
	return propertiesByItem(ctx, m.q, ids)
}

func (m *MySQL) withProperties(ctx context.Context, rec items.Record) (items.Record, error) {
	out, err := m.attachProperties(ctx, m.q, []items.Record{rec})
	if err != nil {
		return items.Record{}, err
	}
	return out[0], nil
}

func (m *MySQL) attachProperties(ctx context.Context, q *Queries, recs []items.Record) ([]items.Record, error) {
	if len(recs) == 0 {
		return recs, nil
	}
	ids := make([]string, len(recs))
	for i := range recs {
		ids[i] = recs[i].ID
	}
	grouped, err := propertiesByItem(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	for i := range recs {
		props := grouped[recs[i].ID]
		if props == nil {
			props = items.Properties{}
		}
		recs[i].Properties = props
	}
	if err := attachProjects(ctx, q.db, recs); err != nil {
		return nil, err
	}
	return recs, nil
}

func propertiesByItem(ctx context.Context, q *Queries, ids []string) (map[string]items.Properties, error) {
	rows, err := q.ListItemProperties(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := map[string]items.Properties{}
	for _, row := range rows {
		value, err := items.DecodeProperty(row.Kind, row.Value)
		if err != nil {
			return nil, err
		}
		props := out[row.ItemID]
		if props == nil {
			props = items.Properties{}
			out[row.ItemID] = props
		}
		props[row.PropKey] = value
	}
	return out, nil
}
