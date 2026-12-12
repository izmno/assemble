package identity

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestLoginInsertsUserAndSession(t *testing.T) {
	store := newMem()
	svc := New(store, time.Hour)
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	svc.now = func() time.Time { return now }

	avatar := "https://example.com/ada.png"
	u, sess, err := svc.Login(context.Background(), Identity{
		Issuer:      "https://idp.example",
		Subject:     "ada",
		Email:       "ada@example.com",
		DisplayName: "Ada Lovelace",
		AvatarURL:   &avatar,
	})
	if err != nil {
		t.Fatal(err)
	}
	if u.ID == "" || sess.UserID != u.ID {
		t.Fatalf("user %+v session %+v", u, sess)
	}
	if u.DisplayName != "Ada Lovelace" || u.Email != "ada@example.com" {
		t.Fatalf("user %+v", u)
	}
	if u.AvatarURL == nil || *u.AvatarURL != avatar {
		t.Fatalf("avatar %+v", u.AvatarURL)
	}
	if !sess.ExpiresAt.Equal(now.Add(time.Hour)) {
		t.Fatalf("expiry %s", sess.ExpiresAt)
	}
	got, _, err := svc.Authenticate(context.Background(), sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != u.ID {
		t.Fatalf("authenticated %+v", got)
	}
}

func TestLoginKeepsDisplayNameAndRefreshesEmail(t *testing.T) {
	store := newMem()
	svc := New(store, time.Hour)
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	svc.now = func() time.Time { return now }

	first, firstSess, err := svc.Login(context.Background(), Identity{
		Issuer: "https://idp", Subject: "ada", Email: "ada@example.com", DisplayName: "Ada",
	})
	if err != nil {
		t.Fatal(err)
	}
	renamed, err := svc.UpdateDisplayName(context.Background(), first.ID, "  Ada King  ")
	if err != nil {
		t.Fatal(err)
	}
	if renamed.DisplayName != "Ada King" {
		t.Fatalf("name %q", renamed.DisplayName)
	}

	later := now.Add(time.Minute)
	svc.now = func() time.Time { return later }
	picture := "https://example.com/new.png"
	second, secondSess, err := svc.Login(context.Background(), Identity{
		Issuer: "https://idp", Subject: "ada", Email: "king@example.com", DisplayName: "From IdP", AvatarURL: &picture,
	})
	if err != nil {
		t.Fatal(err)
	}
	if second.ID != first.ID {
		t.Fatalf("id changed %s -> %s", first.ID, second.ID)
	}
	if second.DisplayName != "Ada King" {
		t.Fatalf("display name overwritten: %q", second.DisplayName)
	}
	if second.Email != "king@example.com" || second.AvatarURL == nil || *second.AvatarURL != picture {
		t.Fatalf("login fields %+v", second)
	}
	if !second.LastLoginAt.Equal(later) {
		t.Fatalf("last login %s", second.LastLoginAt)
	}
	if secondSess.ID == firstSess.ID {
		t.Fatal("expected a new session")
	}
}

func TestLoginFallsBackToEmailLocalPart(t *testing.T) {
	svc := New(newMem(), time.Hour)
	u, _, err := svc.Login(context.Background(), Identity{
		Issuer: "https://idp", Subject: "ada", Email: "ada@example.com",
	})
	if err != nil {
		t.Fatal(err)
	}
	if u.DisplayName != "ada" {
		t.Fatalf("name %q", u.DisplayName)
	}
}

func TestLoginRetriesOnConflict(t *testing.T) {
	store := newMem()
	store.conflictOnce = true
	svc := New(store, time.Hour)
	u, sess, err := svc.Login(context.Background(), Identity{
		Issuer: "https://idp", Subject: "ada", Email: "ada@example.com", DisplayName: "Ada",
	})
	if err != nil {
		t.Fatal(err)
	}
	if u.Email != "ada@example.com" || sess.UserID != u.ID {
		t.Fatalf("user %+v session %+v", u, sess)
	}
	if store.inserts != 1 {
		t.Fatalf("inserts %d", store.inserts)
	}
}

func TestExpiredSessionIsUnauthenticated(t *testing.T) {
	store := newMem()
	svc := New(store, time.Hour)
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	svc.now = func() time.Time { return now }
	_, sess, err := svc.Login(context.Background(), Identity{
		Issuer: "https://idp", Subject: "ada", Email: "ada@example.com", DisplayName: "Ada",
	})
	if err != nil {
		t.Fatal(err)
	}
	svc.now = func() time.Time { return now.Add(time.Hour) }
	_, _, err = svc.Authenticate(context.Background(), sess.ID)
	if !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("err %v", err)
	}
	if _, err := store.FindSession(context.Background(), sess.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("expired session should be deleted")
	}
}

