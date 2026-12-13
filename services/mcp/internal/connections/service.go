// Package connections records one MCP client per user.
//
// A record is written for an authenticated request. Ending a connection
// rejects tokens issued before that moment. Idle records leave the list
// after IdleLimit.
package connections

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

// Record is one stored connection between a user and a client.
type Record struct {
	ID, UserID, ClientKey, ClientName, ClientVersion string
	ConnectedAt, LastActivityAt                      time.Time
	EndedAt, RevokedBefore                           *time.Time
}

// Store persists connection records.
type Store interface {
	// Get returns the record for the user and client. ok is false when it is missing.
	Get(ctx context.Context, userID, clientKey string) (Record, bool, error)
	// Upsert inserts the record or updates the existing one for that user and client.
	Upsert(ctx context.Context, rec Record, issuedAt time.Time) error
	// List returns live connections for the user since activeSince, newest first.
	List(ctx context.Context, userID string, activeSince time.Time, limit int) ([]Record, error)
	// End marks a live record ended. ok is false when no row matches.
	End(ctx context.Context, userID, id string, at, activeSince time.Time) (bool, error)
}

const (
	// IdleLimit is how long a connection stays listable without activity.
	IdleLimit = 30 * 24 * time.Hour
	// Throttle is the minimum gap between writes that do not change the client.
	Throttle = time.Minute
	// MaxList is the most connections List returns.
	MaxList     = 50
	defaultName = "Unknown client"
	maxName     = 120
	maxVersion  = 64
)

// ErrEnded means the token was issued before the connection was ended.
var ErrEnded = errors.New("connection ended")

// ErrNotFound means no live connection has that id.
var ErrNotFound = errors.New("connection not found")

// Client is the assistant that sent a request.
type Client struct {
	Key, Name, Version string
	IssuedAt           time.Time
}

// OAuthClient is the client key for an OAuth client id.
// An empty id is oauth:unknown. An id longer than 128 bytes is replaced
// by its lowercase SHA-256 hex.
func OAuthClient(clientID string) string {
	if clientID == "" {
		return "oauth:unknown"
	}
	if len(clientID) > 128 {
		sum := sha256.Sum256([]byte(clientID))
		clientID = hex.EncodeToString(sum[:])
	}
	return "oauth:" + clientID
}

// APIKeyClient is the client key for an API key id.
func APIKeyClient(keyID string) string {
	return "key:" + keyID
}

// Service records and lists connections.
type Service struct {
	store Store
	now   func() time.Time
}

// New returns a service. A nil clock uses time.Now. Times are UTC.
func New(store Store, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{store: store, now: func() time.Time { return now().UTC() }}
}

// Observe writes the connection for this request.
// A token issued before the connection was ended returns ErrEnded.
func (s *Service) Observe(ctx context.Context, userID string, c Client) error {
	now := s.now()
	rec, ok, err := s.store.Get(ctx, userID, c.Key)
	if err != nil {
		return err
	}
	if ok && rec.RevokedBefore != nil && c.IssuedAt.Unix() <= rec.RevokedBefore.Unix() {
		return ErrEnded
	}
	name := clip(c.Name, maxName)
	version := clip(c.Version, maxVersion)
	live := ok && rec.EndedAt == nil && now.Sub(rec.LastActivityAt) < IdleLimit
	connected := now
	if live {
		if name == "" {
			name = rec.ClientName
		}
		if version == "" {
			version = rec.ClientVersion
		}
		if name == rec.ClientName && version == rec.ClientVersion && now.Sub(rec.LastActivityAt) < Throttle {
			return nil
		}
		connected = rec.ConnectedAt
	} else if name == "" {
		name = defaultName
	}
	return s.store.Upsert(ctx, Record{
		ID:             uuid.NewString(),
		UserID:         userID,
		ClientKey:      c.Key,
		ClientName:     name,
		ClientVersion:  version,
		ConnectedAt:    connected.UTC(),
		LastActivityAt: now,
	}, c.IssuedAt.UTC())
}

// List returns live connections, newest activity first.
func (s *Service) List(ctx context.Context, userID string) ([]Record, error) {
	now := s.now()
	return s.store.List(ctx, userID, now.Add(-IdleLimit), MaxList)
}

// End marks the connection ended. A missing live record returns ErrNotFound.
func (s *Service) End(ctx context.Context, userID, id string) error {
	now := s.now()
	ok, err := s.store.End(ctx, userID, id, now, now.Add(-IdleLimit))
	if err != nil {
		return err
	}
	if !ok {
		return ErrNotFound
	}
	return nil
}

func clip(s string, n int) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}
