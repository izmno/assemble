package store_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/Izmno/assemble/pkg/item"                      // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/store" // pragma: allowlist secret
)

func TestMigrateProperties(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	if version, dirty := migrationVersion(ctx, t, db); version != 29 || dirty || propertyTable(ctx, t, db) != 1 {
		t.Fatalf("version %d dirty %v table %d", version, dirty, propertyTable(ctx, t, db))
	}
	svc := items.New(store.NewMySQL(db), &directory{names: map[string]string{"user-ada": "Ada Lovelace"}})
	created, err := svc.Create(ctx, "user-ada", item.Input{Title: "Dark mode"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SetProperties(ctx, created.ID, "user-ada", propRaw(t, `{"component":"web"}`)); err != nil {
		t.Fatal(err)
	}
	if err := store.Steps(testDSN, -15); err != nil {
		t.Fatal(err)
	}
	if version, dirty := migrationVersion(ctx, t, db); version != 14 || dirty || propertyTable(ctx, t, db) != 0 {
		t.Fatalf("down %d dirty %v table %d", version, dirty, propertyTable(ctx, t, db))
	}
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	got, err := svc.Get(ctx, created.ID)
	if err != nil || got.Title != "Dark mode" || got.Properties == nil || len(got.Properties) != 0 {
		t.Fatalf("%v %+v", err, got)
	}
}

func TestMySQLPropertyMerge(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := migrated(ctx, t)
	svc := items.New(store.NewMySQL(db), &directory{names: map[string]string{"user-ada": "Ada Lovelace"}})
	created, err := svc.Create(ctx, "user-ada", item.Input{Title: "Dark mode"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SetProperties(ctx, created.ID, "user-ada", propRaw(t, `{"component":"web"}`)); err != nil {
		t.Fatal(err)
	}
	before := changeCount(ctx, t, db, created.ID, "item.changed")
	if _, err := svc.SetProperties(ctx, created.ID, "user-ada", propRaw(t, `{"fresh":"no","Bad-Key":1}`)); err == nil || changeCount(ctx, t, db, created.ID, "item.changed") != before {
		t.Fatal(err)
	}
	got, err := svc.Get(ctx, created.ID)
	if err != nil || len(got.Properties) != 1 || got.Properties["component"].Text != "web" || got.Properties["fresh"].Kind != "" {
		t.Fatalf("%v %+v", err, got.Properties)
	}
	capped, err := svc.Create(ctx, "user-ada", item.Input{Title: "Full"})
	if err != nil {
		t.Fatal(err)
	}
	body := map[string]any{}
	for i := 0; i < items.MaxProperties; i++ {
		body[fmt.Sprintf("k%02d", i)] = "v"
	}
	if _, err := svc.SetProperties(ctx, capped.ID, "user-ada", propObject(t, body)); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SetProperties(ctx, capped.ID, "user-ada", propRaw(t, `{"extra":"no"}`)); err == nil {
		t.Fatal("31st key stored")
	}
	got, err = svc.Get(ctx, capped.ID)
	if err != nil || len(got.Properties) != items.MaxProperties || propertyRows(ctx, t, db, capped.ID) != items.MaxProperties {
		t.Fatalf("%v %d rows %d", err, len(got.Properties), propertyRows(ctx, t, db, capped.ID))
	}
}

func TestMySQLPropertyKeyCase(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := migrated(ctx, t)
	svc := items.New(store.NewMySQL(db), &directory{names: map[string]string{"user-ada": "Ada Lovelace"}})
	created, err := svc.Create(ctx, "user-ada", item.Input{Title: "Dark mode"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := svc.SetProperties(ctx, created.ID, "user-ada", propRaw(t, `{"badKey":"camel","badkey":"lower"}`))
	if err != nil || got.Properties["badKey"].Text != "camel" || got.Properties["badkey"].Text != "lower" {
		t.Fatalf("%v %+v", err, got.Properties)
	}
	got, err = svc.Get(ctx, created.ID)
	if err != nil || got.Properties["badKey"].Text != "camel" || got.Properties["badkey"].Text != "lower" || propertyRows(ctx, t, db, created.ID) != 2 {
		t.Fatalf("%v %+v rows %d", err, got.Properties, propertyRows(ctx, t, db, created.ID))
	}
}

func TestMySQLPropertyListQueries(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := migrated(ctx, t)
	svc := items.New(store.NewMySQL(db), &directory{names: map[string]string{"user-ada": "Ada Lovelace"}})
	const n = 12
	for i := 0; i < n; i++ {
		created, err := svc.Create(ctx, "user-ada", item.Input{Title: fmt.Sprintf("item-%02d", i)})
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			continue
		}
		if _, err := svc.SetProperties(ctx, created.ID, "user-ada", propRaw(t, fmt.Sprintf(`{"n":%d}`, i))); err != nil {
			t.Fatal(err)
		}
	}
	before := questions(ctx, t, db)
	listed, err := svc.List(ctx, items.Filter{})
	got := questions(ctx, t, db) - before - 1
	if err != nil || got < 1 || got > 4 {
		t.Fatalf("%v queries %d", err, got)
	}
	if len(listed) < n {
		t.Fatalf("len %d", len(listed))
	}
	bare := 0
	for _, it := range listed {
		if it.Properties == nil {
			t.Fatalf("nil properties on %s", it.Title)
		}
		if it.Title == "item-00" {
			bare++
			if len(it.Properties) != 0 {
				t.Fatalf("empty item %+v", it.Properties)
			}
		}
	}
	if bare != 1 {
		t.Fatalf("bare %d", bare)
	}
}

func propRaw(t *testing.T, body string) map[string]json.RawMessage {
	t.Helper()
	var raw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(body), &raw); err != nil {
		t.Fatal(err)
	}
	return raw
}

func propObject(t *testing.T, v any) map[string]json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return propRaw(t, string(b))
}

func propertyTable(ctx context.Context, t *testing.T, db *sql.DB) int {
	t.Helper()
	return schemaCount(ctx, t, db, `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = DATABASE() AND table_name = 'board_item_properties'`)
}

func propertyRows(ctx context.Context, t *testing.T, db *sql.DB, id string) int {
	t.Helper()
	var n int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM board_item_properties WHERE item_id = ?`, id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func questions(ctx context.Context, t *testing.T, db *sql.DB) int {
	t.Helper()
	var name string
	var n int
	if err := db.QueryRowContext(ctx, `SHOW GLOBAL STATUS LIKE 'Questions'`).Scan(&name, &n); err != nil {
		t.Fatal(err)
	}
	return n
}
