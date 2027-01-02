package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/source/iofs"

	"github.com/Izmno/assemble/services/accounts/internal/apikeys"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/accounts/internal/identity" // pragma: allowlist secret
)

func TestMySQLApiKeysSoftDeleteAndScope(t *testing.T) {
	db := reset(t)
	ctx := context.Background()
	ada := loginUser(t, db, "ada")
	grace := loginUser(t, db, "grace")
	svc := apikeys.New(NewMySQL(db))
	start := time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC)
	var step int
	svc.SetClock(func() time.Time {
		step++
		return start.Add(time.Duration(step) * time.Second)
	})

	first, err := svc.Create(ctx, ada, "  ci  ")
	if err != nil {
		t.Fatal(err)
	}
	second, err := svc.Create(ctx, ada, "local")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(ctx, grace, "grace"); err != nil {
		t.Fatal(err)
	}

	var hash, name, prefix string
	if err := db.QueryRowContext(ctx, `SELECT key_hash, name, prefix FROM accounts_api_keys WHERE id = ?`, first.ID).Scan(&hash, &name, &prefix); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(first.Secret))
	if name != "ci" || prefix != first.Secret[:8] || hash != hex.EncodeToString(sum[:]) || hash == first.Secret {
		t.Fatal("secret stored or hash mismatch")
	}

	listed, err := svc.List(ctx, ada)
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 2 || listed[0].ID != second.ID || listed[1].ID != first.ID {
		t.Fatalf("order %+v", listed)
	}
	if err := svc.Delete(ctx, grace, first.ID); !errors.Is(err, apikeys.ErrNotFound) {
		t.Fatalf("other user %v", err)
	}
	if err := svc.Delete(ctx, ada, first.ID); err != nil {
		t.Fatal(err)
	}
	var deleted sql.NullTime
	if err := db.QueryRowContext(ctx, `SELECT deleted_at FROM accounts_api_keys WHERE id = ?`, first.ID).Scan(&deleted); err != nil {
		t.Fatal(err)
	}
	if !deleted.Valid {
		t.Fatal("soft-delete removed the row or left deleted_at null")
	}
	if err := svc.Delete(ctx, ada, first.ID); !errors.Is(err, apikeys.ErrNotFound) {
		t.Fatalf("second delete %v", err)
	}
	listed, err = svc.List(ctx, ada)
	if err != nil || len(listed) != 1 || listed[0].ID != second.ID {
		t.Fatalf("after delete %+v %v", listed, err)
	}
	graceList, err := svc.List(ctx, grace)
	if err != nil || len(graceList) != 1 || graceList[0].UserID != grace {
		t.Fatalf("grace %+v %v", graceList, err)
	}
}

