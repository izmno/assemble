package store_test

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/Izmno/assemble/pkg/item"                      // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/store" // pragma: allowlist secret
)

func TestMySQLReadItemByNumber(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := emptyDB(ctx, t)
	if err := store.Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	svc := items.New(store.NewMySQL(db), &directory{names: map[string]string{"user-ada": "Ada Lovelace"}})
	created, err := svc.Create(ctx, "user-ada", item.Input{Title: "Readable"})
	var seq int64
	if err2 := db.QueryRowContext(ctx, `SELECT seq FROM board_items WHERE id = ?`, created.ID).Scan(&seq); err != nil || err2 != nil || seq != created.Number || created.Number < 1 {
		t.Fatalf("%v %v seq %d %+v", err, err2, seq, created)
	}
	got, err := svc.Read(ctx, strconv.FormatInt(created.Number, 10))
	if err != nil || got.ID != created.ID || got.Number != created.Number || got.Title != "Readable" {
		t.Fatalf("%v %+v", err, got)
	}
}
