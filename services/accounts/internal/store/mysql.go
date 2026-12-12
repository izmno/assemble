package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/go-sql-driver/mysql"

	"github.com/Izmno/assemble/services/accounts/internal/identity" // pragma: allowlist secret
)

// duplicateKey is the MySQL ER_DUP_ENTRY error number.
const duplicateKey uint16 = 1062

// MySQL implements identity.Store and apikeys.Store.
type MySQL struct {
	db *sql.DB
	q  *Queries
}

// NewMySQL wraps a pool. The pool must be opened with parseTime enabled;
// Open does that.
func NewMySQL(db *sql.DB) *MySQL {
	return &MySQL{db: db, q: New(db)}
}

// Open returns a pool. parseTime and a UTC location are forced so DATETIME
// values scan as time.Time. multiStatements stays off for request queries.
func Open(dsn string) (*sql.DB, error) {
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil {
		return nil, fmt.Errorf("parse dsn: %w", err)
	}
	cfg.ParseTime = true
	if cfg.Loc == nil {
		cfg.Loc = time.UTC
	}
	if cfg.Collation == "" {
		cfg.Collation = "utf8mb4_unicode_ci"
	}
	cfg.MultiStatements = false
	db, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(10)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(30 * time.Minute)
	return db, nil
}

// Wait pings until the database answers or the timeout elapses.
func Wait(ctx context.Context, db *sql.DB, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var last error
	for {
		last = db.PingContext(ctx)
		if last == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("mysql not ready: %w", last)
		case <-time.After(time.Second):
		}
	}
}

// FindUserByIssuerSubject implements identity.Store.
func (m *MySQL) FindUserByIssuerSubject(ctx context.Context, issuer, subject string) (identity.User, error) {
	row, err := m.q.GetUserByIssuerSubject(ctx, GetUserByIssuerSubjectParams{Issuer: issuer, Subject: subject})
	if errors.Is(err, sql.ErrNoRows) {
		return identity.User{}, identity.ErrNotFound
	}
	if err != nil {
		return identity.User{}, err
	}
	return toUser(row), nil
}

// InsertUser implements identity.Store.
func (m *MySQL) InsertUser(ctx context.Context, u identity.User) error {
	err := m.q.InsertUser(ctx, InsertUserParams{
		ID:          u.ID,
		Issuer:      u.Issuer,
		Subject:     u.Subject,
		Email:       u.Email,
		DisplayName: u.DisplayName,
		AvatarUrl:   nullString(u.AvatarURL),
		CreatedAt:   u.CreatedAt,
		UpdatedAt:   u.UpdatedAt,
		LastLoginAt: u.LastLoginAt,
	})
	if isDuplicate(err) {
		return identity.ErrConflict
	}
	return err
}

// UpdateLogin implements identity.Store.
// Display name is not part of this update.
func (m *MySQL) UpdateLogin(ctx context.Context, u identity.User) error {
	return m.q.UpdateUserOnLogin(ctx, UpdateUserOnLoginParams{
		Email:       u.Email,
		AvatarUrl:   nullString(u.AvatarURL),
		LastLoginAt: u.LastLoginAt,
		UpdatedAt:   u.UpdatedAt,
		ID:          u.ID,
	})
}

// FindUser implements identity.Store.
func (m *MySQL) FindUser(ctx context.Context, id string) (identity.User, error) {
	row, err := m.q.GetUser(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return identity.User{}, identity.ErrNotFound
	}
	if err != nil {
		return identity.User{}, err
	}
	return toUser(row), nil
}

// FindUsers implements identity.Store.
func (m *MySQL) FindUsers(ctx context.Context, ids []string) ([]identity.User, error) {
	rows, err := m.q.ListUsersByID(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]identity.User, 0, len(rows))
	for _, row := range rows {
		out = append(out, toUser(row))
	}
	return out, nil
}

// UpdateDisplayName implements identity.Store.
func (m *MySQL) UpdateDisplayName(ctx context.Context, id, name string, updated time.Time) (identity.User, error) {
	res, err := m.q.UpdateDisplayName(ctx, UpdateDisplayNameParams{
		DisplayName: name,
		UpdatedAt:   updated,
		ID:          id,
	})
	if err != nil {
		return identity.User{}, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return identity.User{}, err
	}
	if n == 0 {
		return identity.User{}, identity.ErrNotFound
	}
	return m.FindUser(ctx, id)
}

// InsertSession implements identity.Store.
func (m *MySQL) InsertSession(ctx context.Context, s identity.Session) error {
	return m.q.InsertSession(ctx, InsertSessionParams{
		ID:        s.ID,
		UserID:    s.UserID,
		ExpiresAt: s.ExpiresAt,
		CreatedAt: s.CreatedAt,
	})
}

// FindSession implements identity.Store.
func (m *MySQL) FindSession(ctx context.Context, id string) (identity.Session, error) {
	row, err := m.q.GetSession(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return identity.Session{}, identity.ErrNotFound
	}
	if err != nil {
		return identity.Session{}, err
	}
	return identity.Session{
		ID:        row.ID,
		UserID:    row.UserID,
		ExpiresAt: row.ExpiresAt.UTC(),
		CreatedAt: row.CreatedAt.UTC(),
	}, nil
}

// DeleteSession implements identity.Store.
func (m *MySQL) DeleteSession(ctx context.Context, id string) error {
	return m.q.DeleteSession(ctx, id)
}

func toUser(row User) identity.User {
	var avatar *string
	if row.AvatarUrl.Valid {
		v := row.AvatarUrl.String
		avatar = &v
	}
	return identity.User{
		ID:          row.ID,
		Issuer:      row.Issuer,
		Subject:     row.Subject,
		Email:       row.Email,
		DisplayName: row.DisplayName,
		AvatarURL:   avatar,
		CreatedAt:   row.CreatedAt.UTC(),
		UpdatedAt:   row.UpdatedAt.UTC(),
		LastLoginAt: row.LastLoginAt.UTC(),
	}
}

func nullString(v *string) sql.NullString {
	if v == nil || *v == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: *v, Valid: true}
}

func isDuplicate(err error) bool {
	var me *mysql.MySQLError
	return errors.As(err, &me) && me.Number == duplicateKey
}

var _ identity.Store = (*MySQL)(nil)
