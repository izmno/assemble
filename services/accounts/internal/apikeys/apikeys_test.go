package apikeys

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestSecretFormatExpiryAndStorage(t *testing.T) {
	mem := NewMemory()
	mem.AddUser("ada")
	svc := New(mem)
	now := time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)
	var step int
	svc.SetClock(func() time.Time {
		step++
		return now.Add(time.Duration(step) * time.Second)
	})

	first, err := svc.Create(context.Background(), "ada", "  build  ")
	if err != nil {
		t.Fatal(err)
	}
	second, err := svc.Create(context.Background(), "ada", "local")
	if err != nil {
		t.Fatal(err)
	}
	if first.Secret == second.Secret {
		t.Fatal("duplicate secret")
	}
	form := regexp.MustCompile(`^asm_[A-Za-z0-9_-]{43}$`)
	for _, created := range []Created{first, second} {
		if !form.MatchString(created.Secret) || len(created.Secret) != 47 {
			t.Fatalf("secret format")
		}
		if created.Prefix != created.Secret[:8] || len(created.Prefix) != 8 {
			t.Fatalf("prefix")
		}
		if created.LastUsedAt != nil {
			t.Fatal("last used")
		}
		if !created.ExpiresAt.Equal(created.CreatedAt.Add(Lifetime)) {
			t.Fatalf("expiry %s %s", created.CreatedAt, created.ExpiresAt)
		}
	}
	if first.Name != "build" || !first.CreatedAt.Equal(now.Add(time.Second)) {
		t.Fatalf("stored %+v", first.Key)
	}
	if !second.CreatedAt.Equal(now.Add(2 * time.Second)) {
		t.Fatalf("second created %s", second.CreatedAt)
	}

	seen := map[string]string{}
	for _, row := range mem.rows {
		if row.hash == first.Secret || row.hash == second.Secret || strings.Contains(row.hash, first.Secret) {
			t.Fatal("secret stored")
		}
		if row.key.Name == first.Secret || row.key.Prefix == first.Secret {
			t.Fatal("secret stored in the row")
		}
		seen[row.hash] = row.key.ID
	}
	for _, created := range []Created{first, second} {
		sum := sha256.Sum256([]byte(created.Secret))
		if seen[hex.EncodeToString(sum[:])] != created.ID {
			t.Fatal("hash is not the secret's sha-256")
		}
	}

	listed, err := svc.List(context.Background(), "ada")
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 2 || listed[0].ID != second.ID || listed[1].ID != first.ID {
		t.Fatalf("order %+v", listed)
	}
	for _, key := range listed {
		if key.Name == first.Secret || key.Prefix == first.Secret || key.ID == first.Secret {
			t.Fatal("list returned the secret")
		}
	}
}

func TestNameValidation(t *testing.T) {
	mem := NewMemory()
	mem.AddUser("ada")
	svc := New(mem)
	long := strings.Repeat("ü", maxName)
	created, err := svc.Create(context.Background(), "ada", "  "+long+"  ")
	if err != nil {
		t.Fatal(err)
	}
	if created.Name != long {
		t.Fatalf("name %q", created.Name)
	}
	for _, name := range []string{"", "   ", "\n\t", strings.Repeat("a", maxName+1), strings.Repeat("ü", maxName+1)} {
		if _, err := svc.Create(context.Background(), "ada", name); !errors.Is(err, ErrInvalid) {
			t.Fatalf("name %q err %v", name, err)
		}
	}
	if _, err := svc.Create(context.Background(), "missing", "  "); !errors.Is(err, ErrInvalid) {
		t.Fatalf("blank unknown user %v", err)
	}
}

