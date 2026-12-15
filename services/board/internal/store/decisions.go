package store

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"time"

	"github.com/Izmno/assemble/services/board/internal/decisions" // pragma: allowlist secret
)

// Decisions lists rows in board_decisions. The queries read at most 101 rows.
type Decisions struct {
	q *Queries
}

// NewDecisions wraps a pool opened with Open.
func NewDecisions(db *sql.DB) *Decisions {
	return &Decisions{q: New(db)}
}

// List implements decisions.Store. An item id selects that item's rows
// through the unique key that starts with item_id; the decision word, when
// set, is then a plain filter on those rows. A missing lower bound is year 1000, and a
// missing cursor is past the end of DATETIME, so every stored row qualifies.
// The SQL asks for 101 rows, one more than a page.
func (d *Decisions) List(ctx context.Context, f decisions.Filter, beforeAt *time.Time, beforeSeq uint64, limit int) ([]decisions.Record, error) {
	if limit != decisions.PageSize+1 {
		return nil, fmt.Errorf("decision list limit %d", limit)
	}
	since, at, seq := decisionBounds(f.Since, beforeAt, beforeSeq)
	switch {
	case f.ItemID != "":
		rows, err := d.q.ListDecisionsByItem(ctx, ListDecisionsByItemParams{
			ItemID: f.ItemID, Decision: f.Decision, Since: since, BeforeAt: at, BeforeSeq: seq,
		})
		return mapDecisions(rows, err, func(row ListDecisionsByItemRow) decisions.Record {
			return decisionRecord(ListDecisionsRow(row))
		})
	case f.Decision != "":
		rows, err := d.q.ListDecisionsByType(ctx, ListDecisionsByTypeParams{
			Decision: f.Decision, Since: since, BeforeAt: at, BeforeSeq: seq,
		})
		return mapDecisions(rows, err, func(row ListDecisionsByTypeRow) decisions.Record {
			return decisionRecord(ListDecisionsRow(row))
		})
	default:
		rows, err := d.q.ListDecisions(ctx, ListDecisionsParams{Since: since, BeforeAt: at, BeforeSeq: seq})
		return mapDecisions(rows, err, decisionRecord)
	}
}

func decisionBounds(since time.Time, beforeAt *time.Time, beforeSeq uint64) (time.Time, time.Time, uint64) {
	if since.IsZero() {
		since = time.Date(1000, 1, 1, 0, 0, 0, 0, time.UTC)
	}
	at := time.Date(9999, 12, 31, 23, 59, 59, 999999000, time.UTC)
	seq := uint64(math.MaxInt64)
	if beforeAt != nil {
		at = beforeAt.UTC()
		seq = beforeSeq
	}
	return since, at, seq
}

func mapDecisions[T any](rows []T, err error, conv func(T) decisions.Record) ([]decisions.Record, error) {
	if err != nil {
		return nil, err
	}
	out := make([]decisions.Record, 0, len(rows))
	for _, row := range rows {
		out = append(out, conv(row))
	}
	return out, nil
}

// decisionRecord maps a row. The three list queries select the same columns,
// so their row types convert to ListDecisionsRow.
func decisionRecord(row ListDecisionsRow) decisions.Record {
	return decisions.Record{
		ItemID:          row.ItemID,
		StationID:       row.StationID,
		ArtifactVersion: int(row.ArtifactVersion),
		Decision:        row.Decision,
		TargetStationID: stringPtr(row.TargetStationID),
		Comment:         stringPtr(row.Comment),
		DecidedBy:       row.DecidedBy,
		At:              row.CreatedAt.UTC(),
		Seq:             row.Seq,
	}
}

var _ decisions.Store = (*Decisions)(nil)
