package identity

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	maxEmail       = 320
	maxIssuer      = 255
	maxSubject     = 255
	maxDisplayName = 255
	maxAvatarURL   = 2048
)

// MaxLookup is the most distinct user ids one Users call accepts.
const MaxLookup = 200

// Sentinel errors returned by Service. Callers map them to HTTP statuses.
var (
	ErrNotFound        = errors.New("not found")
	ErrConflict        = errors.New("conflict")
	ErrInvalid         = errors.New("invalid")
	ErrUnauthenticated = errors.New("unauthenticated")
)

// User is an account row.
type User struct {
	ID          string
	Issuer      string
	Subject     string
	Email       string
	DisplayName string
	AvatarURL   *string
	CreatedAt   time.Time
	UpdatedAt   time.Time
	LastLoginAt time.Time
}

// Session is a server-side login.
type Session struct {
	ID        string
	UserID    string
	ExpiresAt time.Time
	CreatedAt time.Time
}

// Identity is the verified OIDC identity presented at login.
type Identity struct {
	Issuer      string
	Subject     string
	Email       string
	DisplayName string
	AvatarURL   *string
}

// Store is the persistence needed by Service.
type Store interface {
	FindUserByIssuerSubject(ctx context.Context, issuer, subject string) (User, error)
	InsertUser(ctx context.Context, u User) error
	UpdateLogin(ctx context.Context, u User) error
	FindUser(ctx context.Context, id string) (User, error)
	FindUsers(ctx context.Context, ids []string) ([]User, error)
	UpdateDisplayName(ctx context.Context, id, name string, updated time.Time) (User, error)
	InsertSession(ctx context.Context, s Session) error
	FindSession(ctx context.Context, id string) (Session, error)
	DeleteSession(ctx context.Context, id string) error
}

// Service implements login, sessions, profile updates, and user lookup.
type Service struct {
	store Store
	ttl   time.Duration
	now   func() time.Time
	ids   func() string
}

// New returns a service that creates sessions lasting ttl.
func New(store Store, ttl time.Duration) *Service {
	return &Service{
		store: store,
		ttl:   ttl,
		now:   func() time.Time { return time.Now().UTC() },
		ids:   func() string { return uuid.NewString() },
	}
}

// Login upserts the user and creates a new session.
// The display name from the identity provider is stored only on the first
// login. Later logins refresh email, avatar, and last login.
func (s *Service) Login(ctx context.Context, in Identity) (User, Session, error) {
	if err := validateIdentity(in); err != nil {
		return User{}, Session{}, err
	}
	now := s.now()
	u, err := s.store.FindUserByIssuerSubject(ctx, in.Issuer, in.Subject)
	switch {
	case errors.Is(err, ErrNotFound):
		u = User{
			ID:          s.ids(),
			Issuer:      in.Issuer,
			Subject:     in.Subject,
			Email:       in.Email,
			DisplayName: displayName(in),
			AvatarURL:   cleanAvatar(in.AvatarURL),
			CreatedAt:   now,
			UpdatedAt:   now,
			LastLoginAt: now,
		}
		if err := s.store.InsertUser(ctx, u); err != nil {
			if errors.Is(err, ErrConflict) {
				return s.loginExisting(ctx, in, now)
			}
			return User{}, Session{}, err
		}
	case err != nil:
		return User{}, Session{}, err
	default:
		u, err = s.touch(ctx, u, in, now)
		if err != nil {
			return User{}, Session{}, err
		}
	}
	sess, err := s.newSession(ctx, u.ID, now)
	if err != nil {
		return User{}, Session{}, err
	}
	return u, sess, nil
}

func (s *Service) loginExisting(ctx context.Context, in Identity, now time.Time) (User, Session, error) {
	u, err := s.store.FindUserByIssuerSubject(ctx, in.Issuer, in.Subject)
	if err != nil {
		return User{}, Session{}, err
	}
	u, err = s.touch(ctx, u, in, now)
	if err != nil {
		return User{}, Session{}, err
	}
	sess, err := s.newSession(ctx, u.ID, now)
	if err != nil {
		return User{}, Session{}, err
	}
	return u, sess, nil
}

func (s *Service) touch(ctx context.Context, u User, in Identity, now time.Time) (User, error) {
	u.Email = in.Email
	u.AvatarURL = cleanAvatar(in.AvatarURL)
	u.UpdatedAt = now
	u.LastLoginAt = now
	if err := s.store.UpdateLogin(ctx, u); err != nil {
		return User{}, err
	}
	return u, nil
}

