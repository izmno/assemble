package store_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Izmno/assemble/pkg/item"                        // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/httpapi" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/store"   // pragma: allowlist secret
)

func TestMigrateItemRevisions(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	if version, dirty := migrationVersion(ctx, t, db); version != 23 || dirty {
		t.Fatalf("version %d dirty %v", version, dirty)
	}
	if schemaCount(ctx, t, db, `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = DATABASE() AND table_name = 'board_item_revisions'`) != 1 {
		t.Fatal("table")
	}
	if got := columnType(ctx, t, db, "description"); got != "mediumtext" {
		t.Fatalf("description %s", got)
	}
	if err := store.Steps(testDSN, -11); err != nil {
		t.Fatal(err)
	}
	if version, dirty := migrationVersion(ctx, t, db); version != 12 || dirty || schemaCount(ctx, t, db, `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = DATABASE() AND table_name = 'board_item_revisions'`) != 0 {
		t.Fatalf("down %d dirty %v", version, dirty)
	}
	if got := columnType(ctx, t, db, "description"); got != "varchar(5000)" {
		t.Fatalf("narrow %s", got)
	}
	if err := store.Migrate(testDSN); err != nil || columnType(ctx, t, db, "description") != "mediumtext" {
		t.Fatal(err)
	}
}

func TestExistingItemStartsAtRevision1(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	if err := store.Steps(testDSN, -11); err != nil {
		t.Fatal(err)
	}
	if version, dirty := migrationVersion(ctx, t, db); version != 12 || dirty {
		t.Fatalf("version %d dirty %v", version, dirty)
	}
	const id = "11111111-1111-4111-8111-111111111111"
	if _, err := db.ExecContext(ctx, `
		INSERT INTO board_items (id, title, description, created_by, created_at, status, status_changed_at)
		VALUES (?, 'A', 'd', 'user-ada', '2026-12-11 12:00:00.000000', 'in_progress', '2026-12-11 12:00:00.000000')`, id); err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	got, err := store.NewMySQL(db).Get(ctx, id)
	if err != nil || got.Title != "A" || got.Description == nil || *got.Description != "d" || got.Revision != 1 {
		t.Fatalf("%v %+v", err, got)
	}
}

func TestLongDescriptionRoundTrip(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := migrated(ctx, t)
	const id = "22222222-2222-4222-8222-222222222222"
	desc := strings.Repeat("a", 20000)
	if _, err := db.ExecContext(ctx, `
		INSERT INTO board_items (id, title, description, created_by, created_at, status, status_changed_at)
		VALUES (?, 'Long', ?, 'user-ada', '2026-12-11 12:00:00.000000', 'in_progress', '2026-12-11 12:00:00.000000')`, id, desc); err != nil {
		t.Fatal(err)
	}
	got, err := store.NewMySQL(db).Get(ctx, id)
	if err != nil || got.Description == nil || *got.Description != desc {
		t.Fatalf("%v len %d", err, len(stringOrEmpty(got.Description)))
	}
	if err := store.Steps(testDSN, -11); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := db.QueryRowContext(ctx, `SELECT CHAR_LENGTH(description) FROM board_items WHERE id = ?`, id).Scan(&n); err != nil || n != 5000 {
		t.Fatalf("truncated %d %v", n, err)
	}
	if columnType(ctx, t, db, "description") != "varchar(5000)" {
		t.Fatal(columnType(ctx, t, db, "description"))
	}
}

