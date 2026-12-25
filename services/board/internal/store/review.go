package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Izmno/assemble/services/board/internal/flags"    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items"    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/messages" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/review"   // pragma: allowlist secret
)

// Reviews is the decision store. It keeps the pool so Decide can run a transaction.
type Reviews struct {
	db *sql.DB
	q  *Queries
}

// NewReviews wraps a pool opened with Open.
func NewReviews(db *sql.DB) *Reviews {
	return &Reviews{db: db, q: New(db)}
}

// GetItem implements review.Store. A missing row is ErrItemNotFound.
func (r *Reviews) GetItem(ctx context.Context, id string) (review.ItemRecord, error) {
	row, err := r.q.GetItem(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return review.ItemRecord{}, review.ErrItemNotFound
	}
	if err != nil {
		return review.ItemRecord{}, err
	}
	return withReviewProject(ctx, r.db, itemRecord(row))
}

// Decide implements review.Store. It locks the item, passes that row to build,
// then inserts the decision and a comment, outdates the planned stations, and
// moves the item. A send-back flags every item that depends on this one.
// An error from build is returned unchanged and the transaction rolls back.
func (r *Reviews) Decide(ctx context.Context, itemID string, build func(review.State) (review.Plan, error)) (review.ItemRecord, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return review.ItemRecord{}, err
	}
	defer func() { _ = tx.Rollback() }()

	q := r.q.WithTx(tx)
	state, err := lockedState(ctx, q, itemID)
	if err != nil {
		return review.ItemRecord{}, err
	}
	plan, err := build(state)
	if err != nil {
		return review.ItemRecord{}, err
	}
	if err := q.InsertDecision(ctx, InsertDecisionParams{
		ID: plan.ID, ItemID: plan.ItemID, StationID: plan.StationID, Decision: plan.Decision,
		ArtifactVersion: uint32(plan.ArtifactVersion), TargetStationID: nullString(plan.TargetStationID),
		Comment:   nullString(plan.Comment),
		DecidedBy: plan.UserID, CreatedAt: plan.At,
	}); err != nil {
		return review.ItemRecord{}, err
	}
	if err := q.InsertMessage(ctx, InsertMessageParams{
		ID: plan.MessageID, ItemID: plan.ItemID, Kind: messages.KindComment, Role: messages.RoleHuman,
		StationID: sql.NullString{String: plan.MessageStationID, Valid: true},
		CreatedBy: plan.UserID, Body: plan.Body, CreatedAt: plan.At,
	}); err != nil {
		return review.ItemRecord{}, err
	}
	for _, stationID := range plan.Outdate {
		if err := q.OutdateArtifact(ctx, OutdateArtifactParams{
			ItemID: plan.ItemID, StationID: stationID,
		}); err != nil {
			return review.ItemRecord{}, err
		}
	}
	if err := q.MoveItem(ctx, MoveItemParams{
		StationID: sql.NullString{String: plan.NextStationID, Valid: true},
		Status:    plan.NextStatus, StatusChangedAt: plan.At, ID: plan.ItemID,
	}); err != nil {
		return review.ItemRecord{}, err
	}
	row, err := q.GetItem(ctx, itemID)
	if err != nil {
		return review.ItemRecord{}, err
	}
	if err := recordChanges(ctx, q,
		itemChanged(row.ID, stringPtr(row.StationID), plan.At),
		messageCreated(plan.ItemID, stationPtr(plan.MessageStationID), plan.At),
	); err != nil {
		return review.ItemRecord{}, err
	}
	// Only a send-back plan has a target station.
	if plan.TargetStationID != nil {
		if err := raiseFlags(ctx, q, row.ID, flags.ReasonSentBack, `"`+row.Title+`" was sent back`, plan.At); err != nil {
			return review.ItemRecord{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return review.ItemRecord{}, err
	}
	return withReviewProject(ctx, r.db, itemRecord(row))
}

func withReviewProject(ctx context.Context, db *sql.DB, rec review.ItemRecord) (review.ItemRecord, error) {
	held := []items.Record{{ID: rec.ID}}
	if err := attachProjects(ctx, db, held); err != nil {
		return review.ItemRecord{}, err
	}
	if held[0].Project != nil {
		copied := *held[0].Project
		rec.Project = &copied
	}
	return rec, nil
}

func lockedState(ctx context.Context, q *Queries, itemID string) (review.State, error) {
	row, err := q.LockItem(ctx, itemID)
	if errors.Is(err, sql.ErrNoRows) {
		return review.State{}, review.ErrItemNotFound
	}
	if err != nil {
		return review.State{}, err
	}
	state := review.State{ID: row.ID, StationID: stringPtr(row.StationID), Status: row.Status}
	if state.StationID == nil {
		return state, nil
	}
	version, err := q.GetCurrentArtifactVersion(ctx, GetCurrentArtifactVersionParams{
		ItemID: state.ID, StationID: *state.StationID,
	})
	if errors.Is(err, sql.ErrNoRows) {
		version, err = 0, nil
	}
	if err != nil {
		return review.State{}, err
	}
	open, err := q.CountOpenQuestions(ctx, CountOpenQuestionsParams{
		ItemID: state.ID, StationID: sql.NullString{String: *state.StationID, Valid: true},
	})
	if err != nil {
		return review.State{}, err
	}
	blocking, err := q.CountBlockingInspections(ctx, CountBlockingInspectionsParams{
		ItemID: state.ID, StationID: *state.StationID, ArtifactVersion: version,
	})
	if err != nil {
		return review.State{}, err
	}
	state.CurrentVersion = int(version)
	state.OpenQuestions = int(open)
	state.BlockingInspections = int(blocking)
	return state, nil
}

func itemRecord(row GetItemRow) review.ItemRecord {
	return review.ItemRecord{
		ID: row.ID, Title: row.Title, UserID: row.CreatedBy, Status: row.Status,
		Description: stringPtr(row.Description), Source: stringPtr(row.Source),
		StationID: stringPtr(row.StationID), CreatedAt: row.CreatedAt.UTC(),
		StatusChangedAt: row.StatusChangedAt.UTC(), Revision: int(row.Revision),
		Number: int64(row.Seq),
	}
}

var _ review.Store = (*Reviews)(nil)