func (s *Service) newSession(ctx context.Context, userID string, now time.Time) (Session, error) {
	sess := Session{
		ID:        s.ids(),
		UserID:    userID,
		ExpiresAt: now.Add(s.ttl),
		CreatedAt: now,
	}
	if err := s.store.InsertSession(ctx, sess); err != nil {
		return Session{}, err
	}
	return sess, nil
}

// Authenticate returns the user and session for a live session.
// An unknown or expired session is ErrUnauthenticated. Expired sessions are
// deleted.
func (s *Service) Authenticate(ctx context.Context, sessionID string) (User, Session, error) {
	if sessionID == "" {
		return User{}, Session{}, ErrUnauthenticated
	}
	sess, err := s.store.FindSession(ctx, sessionID)
	if errors.Is(err, ErrNotFound) {
		return User{}, Session{}, ErrUnauthenticated
	}
	if err != nil {
		return User{}, Session{}, err
	}
	if !sess.ExpiresAt.After(s.now()) {
		_ = s.store.DeleteSession(ctx, sessionID)
		return User{}, Session{}, ErrUnauthenticated
	}
	u, err := s.store.FindUser(ctx, sess.UserID)
	if errors.Is(err, ErrNotFound) {
		return User{}, Session{}, ErrUnauthenticated
	}
	if err != nil {
		return User{}, Session{}, err
	}
	return u, sess, nil
}

// Logout deletes the session. A missing session is not an error.
func (s *Service) Logout(ctx context.Context, sessionID string) error {
	if sessionID == "" {
		return nil
	}
	return s.store.DeleteSession(ctx, sessionID)
}

// UpdateDisplayName stores a trimmed display name for the user.
func (s *Service) UpdateDisplayName(ctx context.Context, userID, name string) (User, error) {
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > maxDisplayName {
		return User{}, ErrInvalid
	}
	return s.store.UpdateDisplayName(ctx, userID, name, s.now())
}

// Lookup returns the user for a sign-in issuer and subject.
// It does not create a user or a session. The pair is looked up as given.
// A blank value, after trimming space, or a value longer than 255 bytes is
// ErrInvalid.
func (s *Service) Lookup(ctx context.Context, issuer, subject string) (User, error) {
	if err := validateIssuerSubject(issuer, subject); err != nil {
		return User{}, err
	}
	return s.store.FindUserByIssuerSubject(ctx, issuer, subject)
}

// Users returns the users with the given ids, in no particular order.
// Repeated ids are looked up once and unknown ids are left out. No ids, an
// empty id, or more than MaxLookup distinct ids is ErrInvalid.
func (s *Service) Users(ctx context.Context, ids []string) ([]User, error) {
	seen := make(map[string]struct{}, len(ids))
	unique := make([]string, 0, len(ids))
	for _, id := range ids {
		if id == "" {
			return nil, ErrInvalid
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		unique = append(unique, id)
	}
	if len(unique) == 0 || len(unique) > MaxLookup {
		return nil, ErrInvalid
	}
	return s.store.FindUsers(ctx, unique)
}

func validateIdentity(in Identity) error {
	if err := validateIssuerSubject(in.Issuer, in.Subject); err != nil {
		return err
	}
	email := strings.TrimSpace(in.Email)
	if email == "" || len(email) > maxEmail || !strings.Contains(email, "@") {
		return ErrInvalid
	}
	return nil
}

func validateIssuerSubject(issuer, subject string) error {
	if strings.TrimSpace(issuer) == "" || len(issuer) > maxIssuer {
		return ErrInvalid
	}
	if strings.TrimSpace(subject) == "" || len(subject) > maxSubject {
		return ErrInvalid
	}
	return nil
}

func displayName(in Identity) string {
	name := strings.TrimSpace(in.DisplayName)
	if name == "" {
		local, _, ok := strings.Cut(in.Email, "@")
		if ok && local != "" {
			name = local
		} else {
			name = in.Email
		}
	}
	runes := []rune(name)
	if len(runes) > maxDisplayName {
		name = string(runes[:maxDisplayName])
	}
	return name
}

func cleanAvatar(v *string) *string {
	if v == nil {
		return nil
	}
	s := strings.TrimSpace(*v)
	if s == "" || len(s) > maxAvatarURL {
		return nil
	}
	return &s
}
