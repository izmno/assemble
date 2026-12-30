package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/Izmno/assemble/services/board/internal/artifacts" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/claims"    // pragma: allowlist secret
)

// Claims is the claim store. It keeps the pool so writes can lock the item.
type Claims struct {
	db *sql.DB
	q  *Queries
}

// NewClaims wraps a pool opened with Open.
func NewClaims(db *sql.DB) *Claims {
	return &Claims{db: db, q: New(db)}
}

// Exists implements claims.Store. A missing row is false, not an error.
func (c *Claims) Exists(ctx context.Context, itemID string) (bool, error) {
	_, err := c.q.ItemExists(ctx, itemID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// Mutate implements claims.Store. It locks the item, then writes or deletes
// the claim apply returns. An error from apply stores nothing.
func (c *Claims) Mutate(ctx context.Context, itemID string, apply func(claims.State, *claims.Row) (*claims.Row, error)) error {
	tx, err := c.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := c.q.WithTx(tx)
	item, err := q.LockItem(ctx, itemID)
	if errors.Is(err, sql.ErrNoRows) {
		return claims.ErrNotFound
	}
	if err != nil {
		return err
	}
	cur, err := readClaim(ctx, q, itemID)
	if err != nil {
		return err
	}
	_, projectID, lineID, err := ItemProjectLine(ctx, tx, itemID)
	if err != nil {
		return err
	}
	next, err := apply(claims.State{ID: item.ID, Status: item.Status, StationID: stringPtr(item.StationID), ProjectID: projectID, ProjectLineID: lineID}, cur)
	if err != nil {
		return err
	}
	if next == nil {
		if err := q.DeleteClaim(ctx, itemID); err != nil {
			return err
		}
		if cur != nil {
			if err := recordChanges(ctx, q, itemChanged(itemID, stationPtr(cur.StationID), time.Now().UTC().Truncate(time.Microsecond))); err != nil {
				return err
			}
		}
	} else if err := q.UpsertClaim(ctx, UpsertClaimParams{
		ItemID: next.ItemID, StationID: next.StationID, Role: next.Role,
		ClaimedBy: next.UserID, AgentID: nullString(next.AgentID), AgentName: nullString(next.AgentName),
		ClaimedAt: next.ClaimedAt, ExpiresAt: next.ExpiresAt,
	}); err != nil {
		return err
	} else if err := recordChanges(ctx, q, itemChanged(next.ItemID, stationPtr(next.StationID), next.ClaimedAt)); err != nil {
		return err
	}
	return tx.Commit()
}

// List implements claims.Store.
func (c *Claims) List(ctx context.Context, ids []string) ([]claims.Row, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := c.q.ListClaims(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]claims.Row, 0, len(rows))
	for _, row := range rows {
		out = append(out, claimRow(row))
	}
	return out, nil
}

func readClaim(ctx context.Context, q *Queries, itemID string) (*claims.Row, error) {
	row, err := q.GetClaim(ctx, itemID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	got := claimRow(row)
	return &got, nil
}

func claimRow(row BoardClaim) claims.Row {
	return claims.Row{
		ItemID: row.ItemID, StationID: row.StationID, Role: row.Role, UserID: row.ClaimedBy,
		AgentID: stringPtr(row.AgentID), AgentName: stringPtr(row.AgentName),
		ClaimedAt: row.ClaimedAt.UTC(), ExpiresAt: row.ExpiresAt.UTC(),
	}
}

// rejectSubmitClaim fails when an active builder claim stops this submission.
func rejectSubmitClaim(ctx context.Context, q *Queries, id, status string, stationID *string, userID string, agentID *string) error {
	row, err := readClaim(ctx, q, id)
	if err != nil {
		return err
	}
	if claims.BlocksSubmit(row, claims.State{ID: id, Status: status, StationID: stationID}, "builder", userID, agentID, time.Now()) {
		return artifacts.ErrAlreadyClaimed
	}
	return nil
}

// rejectInspectClaim fails when an active inspector claim stops this inspection.
func rejectInspectClaim(ctx context.Context, q *Queries, id, status string, stationID *string, userID string, agentID *string) error {
	row, err := readClaim(ctx, q, id)
	if err != nil {
		return err
	}
	if claims.BlocksInspect(row, claims.State{ID: id, Status: status, StationID: stationID}, userID, agentID, time.Now()) {
		return artifacts.ErrAlreadyClaimed
	}
	return nil
}

var _ claims.Store = (*Claims)(nil)
