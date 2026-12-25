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
	q *Queries
}

// NewVersions wraps a pool.
func NewVersions(db *sql.DB) *Versions {
	return &Versions{q: New(db)}
}

// Insert implements docs.Store.
func (v *Versions) Insert(ctx context.Context, row docs.VersionFacts) error {
	return v.q.InsertVersion(ctx, InsertVersionParams{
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
	}, nil
}
