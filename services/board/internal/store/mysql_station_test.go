package store_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/pkg/item"                          // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/artifacts" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/changes"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/claims"    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/httpapi"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items"     // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/store"     // pragma: allowlist secret
)

func TestMySQLCreateAtStation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := migrated(ctx, t)
	const ada = "user-ada"
	s1 := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	s2 := "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	removed := "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
	users := &directory{names: map[string]string{ada: "Ada Lovelace"}}
	line := staticLine{ids: []string{s1, s2}}
	when := time.Now().UTC().Truncate(time.Microsecond)
	svc := items.New(store.NewMySQL(db), users)
	svc.SetStations(line)
	svc.SetClock(func() time.Time { return when })
	feed := changes.New(store.NewChangeFeed(db))

	created, err := svc.Create(ctx, ada, item.Input{Title: "T"}, &s1)
	if err != nil || created.StationID == nil || *created.StationID != s1 || created.Status != items.StatusInProgress {
		t.Fatalf("%v %+v", err, created)
	}
	if artifactCount(ctx, t, db, created.ID) != 0 || itemStation(ctx, t, db, created.ID) != s1 || itemStatus(ctx, t, db, created.ID) != items.StatusInProgress {
		t.Fatal("stored item")
	}
	got := feedAll(ctx, t, feed)
	if len(got) != 1 || !one(got, 0, changes.KindItemChanged, created.ID, s1, when) {
		t.Fatalf("feed %+v", got)
	}
	if _, err := svc.Create(ctx, ada, item.Input{Title: "No"}, &removed); err == nil || len(feedAll(ctx, t, feed)) != 1 || schemaCount(ctx, t, db, `SELECT COUNT(*) FROM board_items`) != 1 {
		t.Fatal(err)
	}

	placed, err := svc.Create(ctx, ada, item.Input{Title: "At two"}, &s2)
	if err != nil || placed.StationID == nil || *placed.StationID != s2 || placed.Status != items.StatusInProgress {
		t.Fatalf("%v %+v", err, placed)
	}
	got = feedAll(ctx, t, feed)
	if len(got) != 2 || !one(got, 0, changes.KindItemChanged, created.ID, s1, when) || !one(got, 1, changes.KindItemChanged, placed.ID, s2, when) || got[0].Seq >= got[1].Seq {
		t.Fatalf("order %+v", got)
	}
	arts := artifacts.New(store.NewArtifacts(db), users)
	arts.SetDocs(&stubDocs{})
	arts.SetStations(line)
	h := httpapi.Router(httpapi.New(svc, nil, arts, nil, nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil))).WithClaims(claims.New(store.NewClaims(db), users, line)))
	status, raw := postBoard(ctx, t, h, "/v1/work/"+placed.ID+"/claim", `{"role":"builder","userId":"`+ada+`"}`)
	if status != http.StatusOK || !strings.Contains(raw, `"role":"builder"`) || !strings.Contains(raw, `"by":"Ada Lovelace"`) {
		t.Fatalf("claim %d %s", status, raw)
	}
	status, raw = postBoard(ctx, t, h, "/v1/items/"+placed.ID+"/artifacts", `{"userId":"`+ada+`","content":"version one"}`)
	if status != http.StatusCreated || !strings.Contains(raw, `"version":1`) || !strings.Contains(raw, `"stationId":"`+s2+`"`) || !strings.Contains(raw, `"content":"version one"`) {
		t.Fatalf("submit %d %s", status, raw)
	}
}

func postBoard(ctx context.Context, t *testing.T, h http.Handler, url, body string) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, url, strings.NewReader(body))
	h.ServeHTTP(rec, req.WithContext(ctx))
	return rec.Code, rec.Body.String()
}
