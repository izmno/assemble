package store

import (
	"context"
	"database/sql"
	"time"

	"github.com/Izmno/assemble/services/board/internal/messages" // pragma: allowlist secret
)

// Messages is the conversation store. MySQL already implements Insert and
// List for items, so conversations have their own type.
type Messages struct {
	q *Queries
}

// NewMessages wraps a pool opened with Open.
func NewMessages(db *sql.DB) *Messages {
	return &Messages{q: New(db)}
}

// GetItemPlacement implements messages.Store.
func (m *Messages) GetItemPlacement(ctx context.Context, itemID string) (messages.Placement, error) {
	row, err := m.q.GetItemPlacement(ctx, itemID)
	if err != nil {
		return messages.Placement{}, err
	}
	return messages.Placement{ID: row.ID, StationID: stringPtr(row.StationID)}, nil
}

// Get implements messages.Store.
func (m *Messages) Get(ctx context.Context, id string) (messages.Record, error) {
	row, err := m.q.GetMessage(ctx, id)
	if err != nil {
		return messages.Record{}, err
	}
	return messageRecord(row.ID, row.ItemID, row.StationID, row.Kind, row.Role, row.CreatedBy, row.Body, row.ReplyTo, row.CreatedAt, row.Resolved), nil
}

// Insert implements messages.Store.
func (m *Messages) Insert(ctx context.Context, rec messages.Record) error {
	tx, q, err := beginTx(ctx, m.q)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := q.InsertMessage(ctx, InsertMessageParams{
		ID:        rec.ID,
		ItemID:    rec.ItemID,
		StationID: nullString(rec.StationID),
		Kind:      rec.Kind,
		Role:      rec.Role,
		CreatedBy: rec.CreatedBy,
		Body:      rec.Body,
		ReplyTo:   nullString(rec.ReplyTo),
		CreatedAt: rec.CreatedAt,
	}); err != nil {
		return err
	}
	if err := recordChanges(ctx, q, messageCreated(rec.ItemID, rec.StationID, rec.CreatedAt)); err != nil {
		return err
	}
	return tx.Commit()
}

// ListInbox implements messages.Store.
func (m *Messages) ListInbox(ctx context.Context, itemID string) ([]messages.Record, error) {
	rows, err := m.q.ListInboxMessages(ctx, itemID)
	return messageRecords(rows, err, func(row ListInboxMessagesRow) messages.Record {
		return messageRecord(row.ID, row.ItemID, row.StationID, row.Kind, row.Role, row.CreatedBy, row.Body, row.ReplyTo, row.CreatedAt, row.Resolved)
	})
}

// ListStation implements messages.Store.
func (m *Messages) ListStation(ctx context.Context, itemID, stationID string) ([]messages.Record, error) {
	rows, err := m.q.ListStationMessages(ctx, ListStationMessagesParams{
		ItemID:    itemID,
		StationID: sql.NullString{String: stationID, Valid: true},
	})
	return messageRecords(rows, err, func(row ListStationMessagesRow) messages.Record {
		return messageRecord(row.ID, row.ItemID, row.StationID, row.Kind, row.Role, row.CreatedBy, row.Body, row.ReplyTo, row.CreatedAt, row.Resolved)
	})
}

func messageRecords[T any](rows []T, err error, conv func(T) messages.Record) ([]messages.Record, error) {
	if err != nil {
		return nil, err
	}
	out := make([]messages.Record, 0, len(rows))
	for _, row := range rows {
		out = append(out, conv(row))
	}
	return out, nil
}

func messageRecord(id, itemID string, stationID sql.NullString, kind, role, createdBy, body string, replyTo sql.NullString, createdAt time.Time, hasReply bool) messages.Record {
	return messages.Record{
		ID:        id,
		ItemID:    itemID,
		StationID: stringPtr(stationID),
		Kind:      kind,
		Role:      role,
		CreatedBy: createdBy,
		Body:      body,
		ReplyTo:   stringPtr(replyTo),
		HasReply:  hasReply,
		CreatedAt: createdAt.UTC(),
	}
}

var _ messages.Store = (*Messages)(nil)
