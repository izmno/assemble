package store_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/Izmno/assemble/services/board/internal/projects" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/store"    // pragma: allowlist secret
)

const (
	projectLineMain  = "6f1c2a90-4b8e-4d31-9c7a-1e5d8f0a2b46"
	projectLineOther = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
)

func TestBD_PLN_05_MySQLExistingProjectsHaveNullLine(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	if err := store.Steps(testDSN, -5); err != nil {
		t.Fatal(err)
	}
	if version, dirty := migrationVersion(ctx, t, db); version != 23 || dirty {
		t.Fatalf("version %d dirty %v", version, dirty)
	}
	if schemaCount(ctx, t, db, `SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = 'board_projects' AND column_name = 'line_id'`) != 0 {
		t.Fatal("line_id present before 24")
	}
	const id = "11111111-1111-4111-8111-111111111111"
	if _, err := db.ExecContext(ctx, `
		INSERT INTO board_projects (id, name, description, created_at)
		VALUES (?, 'Kept', 'before', '2026-12-11 12:00:00.000000')`, id); err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	if version, dirty := migrationVersion(ctx, t, db); version != 28 || dirty {
		t.Fatalf("up %d dirty %v", version, dirty)
	}
	var line sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT line_id FROM board_projects WHERE id = ?`, id).Scan(&line); err != nil || line.Valid {
		t.Fatalf("existing %v valid %v", err, line.Valid)
	}
	got, err := store.NewProjects(db).Get(ctx, id)
	if err != nil || got.Name != "Kept" || got.LineID != nil {
		t.Fatalf("%v %+v", err, got)
	}
	if err := store.Steps(testDSN, -5); err != nil {
		t.Fatal(err)
	}
	if version, dirty := migrationVersion(ctx, t, db); version != 23 || dirty || schemaCount(ctx, t, db, `SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = 'board_projects' AND column_name = 'line_id'`) != 0 {
		t.Fatalf("down %d dirty %v", version, dirty)
	}
	var name string
	if err := db.QueryRowContext(ctx, `SELECT name FROM board_projects WHERE id = ?`, id).Scan(&name); err != nil || name != "Kept" {
		t.Fatalf("kept %v %s", err, name)
	}
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	got, err = store.NewProjects(db).Get(ctx, id)
	if err != nil || got.LineID != nil {
		t.Fatalf("again %v %+v", err, got)
	}
}

func TestBD_PLN_MySQLStoresAndSharesLine(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	db := migrated(ctx, t)
	svc := projects.New(store.NewProjects(db))
	svc.SetLines(projectLineList{ids: []string{projectLineMain, projectLineOther}})
	other := projectLineOther
	a, err := svc.Create(ctx, "Alpha", nil, &other)
	if err != nil || a.LineID == nil || *a.LineID != projectLineOther {
		t.Fatalf("alpha %v %+v", err, a)
	}
	b, err := svc.Create(ctx, "Beta", nil, &other)
	if err != nil || b.LineID == nil || *b.LineID != projectLineOther {
		t.Fatalf("beta %v %+v", err, b)
	}
	updated, err := svc.Update(ctx, a.ID, projects.Patch{HasLineID: true})
	if err != nil || updated.LineID != nil || updated.Name != "Alpha" {
		t.Fatalf("clear %v %+v", err, updated)
	}
	kept, err := store.NewProjects(db).Get(ctx, b.ID)
	if err != nil || kept.LineID == nil || *kept.LineID != projectLineOther {
		t.Fatalf("shared %v %+v", err, kept)
	}
}

func TestBD_PLN_03_MySQLProjectAnswersIncludeLineID(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	db := migrated(ctx, t)
	h := itemProjectMySQL(t, db)
	status, raw := serveJSON(t, h, http.MethodPost, "/v1/projects", `{"name":"Plain"}`)
	created := decodeMap(t, raw)
	if status != http.StatusCreated || created["lineId"] != nil {
		t.Fatalf("create %d %s", status, raw)
	}
	if _, ok := created["lineId"]; !ok {
		t.Fatalf("missing lineId %s", raw)
	}
	id, _ := created["id"].(string)
	status, raw = serveJSON(t, h, http.MethodGet, "/v1/projects", "")
	listed := decodeMap(t, raw)
	if status != http.StatusOK {
		t.Fatalf("list %d %s", status, raw)
	}
	rows, _ := listed["projects"].([]any)
	if len(rows) != 1 {
		t.Fatalf("list %s", raw)
	}
	first, _ := rows[0].(map[string]any)
	if first["id"] != id || first["lineId"] != nil {
		t.Fatalf("list row %s", raw)
	}
	status, raw = serveJSON(t, h, http.MethodPatch, "/v1/projects/"+id, `{"description":"d"}`)
	patched := decodeMap(t, raw)
	if status != http.StatusOK || patched["lineId"] != nil {
		t.Fatalf("patch %d %s", status, raw)
	}
	if _, err := json.Marshal(patched); err != nil {
		t.Fatal(err)
	}
}

type projectLineList struct {
	ids []string
}

func (p projectLineList) Lines(context.Context) ([]string, error) {
	return append([]string(nil), p.ids...), nil
}