func TestLimitIgnoresDeletedAndExpired(t *testing.T) {
	mem := NewMemory()
	mem.AddUser("ada")
	mem.AddUser("grace")
	svc := New(mem)
	now := time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)
	svc.SetClock(func() time.Time { return now })

	expired, err := svc.Create(context.Background(), "ada", "expired")
	if err != nil {
		t.Fatal(err)
	}
	deleted, err := svc.Create(context.Background(), "ada", "deleted")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Delete(context.Background(), "ada", deleted.ID); err != nil {
		t.Fatal(err)
	}
	// expires_at > now, so a key is no longer active at the exact expiry instant.
	svc.SetClock(func() time.Time { return now.Add(Lifetime) })
	for i := 0; i < MaxActive; i++ {
		if _, err := svc.Create(context.Background(), "ada", fmt.Sprintf("k%d", i)); err != nil {
			t.Fatalf("key %d: %v", i, err)
		}
	}
	if _, err := svc.Create(context.Background(), "ada", "over"); !errors.Is(err, ErrLimitReached) {
		t.Fatalf("limit %v", err)
	}
	listed, err := svc.List(context.Background(), "ada")
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != MaxActive+1 {
		t.Fatalf("listed %d", len(listed))
	}
	var sawExpired bool
	for _, key := range listed {
		if key.ID == expired.ID {
			sawExpired = true
		}
		if key.ID == deleted.ID {
			t.Fatal("deleted key listed")
		}
	}
	if !sawExpired {
		t.Fatal("expired key omitted")
	}
	if err := svc.Delete(context.Background(), "ada", listed[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(context.Background(), "ada", "again"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(context.Background(), "ada", "over"); !errors.Is(err, ErrLimitReached) {
		t.Fatalf("limit after refill %v", err)
	}
	if _, err := svc.Create(context.Background(), "grace", "other"); err != nil {
		t.Fatal(err)
	}
}

func TestDeleteIsScopedToTheUser(t *testing.T) {
	mem := NewMemory()
	mem.AddUser("ada")
	mem.AddUser("grace")
	svc := New(mem)
	key, err := svc.Create(context.Background(), "ada", "mine")
	if err != nil {
		t.Fatal(err)
	}
	for _, userID := range []string{"grace", "missing", "ada"} {
		id := key.ID
		if userID == "ada" {
			id = "missing"
		}
		if err := svc.Delete(context.Background(), userID, id); !errors.Is(err, ErrNotFound) {
			t.Fatalf("delete %s %v", userID, err)
		}
	}
	listed, err := svc.List(context.Background(), "ada")
	if err != nil || len(listed) != 1 || listed[0].ID != key.ID {
		t.Fatalf("still there %+v %v", listed, err)
	}
	if err := svc.Delete(context.Background(), "ada", key.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.Delete(context.Background(), "ada", key.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete %v", err)
	}
	listed, err = svc.List(context.Background(), "ada")
	if err != nil || len(listed) != 0 {
		t.Fatalf("after delete %+v %v", listed, err)
	}
	if _, err := svc.List(context.Background(), "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("list missing %v", err)
	}
	if _, err := svc.Create(context.Background(), "missing", "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("create missing %v", err)
	}
	empty, err := svc.List(context.Background(), "grace")
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty %+v %v", empty, err)
	}
}

func TestVerify(t *testing.T) {
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	mem := NewMemory()
	mem.AddUser("ada")
	store := &calls{Store: mem}
	svc := New(store)
	now := time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)
	current := now
	svc.SetClock(func() time.Time { return current })

	active := mustKey(t, svc, "ada", "active")
	deleted := mustKey(t, svc, "ada", "deleted")
	if err := svc.Delete(context.Background(), "ada", deleted.ID); err != nil {
		t.Fatal(err)
	}
	current = now.Add(-Lifetime)
	expired := mustKey(t, svc, "ada", "expired")
	current = now
	unknown := active.Secret[:len(active.Secret)-1] + flip(active.Secret[len(active.Secret)-1])

	cases := []struct {
		name   string
		secret string
		err    error
		find   bool
	}{
		{"empty", "", ErrInvalid, false},
		{"blank", "  \t", ErrInvalid, false},
		{"short", "nope", ErrUnauthenticated, false},
		{"padded", " " + active.Secret, ErrUnauthenticated, false},
		{"unknown", unknown, ErrUnauthenticated, true},
		{"deleted", deleted.Secret, ErrUnauthenticated, true},
		{"expired", expired.Secret, ErrUnauthenticated, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			before := store.finds
			if _, err := svc.Verify(context.Background(), tc.secret); !errors.Is(err, tc.err) {
				t.Fatalf("%s: %v", tc.name, err)
			}
			if tc.find && store.finds != before+1 {
				t.Fatalf("%s finds %d", tc.name, store.finds-before)
			}
			if !tc.find && store.finds != before {
				t.Fatalf("%s called the store", tc.name)
			}
		})
	}
	if store.touches != 0 {
		t.Fatal("refusal recorded use")
	}
	got, err := svc.Verify(context.Background(), active.Secret)
	if err != nil || got.ID != active.ID || got.UserID != "ada" {
		t.Fatalf("verify %+v %v", got, err)
	}
	if store.touches != 1 || usedAt(mem, active.ID) == nil || !usedAt(mem, active.ID).Equal(now) {
		t.Fatal("first use was not recorded")
	}
	for _, secret := range []string{active.Secret, deleted.Secret, expired.Secret, unknown} {
		if strings.Contains(logs.String(), secret) {
			t.Fatal("secret logged")
		}
	}
}

