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

func TestMigrateAddsNullableArtifactRefs(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	if err := store.Steps(testDSN, -2); err != nil {
		t.Fatal(err)
	}
	if version, dirty := migrationVersion(ctx, t, db); version != 21 || dirty {
		t.Fatalf("version %d dirty %v", version, dirty)
	}
	if artifactRefColumns(ctx, t, db) != 0 {
		t.Fatal("columns present before 22")
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO board_items (id, title, created_by, created_at, status, status_changed_at)
		VALUES ('11111111-1111-4111-8111-111111111111', 'Kept', 'user-ada', '2026-12-11 12:00:00.123456', 'in_progress', '2026-12-11 12:00:00.123456')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO board_artifacts (id, item_id, station_id, version, type, status, content, created_by, created_at)
		VALUES ('aaaaaaaa-1111-4111-8111-111111111111', '11111111-1111-4111-8111-111111111111', 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa', 1, 'text', 'current', 'legacy', 'user-ada', '2026-12-11 12:00:00.123456')`); err != nil {
		t.Fatal(err)
	}
	if err := store.Steps(testDSN, 1); err != nil {
		t.Fatal(err)
	}
	if version, dirty := migrationVersion(ctx, t, db); version != 22 || dirty || artifactRefColumns(ctx, t, db) != 2 {
		t.Fatalf("up %d dirty %v cols %d", version, dirty, artifactRefColumns(ctx, t, db))
	}
	var content string
	var artifactID sql.NullString
	var artifactVersion sql.NullInt32
	if err := db.QueryRowContext(ctx, `SELECT content, artifact_id, artifact_version FROM board_artifacts WHERE id = 'aaaaaaaa-1111-4111-8111-111111111111'`).Scan(&content, &artifactID, &artifactVersion); err != nil {
		t.Fatal(err)
	}
	if content != "legacy" || artifactID.Valid || artifactVersion.Valid {
		t.Fatalf("legacy %q %v %v", content, artifactID, artifactVersion)
	}
	if err := store.Steps(testDSN, -1); err != nil {
		t.Fatal(err)
	}
	if version, dirty := migrationVersion(ctx, t, db); version != 21 || dirty || artifactRefColumns(ctx, t, db) != 0 {
		t.Fatalf("down %d dirty %v cols %d", version, dirty, artifactRefColumns(ctx, t, db))
	}
}

func TestMigrateDropsArtifactContent(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	if err := store.Steps(testDSN, -1); err != nil {
		t.Fatal(err)
	}
	if version, dirty := migrationVersion(ctx, t, db); version != 22 || dirty || artifactContentColumn(ctx, t, db) != 1 {
		t.Fatalf("before %d dirty %v content %d", version, dirty, artifactContentColumn(ctx, t, db))
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO board_items (id, title, created_by, created_at, station_id, status, status_changed_at)
		VALUES ('11111111-1111-4111-8111-111111111111', 'Kept', 'user-ada', '2026-12-11 12:00:00.123456', 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa', 'awaiting_review', '2026-12-11 12:00:00.123456')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO board_artifacts (id, item_id, station_id, version, type, status, content, note, created_by, created_at, artifact_id, artifact_version)
		VALUES
			('aaaaaaaa-1111-4111-8111-111111111111', '11111111-1111-4111-8111-111111111111', 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa', 1, 'text', 'superseded', 'legacy', 'keep', 'user-ada', '2026-12-11 12:00:00.123456', NULL, NULL),
			('bbbbbbbb-1111-4111-8111-111111111111', '11111111-1111-4111-8111-111111111111', 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa', 2, 'text', 'current', 'pinned', NULL, 'user-grace', '2026-12-11 13:00:00.123456', '99999999-9999-4999-8999-999999999999', 1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO board_inspections (id, item_id, station_id, artifact_version, created_by, kind, verdict, findings, major_findings, created_at)
		VALUES ('cccccccc-1111-4111-8111-111111111111', '11111111-1111-4111-8111-111111111111', 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa', 2, 'user-ada', 'human', 'pass', '[]', 0, '2026-12-11 14:00:00.123456')`); err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	if version, dirty := migrationVersion(ctx, t, db); version != 23 || dirty || artifactContentColumn(ctx, t, db) != 0 || artifactRefColumns(ctx, t, db) != 2 {
		t.Fatalf("up %d dirty %v content %d refs %d", version, dirty, artifactContentColumn(ctx, t, db), artifactRefColumns(ctx, t, db))
	}
	var status, createdBy string
	var note sql.NullString
	var artifactID sql.NullString
	var artifactVersion sql.NullInt32
	if err := db.QueryRowContext(ctx, `SELECT status, note, created_by, artifact_id, artifact_version FROM board_artifacts WHERE id = 'bbbbbbbb-1111-4111-8111-111111111111'`).Scan(&status, &note, &createdBy, &artifactID, &artifactVersion); err != nil {
		t.Fatal(err)
	}
	if status != "current" || note.Valid || createdBy != "user-grace" || !artifactID.Valid || artifactID.String != "99999999-9999-4999-8999-999999999999" || !artifactVersion.Valid || artifactVersion.Int32 != 1 {
		t.Fatalf("kept %s %v %s %v %v", status, note, createdBy, artifactID, artifactVersion)
	}
	if err := db.QueryRowContext(ctx, `SELECT status, note, created_by, artifact_id, artifact_version FROM board_artifacts WHERE id = 'aaaaaaaa-1111-4111-8111-111111111111'`).Scan(&status, &note, &createdBy, &artifactID, &artifactVersion); err != nil {
		t.Fatal(err)
	}
	if status != "superseded" || !note.Valid || note.String != "keep" || createdBy != "user-ada" || artifactID.Valid || artifactVersion.Valid {
		t.Fatalf("legacy %s %v %s %v %v", status, note, createdBy, artifactID, artifactVersion)
	}
	if schemaCount(ctx, t, db, `SELECT COUNT(*) FROM board_inspections WHERE id = 'cccccccc-1111-4111-8111-111111111111'`) != 1 {
		t.Fatal("inspection dropped")
	}
	if schemaCount(ctx, t, db, `SELECT COUNT(*) FROM information_schema.referential_constraints WHERE constraint_schema = DATABASE() AND constraint_name = 'board_inspections_artifact_fk'`) != 1 {
		t.Fatal("inspection foreign key dropped")
	}
	got, err := store.NewArtifacts(db).Get(ctx, "11111111-1111-4111-8111-111111111111", "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", 2)
	if err != nil || got.Content != "" || got.ArtifactID != "99999999-9999-4999-8999-999999999999" || got.ArtifactVersion != 1 || got.Status != "current" {
		t.Fatalf("read %v %+v", err, got)
	}
	if err := store.Steps(testDSN, -1); err != nil {
		t.Fatal(err)
	}
	if version, dirty := migrationVersion(ctx, t, db); version != 22 || dirty || artifactContentColumn(ctx, t, db) != 1 {
		t.Fatalf("down %d dirty %v content %d", version, dirty, artifactContentColumn(ctx, t, db))
	}
}

func TestMySQLSubmitStoresArtifactReference(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	const ada = "user-ada"
	station := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	users := &directory{names: map[string]string{ada: "Ada"}}
	created, err := items.New(store.NewMySQL(db), users).Create(ctx, ada, item.Input{Title: "Refs"})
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
	var artifactID sql.NullString
	var artifactVersion sql.NullInt32
	if err := db.QueryRowContext(ctx, `SELECT artifact_id, artifact_version FROM board_artifacts WHERE item_id = ?`, created.ID).Scan(&artifactID, &artifactVersion); err != nil {
		t.Fatal(err)
	}
	if !artifactID.Valid || artifactID.String != "99999999-9999-4999-8999-999999999999" || !artifactVersion.Valid || artifactVersion.Int32 != 1 {
		t.Fatalf("%v %v", artifactID, artifactVersion)
	}
	if artifactContentColumn(ctx, t, db) != 0 {
		t.Fatal("content column still present")
	}
	got, err := svc.Get(ctx, created.ID, station, 1)
	if err != nil || got.Content != "v1" {
		t.Fatalf("get %v %+v", err, got)
	}
}

func artifactRefColumns(ctx context.Context, t *testing.T, db *sql.DB) int {
	t.Helper()
	return schemaCount(ctx, t, db, `SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = 'board_artifacts' AND column_name IN ('artifact_id', 'artifact_version')`)
}

func artifactContentColumn(ctx context.Context, t *testing.T, db *sql.DB) int {
	t.Helper()
	return schemaCount(ctx, t, db, `SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = 'board_artifacts' AND column_name = 'content'`)
}
