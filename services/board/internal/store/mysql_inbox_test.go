package store_test

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Izmno/assemble/pkg/item"                          // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/artifacts" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/claims"    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/httpapi"   // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/items"     // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/messages"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/review"    // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board/internal/store"     // pragma: allowlist secret
)

func TestMySQLInboxTake(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db := migrated(ctx, t)
	const (
		ada     = "user-ada"
		grace   = "user-grace"
		adaID   = "11111111-1111-4111-8111-111111111111"
		graceID = "22222222-2222-4222-8222-222222222222"
		s1      = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
		s2      = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	)
	users := &directory{names: map[string]string{ada: "Ada", grace: "Grace", adaID: "Ada", graceID: "Grace"}}
	line := staticLine{ids: []string{s1, s2}}
	arts := artifacts.New(store.NewArtifacts(db), users)
	arts.SetDocs(&stubDocs{})
	arts.SetStations(line)
	msgs := messages.New(store.NewMessages(db), users)
	created, err := items.New(store.NewMySQL(db), users).Create(ctx, ada, item.Input{Title: "Draft"})
	if err != nil {
		t.Fatal(err)
	}
	question, err := msgs.Create(ctx, created.ID, messages.Input{Kind: messages.KindQuestion, Role: messages.RoleHuman, CreatedBy: adaID, Body: "Why?"})
	if err != nil {
		t.Fatal(err)
	}
	answer, err := msgs.Create(ctx, created.ID, messages.Input{Kind: messages.KindAnswer, Role: messages.RoleBuilder, CreatedBy: graceID, Body: "Because", ReplyTo: &question.ID})
	if err != nil {
		t.Fatal(err)
	}
	jobs := claims.New(store.NewClaims(db), users, line)
	if _, err := jobs.Claim(ctx, created.ID, claims.RoleBuilder, grace, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := arts.Create(ctx, created.ID, artifacts.Input{UserID: ada, Content: "draft"}); !errors.Is(err, artifacts.ErrAlreadyClaimed) || artifactCount(ctx, t, db, created.ID) != 0 || itemStation(ctx, t, db, created.ID) != "" {
		t.Fatal(err)
	}
	if err := jobs.Release(ctx, created.ID, grace); err != nil {
		t.Fatal(err)
	}
	beforeItems := changeCount(ctx, t, db, created.ID, "item.changed")
	beforeMessages := changeCount(ctx, t, db, created.ID, "message.created")
	got, err := arts.Create(ctx, created.ID, artifacts.Input{UserID: ada, Content: "draft"})
	if err != nil || got.Version != 1 || got.StationID != s1 || got.Content != "draft" {
		t.Fatalf("%v %+v", err, got)
	}
	if itemStation(ctx, t, db, created.ID) != s1 || itemStatus(ctx, t, db, created.ID) != "awaiting_review" {
		t.Fatalf("place %s %s", itemStation(ctx, t, db, created.ID), itemStatus(ctx, t, db, created.ID))
	}
	if changeCount(ctx, t, db, created.ID, "item.changed") != beforeItems+1 || changeCount(ctx, t, db, created.ID, "message.created") != beforeMessages {
		t.Fatal("change feed")
	}
	station := s1
	listed, err := msgs.List(ctx, created.ID, &station)
	if err != nil || len(listed) != 2 || listed[0].ID != question.ID || listed[1].ID != answer.ID || listed[1].ReplyTo == nil || *listed[1].ReplyTo != question.ID || listed[0].CreatedBy != adaID || listed[1].Role != messages.RoleBuilder {
		t.Fatalf("%v %+v", err, listed)
	}
	open, err := items.New(store.NewMySQL(db), users).Create(ctx, ada, item.Input{Title: "Question"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := msgs.Create(ctx, open.ID, messages.Input{Kind: messages.KindQuestion, Role: messages.RoleHuman, CreatedBy: adaID, Body: "Still?"}); err != nil {
		t.Fatal(err)
	}
	if _, err := arts.Create(ctx, open.ID, artifacts.Input{UserID: ada, Content: "draft"}); err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := httpapi.Router(httpapi.New(nil, nil, nil, review.New(store.NewReviews(db), users, line), nil, nil, log))
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/items/"+open.ID+"/review", strings.NewReader(`{"userId":"`+ada+`","decision":"approve"}`))
	h.ServeHTTP(rec, req.WithContext(ctx))
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"open_questions"`) {
		t.Fatalf("approve %d %s", rec.Code, rec.Body.String())
	}

	lost, err := items.New(store.NewMySQL(db), users).Create(ctx, ada, item.Input{Title: "Lost"})
	if err != nil {
		t.Fatal(err)
	}
	kept, err := msgs.Create(ctx, lost.ID, messages.Input{Kind: messages.KindQuestion, Role: messages.RoleHuman, CreatedBy: adaID, Body: "Keep me"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM board_change_log`); err != nil {
		t.Fatal(err)
	}
	h = httpapi.Router(httpapi.New(nil, nil, arts, nil, nil, nil, log))
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/v1/items/"+lost.ID+"/artifacts", strings.NewReader(`{"userId":"`+ada+`","content":"draft"}`))
	h.ServeHTTP(rec, req.WithContext(ctx))
	if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), `"internal"`) || strings.Contains(rec.Body.String(), "Keep me") {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if itemStation(ctx, t, db, lost.ID) != "" || itemStatus(ctx, t, db, lost.ID) != "in_progress" || artifactCount(ctx, t, db, lost.ID) != 0 || messageStation(ctx, t, db, kept.ID) != "" {
		t.Fatal("rolled back item")
	}
}

func artifactCount(ctx context.Context, t *testing.T, db *sql.DB, id string) int {
	t.Helper()
	var n int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM board_artifacts WHERE item_id = ?`, id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func changeCount(ctx context.Context, t *testing.T, db *sql.DB, id, kind string) int {
	t.Helper()
	var n int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM board_changes WHERE item_id = ? AND kind = ?`, id, kind).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func itemStation(ctx context.Context, t *testing.T, db *sql.DB, id string) string {
	t.Helper()
	var sid sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT station_id FROM board_items WHERE id = ?`, id).Scan(&sid); err != nil {
		t.Fatal(err)
	}
	return sid.String
}

func itemStatus(ctx context.Context, t *testing.T, db *sql.DB, id string) string {
	t.Helper()
	var status string
	if err := db.QueryRowContext(ctx, `SELECT status FROM board_items WHERE id = ?`, id).Scan(&status); err != nil {
		t.Fatal(err)
	}
	return status
}

func messageStation(ctx context.Context, t *testing.T, db *sql.DB, id string) string {
	t.Helper()
	var sid sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT station_id FROM board_messages WHERE id = ?`, id).Scan(&sid); err != nil {
		t.Fatal(err)
	}
	return sid.String
}
