package apikeys

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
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