func TestVerifyThrottlesLastUsed(t *testing.T) {
	base := time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)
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
		t.Run(tc.name, func(t *testing.T) {
			mem := NewMemory()
			mem.AddUser("ada")
			svc := New(mem)
			svc.SetClock(func() time.Time { return base })
			created := mustKey(t, svc, "ada", "ci")
			if !tc.null {
				used := base.Add(-tc.age)
				mem.rows[0].key.LastUsedAt = &used
			}
			if _, err := svc.Verify(context.Background(), created.Secret); err != nil {
				t.Fatal(err)
			}
			got := mem.rows[0].key.LastUsedAt
			want := base
			if !tc.move {
				want = base.Add(-tc.age)
			}
			if got == nil || !got.Equal(want) {
				t.Fatalf("last %v", got)
			}
		})
	}
}

func TestVerifyTouchFailureStillReturnsTheKey(t *testing.T) {
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	mem := NewMemory()
	mem.AddUser("ada")
	svc := New(touchFail{Store: mem})
	created := mustKey(t, svc, "ada", "active")
	got, err := svc.Verify(context.Background(), created.Secret)
	if err != nil || got.ID != created.ID || got.UserID != "ada" {
		t.Fatalf("verify %+v %v", got, err)
	}
	if usedAt(mem, created.ID) != nil {
		t.Fatal("failed touch wrote last use")
	}
	text := logs.String()
	if !strings.Contains(text, created.ID) || !strings.Contains(text, "touch failed") || strings.Contains(text, created.Secret) {
		t.Fatal("touch warning missing the key id or contains the secret")
	}
}

func TestVerifyRejectsHashMismatch(t *testing.T) {
	mem := NewMemory()
	mem.AddUser("ada")
	svc := New(badHash{Store: mem})
	created := mustKey(t, svc, "ada", "active")
	if _, err := svc.Verify(context.Background(), created.Secret); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("mismatch %v", err)
	}
	if usedAt(mem, created.ID) != nil {
		t.Fatal("mismatch recorded use")
	}
}

func mustKey(t *testing.T, svc *Service, userID, name string) Created {
	t.Helper()
	created, err := svc.Create(context.Background(), userID, name)
	if err != nil {
		t.Fatal(err)
	}
	return created
}

func usedAt(m *Memory, id string) *time.Time {
	for _, row := range m.rows {
		if row.key.ID == id {
			return row.key.LastUsedAt
		}
	}
	return nil
}

func flip(b byte) string {
	if b == 'a' {
		return "b"
	}
	return "a"
}

type calls struct {
	Store
	finds   int
	touches int
}

func (c *calls) FindActive(ctx context.Context, hash string, now time.Time) (Key, string, error) {
	c.finds++
	return c.Store.FindActive(ctx, hash, now)
}

func (c *calls) Touch(ctx context.Context, id string, at, notAfter time.Time) error {
	c.touches++
	return c.Store.Touch(ctx, id, at, notAfter)
}

type touchFail struct{ Store }

func (touchFail) Touch(context.Context, string, time.Time, time.Time) error {
	return errors.New("touch failed")
}

type badHash struct{ Store }

func (b badHash) FindActive(ctx context.Context, hash string, now time.Time) (Key, string, error) {
	key, stored, err := b.Store.FindActive(ctx, hash, now)
	if err != nil {
		return Key{}, "", err
	}
	repl := byte('a')
	if stored[len(stored)-1] == 'a' {
		repl = 'b'
	}
	return key, stored[:len(stored)-1] + string(repl), nil
}
