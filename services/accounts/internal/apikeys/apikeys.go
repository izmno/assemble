package apikeys

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"log/slog"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

const (
	// MaxActive is the most keys a user may hold that are not deleted and not expired.
	MaxActive = 10
	// Lifetime is how long a new key stays active.
	Lifetime = 90 * 24 * time.Hour
	// TouchInterval is the shortest gap between last_used_at writes.
	TouchInterval = time.Minute

	maxName      = 64
	secretPrefix = "asm_"
	secretBytes  = 32
)

// secretPattern is the whole secret: "asm_" plus 32 raw base64url bytes.
// Surrounding whitespace does not match.
var secretPattern = regexp.MustCompile(`^asm_[A-Za-z0-9_-]{43}$`)

// Sentinel errors returned by Service. Callers map them to HTTP statuses.
var (
	ErrInvalid         = errors.New("invalid")
	ErrNotFound        = errors.New("not found")
	ErrLimitReached    = errors.New("limit reached")
	ErrUnauthenticated = errors.New("unauthenticated")
)

// Key is an API key without its secret.
type Key struct {
	ID         string
	UserID     string
	Name       string
	Prefix     string
	CreatedAt  time.Time
	ExpiresAt  time.Time
	LastUsedAt *time.Time
}

// Created is a new key. Secret is set only here and is never stored.
type Created struct {
	Key
	Secret string
}

// Tx is the locked view of one user used while creating a key.
type Tx interface {
	CountActive(ctx context.Context, userID string, now time.Time) (int, error)
	Insert(ctx context.Context, k Key, keyHash string) error
}

// Store is the persistence needed by Service.
type Store interface {
	// WithUser locks the user and runs fn inside that transaction.
	// A missing user is ErrNotFound and fn is not called.
	WithUser(ctx context.Context, userID string, fn func(Tx) error) error
	List(ctx context.Context, userID string) ([]Key, error)
	Delete(ctx context.Context, userID, keyID string, deletedAt time.Time) error
	// FindActive returns the key and its stored hash when keyHash matches a
	// key that is not deleted and expires after now. Otherwise it is ErrNotFound.
	FindActive(ctx context.Context, keyHash string, now time.Time) (Key, string, error)
	// Touch sets last_used_at to at when it is null or at or before notAfter.
	// Updating nothing is a nil error.
	Touch(ctx context.Context, keyID string, at, notAfter time.Time) error
}

// Service creates, lists, deletes, and verifies API keys.
type Service struct {
	store Store
	now   func() time.Time
	ids   func() string
}

// New returns a service. The clock is UTC, truncated to microseconds so it
// round-trips through DATETIME(6).
func New(store Store) *Service {
	return &Service{
		store: store,
		now:   func() time.Time { return time.Now().UTC().Truncate(time.Microsecond) },
		ids:   uuid.NewString,
	}
}

// SetClock overrides the clock used for createdAt, expiresAt, and deletedAt.
// Tests use it to pin expiry.
func (s *Service) SetClock(now func() time.Time) {
	if now != nil {
		s.now = now
	}
}

// Create stores a key for userID and returns its secret once.
// The name is trimmed. Blank names and names longer than 64 runes are
// ErrInvalid. A missing user is ErrNotFound. Ten active keys is
// ErrLimitReached. Expired and deleted keys do not count toward the limit.
func (s *Service) Create(ctx context.Context, userID, name string) (Created, error) {
	name, err := cleanName(name)
	if err != nil {
		return Created{}, err
	}
	now := s.now().UTC().Truncate(time.Microsecond)
	var created Created
	err = s.store.WithUser(ctx, userID, func(tx Tx) error {
		n, err := tx.CountActive(ctx, userID, now)
		if err != nil {
			return err
		}
		if n >= MaxActive {
			return ErrLimitReached
		}
		secret, prefix, hash, err := newSecret()
		if err != nil {
			return err
		}
		k := Key{
			ID:        s.ids(),
			UserID:    userID,
			Name:      name,
			Prefix:    prefix,
			CreatedAt: now,
			ExpiresAt: now.Add(Lifetime),
		}
		if err := tx.Insert(ctx, k, hash); err != nil {
			return err
		}
		created = Created{Key: k, Secret: secret}
		return nil
	})
	if err != nil {
		return Created{}, err
	}
	return created, nil
}

// List returns the user's keys that are not deleted, newest first.
// Expired keys are included. A missing user is ErrNotFound.
func (s *Service) List(ctx context.Context, userID string) ([]Key, error) {
	keys, err := s.store.List(ctx, userID)
	if err != nil {
		return nil, err
	}
	if keys == nil {
		return []Key{}, nil
	}
	return keys, nil
}

// Delete soft-deletes one of the user's keys.
// A missing key, another user's key, or a key that is already deleted is
// ErrNotFound.
func (s *Service) Delete(ctx context.Context, userID, keyID string) error {
	if userID == "" || keyID == "" {
		return ErrNotFound
	}
	return s.store.Delete(ctx, userID, keyID, s.now().UTC().Truncate(time.Microsecond))
}

// Verify checks secret. A blank secret is ErrInvalid. A secret that is not a
// well-formed key, or a key that is unknown, deleted, or expired, is
// ErrUnauthenticated. A matching key records last use at most once per
// TouchInterval. A failure to record last use is logged without the secret
// and still returns the key.
func (s *Service) Verify(ctx context.Context, secret string) (Key, error) {
	if strings.TrimSpace(secret) == "" {
		return Key{}, ErrInvalid
	}
	if !secretPattern.MatchString(secret) {
		return Key{}, ErrUnauthenticated
	}
	now := s.now().UTC().Truncate(time.Microsecond)
	sum := hashSecret(secret)
	key, stored, err := s.store.FindActive(ctx, sum, now)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return Key{}, ErrUnauthenticated
		}
		return Key{}, err
	}
	if subtle.ConstantTimeCompare([]byte(stored), []byte(sum)) != 1 {
		return Key{}, ErrUnauthenticated
	}
	if err := s.store.Touch(ctx, key.ID, now, now.Add(-TouchInterval)); err != nil {
		slog.Warn("api key touch", "id", key.ID, "err", err)
	}
	return key, nil
}

func cleanName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > maxName {
		return "", ErrInvalid
	}
	return name, nil
}

// newSecret returns the secret, its prefix, and the lowercase hex SHA-256 of
// the secret. The secret is "asm_" plus 32 random bytes in raw base64url.
func newSecret() (secret, prefix, hash string, err error) {
	raw := make([]byte, secretBytes)
	if _, err = rand.Read(raw); err != nil {
		return "", "", "", err
	}
	secret = secretPrefix + base64.RawURLEncoding.EncodeToString(raw)
	prefix = secret[:8]
	hash = hashSecret(secret)
	return secret, prefix, hash, nil
}

func hashSecret(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}
