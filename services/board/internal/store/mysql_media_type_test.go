package store_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/Izmno/assemble/pkg/item"                          // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/artifacts" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items"     // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/store"     // pragma: allowlist secret
)

func TestMigrateBackfillsArtifactMediaType(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	if err := store.Steps(testDSN, -1); err != nil {
		t.Fatal(err)
	}
	if version, dirty := migrationVersion(ctx, t, db); version != 27 || dirty || artifactMediaTypeColumn(ctx, t, db) != 0 {
		t.Fatalf("before %d dirty %v cols %d", version, dirty, artifactMediaTypeColumn(ctx, t, db))
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO board_items (id, title, created_by, created_at, station_id, status, status_changed_at)
		VALUES ('11111111-1111-4111-8111-111111111111', 'Kept', 'user-ada', '2026-12-11 12:00:00.123456', 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa', 'awaiting_review', '2026-12-11 12:00:00.123456')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO board_artifacts (id, item_id, station_id, version, type, status, created_by, created_at, artifact_id, artifact_version)
		VALUES
			('aaaaaaaa-1111-4111-8111-111111111111', '11111111-1111-4111-8111-111111111111', 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa', 1, 'text', 'superseded', 'user-ada', '2026-12-11 12:00:00.123456', NULL, NULL),
			('bbbbbbbb-1111-4111-8111-111111111111', '11111111-1111-4111-8111-111111111111', 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa', 2, 'text', 'current', 'user-ada', '2026-12-11 13:00:00.123456', '9c2e0000-0000-4000-8000-000000000001', 1)`); err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	if version, dirty := migrationVersion(ctx, t, db); version != 28 || dirty || artifactMediaTypeColumn(ctx, t, db) != 1 {
		t.Fatalf("up %d dirty %v cols %d", version, dirty, artifactMediaTypeColumn(ctx, t, db))
	}
	var media sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT media_type FROM board_artifacts WHERE id = 'bbbbbbbb-1111-4111-8111-111111111111'`).Scan(&media); err != nil || !media.Valid || media.String != "text/markdown" {
		t.Fatalf("stored %v %v", err, media)
	}
	if err := db.QueryRowContext(ctx, `SELECT media_type FROM board_artifacts WHERE id = 'aaaaaaaa-1111-4111-8111-111111111111'`).Scan(&media); err != nil || media.Valid {
		t.Fatalf("legacy %v %v", err, media)
	}
	listed, err := store.NewArtifacts(db).List(ctx, "11111111-1111-4111-8111-111111111111")
	if err != nil || len(listed) != 2 {
		t.Fatalf("list %v %+v", err, listed)
	}
	if listed[0].Version != 2 || listed[0].ArtifactID != "9c2e0000-0000-4000-8000-000000000001" || listed[0].ArtifactVersion != 1 || listed[0].MediaType != "text/markdown" {
		t.Fatalf("stored list %+v", listed[0])
	}
	if listed[1].Version != 1 || listed[1].ArtifactID != "" || listed[1].ArtifactVersion != 0 || listed[1].MediaType != "" {
		t.Fatalf("legacy list %+v", listed[1])
	}
	if err := store.Steps(testDSN, -1); err != nil {
		t.Fatal(err)
	}
	if version, dirty := migrationVersion(ctx, t, db); version != 27 || dirty || artifactMediaTypeColumn(ctx, t, db) != 0 {
		t.Fatalf("down %d dirty %v cols %d", version, dirty, artifactMediaTypeColumn(ctx, t, db))
	}
}

func TestMySQLSubmitStoresMarkdownMediaType(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	const ada = "user-ada"
	station := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	users := &directory{names: map[string]string{ada: "Ada"}}
	created, err := items.New(store.NewMySQL(db), users).Create(ctx, ada, item.Input{Title: "Media"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE board_items SET station_id = ?, status = 'in_progress' WHERE id = ?`, station, created.ID); err != nil {
		t.Fatal(err)
	}
	svc := artifacts.New(store.NewArtifacts(db), users)
	svc.SetDocs(&stubDocs{})
	if _, err := svc.Create(ctx, created.ID, artifacts.Input{UserID: ada, Content: "v1"}); err != nil {
		t.Fatal(err)
	}
	var media sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT media_type FROM board_artifacts WHERE item_id = ?`, created.ID).Scan(&media); err != nil || !media.Valid || media.String != "text/markdown" {
		t.Fatalf("%v %v", err, media)
	}
	listed, err := svc.List(ctx, created.ID)
	if err != nil || len(listed) != 1 || listed[0].MediaType != "text/markdown" || listed[0].ArtifactVersion != 1 || listed[0].ArtifactID == "" {
		t.Fatalf("list %v %+v", err, listed)
	}
}

func artifactMediaTypeColumn(ctx context.Context, t *testing.T, db *sql.DB) int {
	t.Helper()
	return schemaCount(ctx, t, db, `SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = 'board_artifacts' AND column_name = 'media_type'`)
}
