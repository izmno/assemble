package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/Izmno/assemble/services/board/internal/artifacts" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/flags"     // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/messages"  // pragma: allowlist secret
)

// Artifacts is the version store. It keeps the pool so Submit can run a transaction.
type Artifacts struct {
	db *sql.DB
	q  *Queries
}

// NewArtifacts wraps a pool opened with Open.
func NewArtifacts(db *sql.DB) *Artifacts {
	return &Artifacts{db: db, q: New(db)}
}

// ItemExists implements artifacts.Store. A missing row is false, not an error.
func (a *Artifacts) ItemExists(ctx context.Context, id string) (bool, error) {
	_, err := a.q.ItemExists(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// ItemStation implements artifacts.Store. A missing row is found false.
func (a *Artifacts) ItemStation(ctx context.Context, id string) (bool, *string, error) {
	row, err := a.q.GetItemPlacement(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil, nil
	}
	if err != nil {
		return false, nil, err
	}
	return true, stringPtr(row.StationID), nil
}

// ItemProject implements the artifacts project lookup. A missing item returns
// nil ids. A nil line means no project, or the project uses the first line.
func (a *Artifacts) ItemProject(ctx context.Context, itemID string) (*string, *string, error) {
	found, projectID, lineID, err := ItemProjectLine(ctx, a.db, itemID)
	if err != nil || !found {
		return nil, nil, err
	}
	return projectID, lineID, nil
}

// List implements artifacts.Store. Rows are newest first. Content is empty.
func (a *Artifacts) List(ctx context.Context, itemID string) ([]artifacts.Record, error) {
	rows, err := a.q.ListItemArtifacts(ctx, itemID)
	if err != nil {
		return nil, err
	}
	out := make([]artifacts.Record, 0, len(rows))
	for _, row := range rows {
		out = append(out, artifactRecord(row.Version, row.StationID, row.Type, row.Status, row.Note, row.CreatedBy, row.CreatedAt, row.ArtifactID, row.ArtifactVersion, row.MediaType, row.AgentID, row.AgentName))
	}
	return out, nil
}

// Get implements artifacts.Store. A missing version is artifacts.ErrNotFound.
func (a *Artifacts) Get(ctx context.Context, itemID, stationID string, version int) (artifacts.Record, error) {
	row, err := a.q.GetItemArtifact(ctx, GetItemArtifactParams{
		ItemID:    itemID,
		StationID: stationID,
		Version:   uint32(version),
	})
	if errors.Is(err, sql.ErrNoRows) {
		return artifacts.Record{}, artifacts.ErrNotFound
	}
	if err != nil {
		return artifacts.Record{}, err
	}
	return artifactRecord(row.Version, row.StationID, row.Type, row.Status, row.Note, row.CreatedBy, row.CreatedAt, row.ArtifactID, row.ArtifactVersion, row.MediaType, row.AgentID, row.AgentName), nil
}

// ListInspections implements artifacts.Store. Rows are oldest first.
func (a *Artifacts) ListInspections(ctx context.Context, itemID, stationID string, version int) ([]artifacts.InspectionRecord, error) {
	rows, err := a.q.ListActiveInspections(ctx, ListActiveInspectionsParams{
		ItemID: itemID, StationID: stationID, ArtifactVersion: uint32(version),
	})
	if err != nil {
		return nil, err
	}
	return inspectionRecords(rows)
}

func artifactRecord(version uint32, stationID, typ, status string, note sql.NullString, createdBy string, createdAt time.Time, artifactID sql.NullString, artifactVersion sql.NullInt32, mediaType sql.NullString, agentID, agentName sql.NullString) artifacts.Record {
	rec := artifacts.Record{
		Version:   int(version),
		StationID: stationID,
		Type:      typ,
		Status:    status,
		Note:      stringPtr(note),
		UserID:    createdBy,
		CreatedAt: createdAt.UTC(),
		AgentID:   stringPtr(agentID),
		AgentName: stringPtr(agentName),
	}
	if artifactID.Valid {
		rec.ArtifactID = artifactID.String
	}
	if artifactVersion.Valid {
		rec.ArtifactVersion = int(artifactVersion.Int32)
	}
	if mediaType.Valid {
		rec.MediaType = mediaType.String
	}
	return rec
}

// Submit implements artifacts.Store. It locks the item, refuses the write
// when the station changed since it was read, passes that row and the latest
// version at its station to build, then supersedes the current version,
// inserts the new one, and sets the item status. Version 2 or later at a
// station flags every item that depends on this one. An error from build is
// returned unchanged and the transaction rolls back.
func (a *Artifacts) Submit(ctx context.Context, itemID string, sub artifacts.Submission, build func(artifacts.ItemState, int) (artifacts.Record, error)) (artifacts.Record, error) {
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return artifacts.Record{}, err
	}
	defer func() { _ = tx.Rollback() }()

	q := a.q.WithTx(tx)
	row, err := q.LockItem(ctx, itemID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return artifacts.Record{}, artifacts.ErrItemNotFound
		}
		return artifacts.Record{}, err
	}
	state := artifacts.ItemState{
		ID:        row.ID,
		StationID: stringPtr(row.StationID),
		Status:    row.Status,
	}
	if !sameStation(state.StationID, sub.StationID) {
		return artifacts.Record{}, artifacts.ErrNotAccepting
	}
	taking := state.StationID == nil && sub.Take != nil
	versionAt := state.StationID
	if taking {
		versionAt = sub.Take
	}
	latest := 0
	if versionAt != nil {
		version, err := q.MaxArtifactVersion(ctx, MaxArtifactVersionParams{
			ItemID:    state.ID,
			StationID: *versionAt,
		})
		if err != nil {
			return artifacts.Record{}, err
		}
		latest = int(version)
	}
	rec, err := build(state, latest)
	if err != nil {
		return artifacts.Record{}, err
	}
	claimAt := state.StationID
	if taking {
		claimAt = sub.Take
	}
	if err := rejectSubmitClaim(ctx, q, state.ID, state.Status, claimAt, rec.UserID, rec.AgentID); err != nil {
		return artifacts.Record{}, err
	}
	if err := q.SupersedeArtifacts(ctx, SupersedeArtifactsParams{
		ItemID:    rec.ItemID,
		StationID: rec.StationID,
	}); err != nil {
		return artifacts.Record{}, err
	}
	if err := q.InsertArtifact(ctx, InsertArtifactParams{
		ID:              rec.ID,
		ItemID:          rec.ItemID,
		StationID:       rec.StationID,
		Version:         uint32(rec.Version),
		Type:            rec.Type,
		Status:          rec.Status,
		Note:            nullString(rec.Note),
		CreatedBy:       rec.UserID,
		CreatedAt:       rec.CreatedAt,
		ArtifactID:      artifactID(rec.ArtifactID),
		ArtifactVersion: artifactVersion(rec.ArtifactVersion),
		MediaType:       mediaType(rec),
		AgentID:         nullString(rec.AgentID),
		AgentName:       nullString(rec.AgentName),
	}); err != nil {
		return artifacts.Record{}, err
	}
	if taking {
		if err := q.MoveItem(ctx, MoveItemParams{
			StationID:       sql.NullString{String: *sub.Take, Valid: true},
			Status:          sub.Status,
			StatusChangedAt: rec.CreatedAt,
			ID:              rec.ItemID,
		}); err != nil {
			return artifacts.Record{}, err
		}
		if err := q.AssignInboxMessages(ctx, AssignInboxMessagesParams{
			StationID: sql.NullString{String: *sub.Take, Valid: true},
			ItemID:    rec.ItemID,
		}); err != nil {
			return artifacts.Record{}, err
		}
	} else if err := q.SetItemStatus(ctx, SetItemStatusParams{
		Status:          sub.Status,
		StatusChangedAt: rec.CreatedAt,
		ID:              rec.ItemID,
	}); err != nil {
		return artifacts.Record{}, err
	}
	if err := q.DeleteClaim(ctx, rec.ItemID); err != nil {
		return artifacts.Record{}, err
	}
	changed := state.StationID
	if taking {
		changed = sub.Take
	}
	if err := recordChanges(ctx, q, itemChanged(rec.ItemID, changed, rec.CreatedAt)); err != nil {
		return artifacts.Record{}, err
	}
	if rec.Version > 1 {
		item, err := q.GetItem(ctx, rec.ItemID)
		if err != nil {
			return artifacts.Record{}, err
		}
		if err := raiseFlags(ctx, q, rec.ItemID, flags.ReasonNewVersion,
			fmt.Sprintf(`"%s" has a new version (v%d)`, item.Title, rec.Version), rec.CreatedAt); err != nil {
			return artifacts.Record{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return artifacts.Record{}, err
	}
	return rec, nil
}

// Inspect implements artifacts.Store. It locks the item, passes that row and
// the requested version to build, then supersedes this inspector's active
// row, inserts the inspection and a comment, and reads the active rows back.
// An error from build is returned unchanged and the transaction rolls back.
func (a *Artifacts) Inspect(ctx context.Context, itemID string, version int, build func(artifacts.Locked) (artifacts.Plan, error)) (artifacts.Record, []artifacts.InspectionRecord, error) {
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return artifacts.Record{}, nil, err
	}
	defer func() { _ = tx.Rollback() }()

	q := a.q.WithTx(tx)
	locked, err := lockedArtifact(ctx, q, itemID, version)
	if err != nil {
		return artifacts.Record{}, nil, err
	}
	plan, err := build(locked)
	if err != nil {
		return artifacts.Record{}, nil, err
	}
	if locked.Artifact == nil {
		return artifacts.Record{}, nil, artifacts.ErrNotFound
	}
	if err := rejectInspectClaim(ctx, q, locked.ID, locked.Status, locked.StationID, plan.UserID, plan.AgentID); err != nil {
		return artifacts.Record{}, nil, err
	}
	if locked.Artifact.ArtifactID == "" || locked.Artifact.ArtifactVersion < 1 {
		return artifacts.Record{}, nil, artifacts.ErrNotFound
	}
	if err := writeInspection(ctx, q, plan); err != nil {
		return artifacts.Record{}, nil, err
	}
	rows, err := q.ListActiveInspections(ctx, ListActiveInspectionsParams{
		ItemID: plan.ItemID, StationID: plan.StationID, ArtifactVersion: uint32(plan.Version),
	})
	if err != nil {
		return artifacts.Record{}, nil, err
	}
	found, err := inspectionRecords(rows)
	if err != nil {
		return artifacts.Record{}, nil, err
	}
	if err := q.DeleteClaim(ctx, plan.ItemID); err != nil {
		return artifacts.Record{}, nil, err
	}
	if err := recordChanges(ctx, q,
		itemChanged(plan.ItemID, locked.StationID, plan.At),
		messageCreated(plan.ItemID, locked.StationID, plan.At),
	); err != nil {
		return artifacts.Record{}, nil, err
	}
	if err := tx.Commit(); err != nil {
		return artifacts.Record{}, nil, err
	}
	return *locked.Artifact, found, nil
}

func lockedArtifact(ctx context.Context, q *Queries, itemID string, version int) (artifacts.Locked, error) {
	row, err := q.LockItem(ctx, itemID)
	if errors.Is(err, sql.ErrNoRows) {
		return artifacts.Locked{}, artifacts.ErrItemNotFound
	}
	if err != nil {
		return artifacts.Locked{}, err
	}
	locked := artifacts.Locked{ID: row.ID, StationID: stringPtr(row.StationID), Status: row.Status}
	if locked.StationID == nil {
		return locked, nil
	}
	art, err := q.GetArtifactAt(ctx, GetArtifactAtParams{
		ItemID: itemID, StationID: *locked.StationID, Version: uint32(version),
	})
	if errors.Is(err, sql.ErrNoRows) {
		return locked, nil
	}
	if err != nil {
		return artifacts.Locked{}, err
	}
	rec := artifactRecord(art.Version, art.StationID, art.Type, art.Status, art.Note, art.CreatedBy, art.CreatedAt, art.ArtifactID, art.ArtifactVersion, art.MediaType, art.AgentID, art.AgentName)
	rec.ItemID = itemID
	locked.Artifact = &rec
	return locked, nil
}

func writeInspection(ctx context.Context, q *Queries, plan artifacts.Plan) error {
	if err := q.SupersedeInspection(ctx, SupersedeInspectionParams{
		SupersededAt:    sql.NullTime{Time: plan.At, Valid: true},
		ItemID:          plan.ItemID,
		StationID:       plan.StationID,
		ArtifactVersion: uint32(plan.Version),
		CreatedBy:       plan.UserID,
		AgentID:         nullString(plan.AgentID),
	}); err != nil {
		return err
	}
	raw, err := json.Marshal(plan.Findings)
	if err != nil {
		return err
	}
	if err := q.InsertInspection(ctx, InsertInspectionParams{
		ID: plan.ID, ItemID: plan.ItemID, StationID: plan.StationID,
		ArtifactVersion: uint32(plan.Version), CreatedBy: plan.UserID,
		AgentID: nullString(plan.AgentID), AgentName: nullString(plan.AgentName),
		Kind: plan.Kind, Verdict: plan.Verdict, Findings: raw,
		MajorFindings: uint16(plan.Major), Summary: nullString(plan.Summary), CreatedAt: plan.At,
	}); err != nil {
		return err
	}
	if err := q.InsertMessage(ctx, InsertMessageParams{
		ID: plan.MessageID, ItemID: plan.ItemID, Kind: messages.KindComment, Role: messages.RoleInspector,
		StationID: sql.NullString{String: plan.StationID, Valid: plan.StationID != ""},
		CreatedBy: plan.UserID, Body: plan.Body, CreatedAt: plan.At,
	}); err != nil {
		return err
	}
	if plan.NextStatus == "" {
		return nil
	}
	return q.SetItemStatus(ctx, SetItemStatusParams{
		Status: plan.NextStatus, StatusChangedAt: plan.At, ID: plan.ItemID,
	})
}

func inspectionRecords(rows []ListActiveInspectionsRow) ([]artifacts.InspectionRecord, error) {
	out := make([]artifacts.InspectionRecord, 0, len(rows))
	for _, row := range rows {
		findings, err := decodeFindings(row.Findings)
		if err != nil {
			return nil, err
		}
		out = append(out, artifacts.InspectionRecord{
			UserID: row.CreatedBy, Kind: row.Kind, Verdict: row.Verdict,
			Findings: findings, Summary: stringPtr(row.Summary), At: row.CreatedAt.UTC(),
			AgentID: stringPtr(row.AgentID), AgentName: stringPtr(row.AgentName),
		})
	}
	return out, nil
}

func decodeFindings(raw json.RawMessage) ([]artifacts.Finding, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return []artifacts.Finding{}, nil
	}
	var out []artifacts.Finding
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	if out == nil {
		return []artifacts.Finding{}, nil
	}
	return out, nil
}

func artifactID(id string) sql.NullString {
	if id == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: id, Valid: true}
}

func artifactVersion(version int) sql.NullInt32 {
	if version < 1 {
		return sql.NullInt32{}
	}
	return sql.NullInt32{Int32: int32(version), Valid: true}
}

func mediaType(rec artifacts.Record) sql.NullString {
	if rec.ArtifactID == "" || rec.ArtifactVersion < 1 {
		return sql.NullString{}
	}
	if rec.MediaType == "" {
		return sql.NullString{String: artifacts.MediaTypeMarkdown, Valid: true}
	}
	return sql.NullString{String: rec.MediaType, Valid: true}
}

func sameStation(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

var _ artifacts.Store = (*Artifacts)(nil)
