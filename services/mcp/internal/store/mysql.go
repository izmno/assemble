package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/go-sql-driver/mysql"

	"github.com/Izmno/assemble/services/mcp/internal/connections" // pragma: allowlist secret
)

// MySQL implements connections.Store.
type MySQL struct {
	q *Queries
}

// NewMySQL wraps a pool. The pool must be opened with parseTime enabled;
// Open does that.
func NewMySQL(db *sql.DB) *MySQL {
	return &MySQL{q: New(db)}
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

// Get implements connections.Store.
func (m *MySQL) Get(ctx context.Context, userID, clientKey string) (connections.Record, bool, error) {
	row, err := m.q.GetConnection(ctx, GetConnectionParams{UserID: userID, ClientKey: clientKey})
	if errors.Is(err, sql.ErrNoRows) {
		return connections.Record{}, false, nil
	}
	if err != nil {
		return connections.Record{}, false, err
	}
	return toRecord(row), true, nil
}

// Upsert implements connections.Store.
func (m *MySQL) Upsert(ctx context.Context, rec connections.Record, issuedAt time.Time) error {
	return m.q.UpsertConnection(ctx, UpsertConnectionParams{ID: rec.ID, UserID: rec.UserID, ClientKey: rec.ClientKey, ClientName: rec.ClientName, ClientVersion: rec.ClientVersion, ConnectedAt: rec.ConnectedAt.UTC(), LastActivityAt: rec.LastActivityAt.UTC(), IssuedAt: issuedArg(issuedAt)})
}

// List implements connections.Store. The query returns at most 50 rows.
func (m *MySQL) List(ctx context.Context, userID string, activeSince time.Time, limit int) ([]connections.Record, error) {
	rows, err := m.q.ListConnections(ctx, ListConnectionsParams{UserID: userID, LastActivityAt: activeSince.UTC()})
	if err != nil {
		return nil, err
	}
	if limit > 0 && len(rows) > limit {
		rows = rows[:limit]
	}
	out := make([]connections.Record, 0, len(rows))
	for _, row := range rows {
		out = append(out, toRecord(row))
	}
	return out, nil
}

// End implements connections.Store.
func (m *MySQL) End(ctx context.Context, userID, id string, at, activeSince time.Time) (bool, error) {
	at = at.UTC()
	n, err := m.q.EndConnection(ctx, EndConnectionParams{EndedAt: sql.NullTime{Time: at, Valid: true}, RevokedBefore: sql.NullTime{Time: at, Valid: true}, ID: id, UserID: userID, LastActivityAt: activeSince.UTC()})
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

func toRecord(row Connection) connections.Record {
	return connections.Record{ID: row.ID, UserID: row.UserID, ClientKey: row.ClientKey, ClientName: row.ClientName, ClientVersion: row.ClientVersion, ConnectedAt: row.ConnectedAt.UTC(), LastActivityAt: row.LastActivityAt.UTC(), EndedAt: timePtr(row.EndedAt), RevokedBefore: timePtr(row.RevokedBefore)}
}

func timePtr(v sql.NullTime) *time.Time {
	if !v.Valid {
		return nil
	}
	t := v.Time.UTC()
	return &t
}

// issuedArg binds the token issue time. A zero time is NULL so MySQL does
// not have to store a year it rejects, and a NULL does not clear ended_at.
func issuedArg(t time.Time) sql.NullTime {
	if t.IsZero() {
		return sql.NullTime{}
	}
	return sql.NullTime{Time: t.UTC(), Valid: true}
}

var _ connections.Store = (*MySQL)(nil)