func TestMySQLApiKeyCreatesAreSerialized(t *testing.T) {
	db := reset(t)
	ctx := context.Background()
	userID := loginUser(t, db, "ada")
	svc := apikeys.New(NewMySQL(db))
	now := time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC)
	svc.SetClock(func() time.Time { return now })

	expiredSum := sha256.Sum256([]byte("expired"))
	deletedSum := sha256.Sum256([]byte("deleted"))
	expiredHash := hex.EncodeToString(expiredSum[:])
	deletedHash := hex.EncodeToString(deletedSum[:])
	if _, err := db.ExecContext(ctx, `
		INSERT INTO accounts_api_keys (id, user_id, name, prefix, key_hash, created_at, expires_at)
		VALUES ('11111111-1111-4111-8111-111111111111', ?, 'old', 'asm_old1', ?, ?, ?)`,
		userID, expiredHash, now.Add(-time.Hour), now); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO accounts_api_keys (id, user_id, name, prefix, key_hash, created_at, expires_at, deleted_at)
		VALUES ('22222222-2222-4222-8222-222222222222', ?, 'gone', 'asm_gone', ?, ?, ?, ?)`,
		userID, deletedHash, now, now.Add(apikeys.Lifetime), now); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 8; i++ {
		if _, err := svc.Create(ctx, userID, "k"+string(rune('a'+i))); err != nil {
			t.Fatalf("seed %d: %v", i, err)
		}
	}

	var wg sync.WaitGroup
	var mu sync.Mutex
	var okN, limitN int
	var other []error
	start := make(chan struct{})
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			_, err := svc.Create(ctx, userID, "more"+string(rune('a'+i)))
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				okN++
			case errors.Is(err, apikeys.ErrLimitReached):
				limitN++
			default:
				other = append(other, err)
			}
		}(i)
	}
	close(start)
	wg.Wait()
	if okN != 2 || limitN != 4 || len(other) != 0 {
		t.Fatalf("ok %d limit %d other %v", okN, limitN, other)
	}
	listed, err := svc.List(ctx, userID)
	if err != nil {
		t.Fatal(err)
	}
	// 8 active seeds, 2 that won the race, and the expired key. The deleted key stays out.
	if len(listed) != 11 {
		t.Fatalf("listed %d", len(listed))
	}
}

func TestMySQLApiKeyVerifyRefusesAndThrottles(t *testing.T) {
	db := reset(t)
	ctx := context.Background()
	userID := loginUser(t, db, "ada")
	svc := apikeys.New(NewMySQL(db))
	base := time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC)
	current := base
	svc.SetClock(func() time.Time { return current })

	deleted, err := svc.Create(ctx, userID, "deleted")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Delete(ctx, userID, deleted.ID); err != nil {
		t.Fatal(err)
	}
	current = base.Add(-apikeys.Lifetime)
	expired, err := svc.Create(ctx, userID, "expired")
	if err != nil {
		t.Fatal(err)
	}
	current = base
	beforeDeleted := apiKeyTimes(t, db, deleted.ID)
	beforeExpired := apiKeyTimes(t, db, expired.ID)
	var before int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM accounts_api_keys`).Scan(&before); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Verify(ctx, deleted.Secret); !errors.Is(err, apikeys.ErrUnauthenticated) {
		t.Fatalf("deleted %v", err)
	}
	if _, err := svc.Verify(ctx, expired.Secret); !errors.Is(err, apikeys.ErrUnauthenticated) {
		t.Fatalf("expired %v", err)
	}
	if got := apiKeyTimes(t, db, deleted.ID); !sameKeyTimes(got, beforeDeleted) || !got.deleted.Valid || got.last.Valid {
		t.Fatalf("deleted row changed %+v", got)
	}
	if got := apiKeyTimes(t, db, expired.ID); !sameKeyTimes(got, beforeExpired) || got.deleted.Valid || got.last.Valid || !sameInstant(got.expires, base) {
		t.Fatalf("expired row changed %+v", got)
	}
	var after int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM accounts_api_keys`).Scan(&after); err != nil || after != before {
		t.Fatalf("rows %d -> %d %v", before, after, err)
	}

	cases := []struct {
		name string
		age  time.Duration
		null bool
		move bool
	}{
		{"null", 0, true, true},
		{"+30s", 30 * time.Second, false, false},
		{"+60s", time.Minute, false, true},
		{"+61s", time.Minute + time.Second, false, true},
	}
	for _, tc := range cases {
		created, err := svc.Create(ctx, userID, tc.name)
		if err != nil {
			t.Fatal(err)
		}
		if !tc.null {
			if _, err := db.ExecContext(ctx, `UPDATE accounts_api_keys SET last_used_at = ? WHERE id = ?`, base.Add(-tc.age), created.ID); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := svc.Verify(ctx, created.Secret); err != nil {
			t.Fatalf("%s %v", tc.name, err)
		}
		got := apiKeyTimes(t, db, created.ID)
		want := base
		if !tc.move {
			want = base.Add(-tc.age)
		}
		if !got.last.Valid || !sameInstant(got.last.Time, want) {
			t.Fatalf("%s last %v", tc.name, got.last.Time)
		}
	}
}

type keyTimes struct {
	deleted sql.NullTime
	expires time.Time
	last    sql.NullTime
}

func apiKeyTimes(t *testing.T, db *sql.DB, id string) keyTimes {
	t.Helper()
	var got keyTimes
	if err := db.QueryRow(`SELECT deleted_at, expires_at, last_used_at FROM accounts_api_keys WHERE id = ?`, id).Scan(&got.deleted, &got.expires, &got.last); err != nil {
		t.Fatal(err)
	}
	return got
}

func sameInstant(a, b time.Time) bool {
	return a.UTC().Truncate(time.Microsecond).Equal(b.UTC().Truncate(time.Microsecond))
}

func sameKeyTimes(a, b keyTimes) bool {
	return a.deleted.Valid == b.deleted.Valid &&
		(!a.deleted.Valid || sameInstant(a.deleted.Time, b.deleted.Time)) &&
		sameInstant(a.expires, b.expires) &&
		a.last.Valid == b.last.Valid &&
		(!a.last.Valid || sameInstant(a.last.Time, b.last.Time))
}

func TestMigrateApiKeysKeepsUsersAndSessions(t *testing.T) {
	db := empty(t)
	migrateTo(t, 3)
	ctx := context.Background()
	start := time.Now().UTC().Truncate(time.Second)
	now := start.Add(-time.Hour)
	expires := start.Add(24 * time.Hour)
	users := []string{
		"11111111-1111-4111-8111-111111111111",
		"22222222-2222-4222-8222-222222222222",
		"33333333-3333-4333-8333-333333333333",
	}
	for _, id := range users {
		if _, err := db.ExecContext(ctx, `
			INSERT INTO accounts_users (id, issuer, subject, email, display_name, created_at, updated_at, last_login_at)
			VALUES (?, 'https://idp.example.com', ?, ?, ?, ?, ?, ?)`,
			id, id, id+"@example.com", id, now, now, now); err != nil {
			t.Fatal(err)
		}
	}
	sessions := []string{
		"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
		"bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb",
	}
	for _, id := range sessions {
		if _, err := db.ExecContext(ctx, `
			INSERT INTO accounts_sessions (id, user_id, expires_at, created_at)
			VALUES (?, ?, ?, ?)`,
			id, users[0], expires, now); err != nil {
			t.Fatal(err)
		}
	}

	if err := Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	if v := version(t, db, migrationsTable); v != 4 {
		t.Fatalf("version %d", v)
	}
	var n int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM accounts_users`).Scan(&n); err != nil || n != 3 {
		t.Fatalf("users %d %v", n, err)
	}
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM accounts_sessions`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("sessions %d %v", n, err)
	}
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM accounts_api_keys`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("keys %d %v", n, err)
	}
	user, sess, err := identity.New(NewMySQL(db), time.Hour).Authenticate(ctx, sessions[0])
	if err != nil {
		t.Fatal(err)
	}
	if user.ID != users[0] || sess.UserID != users[0] {
		t.Fatalf("user %+v session %+v", user, sess)
	}
	if _, err := apikeys.New(NewMySQL(db)).Create(ctx, users[0], "after upgrade"); err != nil {
		t.Fatal(err)
	}
}

func loginUser(t *testing.T, db *sql.DB, subject string) string {
	t.Helper()
	user, _, err := identity.New(NewMySQL(db), time.Hour).Login(context.Background(), identity.Identity{
		Issuer:      "https://idp.example.com",
		Subject:     subject,
		Email:       subject + "@example.com",
		DisplayName: subject,
	})
	if err != nil {
		t.Fatal(err)
	}
	return user.ID
}

func migrateTo(t *testing.T, version uint) {
	t.Helper()
	src, err := iofs.New(migrations, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	m, err := migrate.NewWithSourceInstance("iofs", src, "mysql://"+multiStatementDSN(t)+"&x-migrations-table="+migrationsTable)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = m.Close() }()
	if err := m.Migrate(version); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		t.Fatal(err)
	}
}