func TestCreateLongDescription(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := migrated(ctx, t)
	users := &directory{names: map[string]string{"user-ada": "Ada Lovelace"}}
	h := httpapi.Router(httpapi.New(items.New(store.NewMySQL(db), users), nil, nil, nil, nil, nil, nil))
	desc := strings.Repeat("a", 20000)
	status, raw := postBoard(ctx, t, h, "/v1/items", `{"userId":"user-ada","title":"Long","description":"`+desc+`"}`)
	var created struct {
		ID          string  `json:"id"`
		Description *string `json:"description"`
	}
	if status != http.StatusCreated || json.Unmarshal([]byte(raw), &created) != nil || created.ID == "" || created.Description == nil || *created.Description != desc {
		t.Fatalf("create %d", status)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/v1/items/"+created.ID, nil)
	h.ServeHTTP(rec, req.WithContext(ctx))
	var got struct {
		Description *string `json:"description"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &got) != nil || got.Description == nil || *got.Description != desc {
		t.Fatalf("read %d", rec.Code)
	}
}

func TestMySQLEditIsAtomic(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := migrated(ctx, t)
	users := &directory{names: map[string]string{"user-ada": "Ada Lovelace"}}
	when := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	svc := items.New(store.NewMySQL(db), users)
	svc.SetClock(func() time.Time { return when })
	created, err := svc.Create(ctx, "user-ada", item.Input{Title: "A", Description: strPtr("d")})
	if err != nil || created.Revision != 1 {
		t.Fatal(err)
	}
	before := changeCount(ctx, t, db, created.ID, "item.changed")
	type result struct {
		item items.Item
		err  error
	}
	results := make([]result, 2)
	var wg sync.WaitGroup
	start := make(chan struct{})
	titles := []string{"Left", "Right"}
	for i := range titles {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			results[i].item, results[i].err = svc.Edit(ctx, created.ID, items.Edit{UserID: "user-ada", Revision: 1, Title: &titles[i]})
		}(i)
	}
	close(start)
	wg.Wait()
	var won int
	var title string
	for _, res := range results {
		switch {
		case res.err == nil && res.item.Revision == 2:
			won++
			title = res.item.Title
		case errors.Is(res.err, items.ErrStaleRevision):
		default:
			t.Fatalf("%v %+v", res.err, res.item)
		}
	}
	if won != 1 || (title != "Left" && title != "Right") {
		t.Fatalf("won %d title %s %+v", won, title, results)
	}
	got, err := svc.Get(ctx, created.ID)
	revs, revErr := svc.Revisions(ctx, created.ID)
	if err != nil || revErr != nil || got.Title != title || got.Description == nil || *got.Description != "d" || got.Revision != 2 || len(revs) != 1 || revs[0].Revision != 1 || revs[0].Title != "A" || revs[0].EditedBy != "Ada Lovelace" {
		t.Fatalf("%v %v %+v %+v", err, revErr, got, revs)
	}
	if changeCount(ctx, t, db, created.ID, "item.changed") != before+1 {
		t.Fatal("change feed")
	}
	stale := "C"
	if _, err := svc.Edit(ctx, created.ID, items.Edit{UserID: "user-ada", Revision: 1, Title: &stale}); !errors.Is(err, items.ErrStaleRevision) || changeCount(ctx, t, db, created.ID, "item.changed") != before+1 {
		t.Fatal(err)
	}
	spaced := " " + title + " "
	noop, err := svc.Edit(ctx, created.ID, items.Edit{UserID: "user-ada", Revision: 2, Title: &spaced})
	revs, revErr = svc.Revisions(ctx, created.ID)
	if err != nil || revErr != nil || noop.Revision != 2 || noop.Title != title || len(revs) != 1 || changeCount(ctx, t, db, created.ID, "item.changed") != before+1 {
		t.Fatalf("noop %v %v %+v %+v", err, revErr, noop, revs)
	}
}

func columnType(ctx context.Context, t *testing.T, db *sql.DB, column string) string {
	t.Helper()
	var kind string
	err := db.QueryRowContext(ctx, `
		SELECT column_type FROM information_schema.columns
		WHERE table_schema = DATABASE() AND table_name = 'board_items' AND column_name = ?`, column).Scan(&kind)
	if err != nil {
		t.Fatal(err)
	}
	return kind
}

func stringOrEmpty(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