func TestUpdateDisplayNameRejectsBlank(t *testing.T) {
	svc := New(newMem(), time.Hour)
	u, _, err := svc.Login(context.Background(), Identity{
		Issuer: "https://idp", Subject: "ada", Email: "ada@example.com", DisplayName: "Ada",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.UpdateDisplayName(context.Background(), u.ID, "   "); !errors.Is(err, ErrInvalid) {
		t.Fatalf("err %v", err)
	}
}

func TestLogoutIsIdempotent(t *testing.T) {
	svc := New(newMem(), time.Hour)
	_, sess, err := svc.Login(context.Background(), Identity{
		Issuer: "https://idp", Subject: "ada", Email: "ada@example.com", DisplayName: "Ada",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Logout(context.Background(), sess.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.Logout(context.Background(), sess.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.Authenticate(context.Background(), sess.ID); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("err %v", err)
	}
}

func TestUsersSkipsUnknownAndRepeatedIDs(t *testing.T) {
	store := newMem()
	svc := New(store, time.Hour)
	ada, _, err := svc.Login(context.Background(), Identity{Issuer: "https://idp.example", Subject: "ada", Email: "ada@example.com", DisplayName: "Ada"})
	if err != nil {
		t.Fatal(err)
	}
	grace, _, err := svc.Login(context.Background(), Identity{Issuer: "https://idp.example", Subject: "grace", Email: "grace@example.com", DisplayName: "Grace"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := svc.Users(context.Background(), []string{ada.ID, "missing", grace.ID, ada.ID})
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]string{}
	for _, u := range got {
		names[u.ID] = u.DisplayName
	}
	if len(got) != 2 || names[ada.ID] != "Ada" || names[grace.ID] != "Grace" {
		t.Fatalf("users %+v", got)
	}
}

func TestUsersRejectsBadInput(t *testing.T) {
	svc := New(newMem(), time.Hour)
	tooMany := make([]string, MaxLookup+1)
	for i := range tooMany {
		tooMany[i] = fmt.Sprintf("user-%d", i)
	}
	atLimit := append([]string(nil), tooMany[:MaxLookup]...)
	atLimit = append(atLimit, tooMany[0])
	for _, ids := range [][]string{nil, {}, {""}, {"a", ""}, tooMany} {
		if _, err := svc.Users(context.Background(), ids); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%d ids: %v", len(ids), err)
		}
	}
	if _, err := svc.Users(context.Background(), atLimit); err != nil {
		t.Fatalf("repeated ids count once: %v", err)
	}
}

func TestLookup(t *testing.T) {
	store := newMem()
	svc := New(store, time.Hour)
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	svc.now = func() time.Time { return now }
	want := User{
		ID: "user-ada", Issuer: "https://idp.example", Subject: "ada",
		Email: "ada@example.com", DisplayName: "Ada",
		CreatedAt: now, UpdatedAt: now, LastLoginAt: now,
	}
	if err := store.InsertUser(context.Background(), want); err != nil {
		t.Fatal(err)
	}
	got, err := svc.Lookup(context.Background(), want.Issuer, want.Subject)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("user %+v", got)
	}
	if _, err := svc.Lookup(context.Background(), want.Issuer, "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err %v", err)
	}
	if _, err := svc.Lookup(context.Background(), " "+want.Issuer, want.Subject); !errors.Is(err, ErrNotFound) {
		t.Fatalf("lookup trimmed the issuer: %v", err)
	}
	if _, err := svc.Lookup(context.Background(), strings.Repeat("b", maxIssuer), "ada"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("255-byte issuer: %v", err)
	}
	over := strings.Repeat("é", 128) // 256 bytes, 128 runes
	for _, tc := range []struct{ issuer, subject string }{
		{"", "ada"},
		{"https://idp.example", ""},
		{"  ", "ada"},
		{"https://idp.example", " \t "},
		{over, "ada"},
		{"https://idp.example", strings.Repeat("x", maxSubject+1)},
	} {
		if _, err := svc.Lookup(context.Background(), tc.issuer, tc.subject); !errors.Is(err, ErrInvalid) {
			t.Fatalf("Lookup(%q, %q) err %v", tc.issuer, tc.subject, err)
		}
	}
	if store.inserts != 1 || len(store.users) != 1 || len(store.sessions) != 0 {
		t.Fatalf("inserts %d users %d sessions %d", store.inserts, len(store.users), len(store.sessions))
	}
}

func TestLookupLeavesLoginUntouched(t *testing.T) {
	store := newMem()
	svc := New(store, time.Hour)
	u, _, err := svc.Login(context.Background(), Identity{
		Issuer: "https://idp.example", Subject: "ada", Email: "ada@example.com", DisplayName: "Ada",
	})
	if err != nil {
		t.Fatal(err)
	}
	sessions := len(store.sessions)
	got, err := svc.Lookup(context.Background(), u.Issuer, u.Subject)
	if err != nil {
		t.Fatal(err)
	}
	if got != u || len(store.sessions) != sessions || store.inserts != 1 {
		t.Fatalf("user %+v sessions %d inserts %d", got, len(store.sessions), store.inserts)
	}
}

func TestLoginRejectsBadIdentity(t *testing.T) {
	svc := New(newMem(), time.Hour)
	_, _, err := svc.Login(context.Background(), Identity{Issuer: "https://idp", Subject: "ada", Email: "not-an-email"})
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("err %v", err)
	}
}

type memStore struct {
	mu           sync.Mutex
	users        map[string]User
	byID         map[string]User
	sessions     map[string]Session
	conflictOnce bool
	inserts      int
}

func newMem() *memStore {
	return &memStore{
		users:    map[string]User{},
		byID:     map[string]User{},
		sessions: map[string]Session{},
	}
}

func userKey(issuer, subject string) string { return issuer + "\x00" + subject }

func (m *memStore) FindUserByIssuerSubject(_ context.Context, issuer, subject string) (User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.users[userKey(issuer, subject)]
	if !ok {
		return User{}, ErrNotFound
	}
	return u, nil
}

func (m *memStore) InsertUser(_ context.Context, u User) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.inserts++
	if m.conflictOnce {
		m.conflictOnce = false
		existing := u
		existing.ID = "existing"
		existing.DisplayName = "Existing"
		m.users[userKey(u.Issuer, u.Subject)] = existing
		m.byID[existing.ID] = existing
		return ErrConflict
	}
	if _, ok := m.users[userKey(u.Issuer, u.Subject)]; ok {
		return ErrConflict
	}
	m.users[userKey(u.Issuer, u.Subject)] = u
	m.byID[u.ID] = u
	return nil
}

func (m *memStore) UpdateLogin(_ context.Context, u User) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cur, ok := m.byID[u.ID]
	if !ok {
		return ErrNotFound
	}
	cur.Email = u.Email
	cur.AvatarURL = u.AvatarURL
	cur.UpdatedAt = u.UpdatedAt
	cur.LastLoginAt = u.LastLoginAt
	m.byID[u.ID] = cur
	m.users[userKey(cur.Issuer, cur.Subject)] = cur
	return nil
}

func (m *memStore) FindUser(_ context.Context, id string) (User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.byID[id]
	if !ok {
		return User{}, ErrNotFound
	}
	return u, nil
}

func (m *memStore) FindUsers(_ context.Context, ids []string) ([]User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []User{}
	for _, id := range ids {
		if u, ok := m.byID[id]; ok {
			out = append(out, u)
		}
	}
	return out, nil
}

func (m *memStore) UpdateDisplayName(_ context.Context, id, name string, updated time.Time) (User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.byID[id]
	if !ok {
		return User{}, ErrNotFound
	}
	u.DisplayName = name
	u.UpdatedAt = updated
	m.byID[id] = u
	m.users[userKey(u.Issuer, u.Subject)] = u
	return u, nil
}

func (m *memStore) InsertSession(_ context.Context, s Session) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sessions[s.ID] = s
	return nil
}

func (m *memStore) FindSession(_ context.Context, id string) (Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	if !ok {
		return Session{}, ErrNotFound
	}
	return s, nil
}

func (m *memStore) DeleteSession(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.sessions, id)
	return nil
}
