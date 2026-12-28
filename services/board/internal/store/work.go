package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Izmno/assemble/services/board/internal/artifacts" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items"     // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/messages"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/work"      // pragma: allowlist secret
)

// Work is the read store behind the work list.
type Work struct {
	q *Queries
}

// NewWork wraps a pool opened with Open.
func NewWork(db *sql.DB) *Work {
	return &Work{q: New(db)}
}

// ListInbox implements work.Store. Rows are Inbox items in progress, oldest status change first.
func (w *Work) ListInbox(ctx context.Context) ([]items.Record, error) {
	rows, err := w.q.ListInboxBuilderWork(ctx)
	recs, err := records(rows, err, func(row ListInboxBuilderWorkRow) items.Record {
		return recordFrom(row.ID, row.Title, row.Description, row.Source, row.CreatedBy, row.CreatedAt, row.StationID, row.Status, row.StatusChangedAt, row.Revision, row.RejectedAt, row.Seq)
	})
	return w.withProjects(ctx, recs, err)
}

// ListBuilder implements work.Store. An empty stationID lists every station.
func (w *Work) ListBuilder(ctx context.Context, stationID string) ([]items.Record, error) {
	rows, err := w.q.ListBuilderWork(ctx)
	recs, err := records(rows, err, func(row ListBuilderWorkRow) items.Record {
		return recordFrom(row.ID, row.Title, row.Description, row.Source, row.CreatedBy, row.CreatedAt, row.StationID, row.Status, row.StatusChangedAt, row.Revision, row.RejectedAt, row.Seq)
	})
	recs, err = w.withProjects(ctx, recs, err)
	return onlyStation(recs, stationID, err)
}

// ListInspector implements work.Store. An empty stationID lists every station.
func (w *Work) ListInspector(ctx context.Context, stationID string) ([]items.Record, error) {
	rows, err := w.q.ListInspectorWork(ctx)
	recs, err := records(rows, err, func(row ListInspectorWorkRow) items.Record {
		return recordFrom(row.ID, row.Title, row.Description, row.Source, row.CreatedBy, row.CreatedAt, row.StationID, row.Status, row.StatusChangedAt, row.Revision, row.RejectedAt, row.Seq)
	})
	recs, err = w.withProjects(ctx, recs, err)
	return onlyStation(recs, stationID, err)
}

func (w *Work) withProjects(ctx context.Context, recs []items.Record, err error) ([]items.Record, error) {
	if err != nil {
		return nil, err
	}
	if err := attachProjects(ctx, w.q.db, recs); err != nil {
		return nil, err
	}
	return recs, nil
}

func onlyStation(rows []items.Record, stationID string, err error) ([]items.Record, error) {
	if err != nil || stationID == "" {
		return rows, err
	}
	out := make([]items.Record, 0)
	for _, row := range rows {
		if row.StationID != nil && *row.StationID == stationID {
			out = append(out, row)
		}
	}
	return out, nil
}

// Current implements work.Store. found is false when that station holds no current version.
func (w *Work) Current(ctx context.Context, itemID, stationID string) (artifacts.Record, bool, error) {
	row, err := w.q.GetCurrentStationArtifact(ctx, GetCurrentStationArtifactParams{ItemID: itemID, StationID: stationID})
	if errors.Is(err, sql.ErrNoRows) {
		return artifacts.Record{}, false, nil
	}
	if err != nil {
		return artifacts.Record{}, false, err
	}
	rec := artifactRecord(row.Version, row.StationID, row.Type, row.Status, row.Note, row.CreatedBy, row.CreatedAt, row.ArtifactID, row.ArtifactVersion, sql.NullString{}, row.AgentID, row.AgentName)
	rec.ItemID = itemID
	return rec, true, nil
}

// Inspections implements work.Store. Rows are the active inspections, oldest first.
func (w *Work) Inspections(ctx context.Context, itemID, stationID string, version int) ([]artifacts.InspectionRecord, error) {
	rows, err := w.q.ListActiveInspections(ctx, ListActiveInspectionsParams{
		ItemID: itemID, StationID: stationID, ArtifactVersion: uint32(version),
	})
	if err != nil {
		return nil, err
	}
	return inspectionRecords(rows)
}

// Messages implements work.Store. Rows are oldest first.
func (w *Work) Messages(ctx context.Context, itemID, stationID string) ([]messages.Record, error) {
	rows, err := w.q.ListStationMessages(ctx, ListStationMessagesParams{
		ItemID:    itemID,
		StationID: sql.NullString{String: stationID, Valid: true},
	})
	return messageRecords(rows, err, func(row ListStationMessagesRow) messages.Record {
		return messageRecord(row.ID, row.ItemID, row.StationID, row.Kind, row.Role, row.CreatedBy, row.Body, row.ReplyTo, row.CreatedAt, row.Resolved)
	})
}

// InboxMessages implements work.Store. Rows are the Inbox conversation, oldest first.
func (w *Work) InboxMessages(ctx context.Context, itemID string) ([]messages.Record, error) {
	rows, err := w.q.ListInboxMessages(ctx, itemID)
	return messageRecords(rows, err, func(row ListInboxMessagesRow) messages.Record {
		return messageRecord(row.ID, row.ItemID, row.StationID, row.Kind, row.Role, row.CreatedBy, row.Body, row.ReplyTo, row.CreatedAt, row.Resolved)
	})
}

// RulesByProjectIDs implements work.Store. One query loads rules for every
// named project. A project with no saved rules is omitted from the map.
func (w *Work) RulesByProjectIDs(ctx context.Context, ids []string) (map[string]string, error) {
	return rulesByProjectIDs(ctx, w.q.db, ids)
}

var _ work.Store = (*Work)(nil)
