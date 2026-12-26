package store

import (
	"context"
	"database/sql"
	"errors"
	"math"

	"github.com/Izmno/assemble/services/artifacts/internal/docs" // pragma: allowlist secret
)

// Versions implements docs.Store.
type Versions struct {
	db *sql.DB
	q  *Queries
}

// NewVersions wraps a pool.
func NewVersions(db *sql.DB) *Versions {
	return &Versions{db: db, q: New(db)}
}

// Insert implements docs.Store.
func (v *Versions) Insert(ctx context.Context, row docs.VersionFacts) error {
	return writeVersion(ctx, v.q, row)
}

// Get implements docs.Store.
func (v *Versions) Get(ctx context.Context, artifactID string, version int) (docs.VersionFacts, error) {
	if version < 1 || version > math.MaxInt32 {
		return docs.VersionFacts{}, docs.ErrNotFound
	}
	row, err := v.q.GetVersion(ctx, GetVersionParams{ArtifactID: artifactID, Version: int32(version)})
	if errors.Is(err, sql.ErrNoRows) {
		return docs.VersionFacts{}, docs.ErrNotFound
	}
	if err != nil {
		return docs.VersionFacts{}, err
	}
	return toVersionFacts(row), nil
}

// Latest implements docs.Store.
func (v *Versions) Latest(ctx context.Context, artifactID string) (docs.VersionFacts, error) {
	row, err := v.q.GetLatestVersion(ctx, artifactID)
	if errors.Is(err, sql.ErrNoRows) {
		return docs.VersionFacts{}, docs.ErrNotFound
	}
	if err != nil {
		return docs.VersionFacts{}, err
	}
	return toVersionFacts(row), nil
}

// List implements docs.Store.
func (v *Versions) List(ctx context.Context, artifactID string) ([]docs.VersionFacts, error) {
	rows, err := v.q.ListVersions(ctx, artifactID)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, docs.ErrNotFound
	}
	out := make([]docs.VersionFacts, 0, len(rows))
	for _, row := range rows {
		out = append(out, toVersionFacts(row))
	}
	return out, nil
}

// Append implements docs.Store. It locks every stored version of the
// artifact, then inserts latest+1 with the pinned type of those rows.
func (v *Versions) Append(ctx context.Context, row docs.VersionFacts) (docs.VersionFacts, error) {
	tx, err := v.db.BeginTx(ctx, nil)
	if err != nil {
		return docs.VersionFacts{}, err
	}
	defer func() { _ = tx.Rollback() }()
	q := v.q.WithTx(tx)
	rows, err := q.LockArtifactVersions(ctx, row.ID)
	if err != nil {
		return docs.VersionFacts{}, err
	}
	if len(rows) == 0 {
		return docs.VersionFacts{}, docs.ErrNotFound
	}
	latest := rows[0]
	for _, stored := range rows[1:] {
		if stored.Version > latest.Version {
			latest = stored
		}
	}
	if int(latest.Version) >= math.MaxInt32 {
		return docs.VersionFacts{}, errors.New("version overflow")
	}
	row.Version = int(latest.Version) + 1
	row.TypeID = latest.TypeID
	row.TypeVersion = int(latest.TypeVersion)
	row.MediaType = latest.MediaType
	if err := writeVersion(ctx, q, row); err != nil {
		return docs.VersionFacts{}, err
	}
	if err := tx.Commit(); err != nil {
		return docs.VersionFacts{}, err
	}
	return row, nil
}

func writeVersion(ctx context.Context, q *Queries, row docs.VersionFacts) error {
	return q.InsertVersion(ctx, InsertVersionParams{
		ArtifactID:  row.ID,
		Version:     int32(row.Version),
		TypeID:      row.TypeID,
		TypeVersion: int32(row.TypeVersion),
		MediaType:   row.MediaType,
		SizeBytes:   row.SizeBytes,
		Sha256:      row.SHA256,
		ObjectKey:   row.ObjectKey,
		CreatedBy:   row.CreatedBy,
		CreatedAt:   row.CreatedAt,
	})
}

func toVersionFacts(row ArtifactsVersion) docs.VersionFacts {
	return docs.VersionFacts{
		ID:          row.ArtifactID,
		Version:     int(row.Version),
		TypeID:      row.TypeID,
		TypeVersion: int(row.TypeVersion),
		MediaType:   row.MediaType,
		SizeBytes:   row.SizeBytes,
		SHA256:      row.Sha256,
		ObjectKey:   row.ObjectKey,
		CreatedBy:   row.CreatedBy,
		CreatedAt:   row.CreatedAt.UTC(),
	}
}
