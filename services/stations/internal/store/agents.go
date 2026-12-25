package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"

	"github.com/Izmno/assemble/services/stations/internal/agents" // pragma: allowlist secret
)

// Agents is the agent store. stations_agents is not in the query
// generator's schema, so its statements are written here.
type Agents struct {
	db *sql.DB
}

// NewAgents wraps a pool opened with Open.
func NewAgents(db *sql.DB) *Agents {
	return &Agents{db: db}
}

// Create implements agents.Store. The table is locked, the 100-agent
// limit is checked before a taken name, and the unique index keeps two
// concurrent inserts of the same name from both succeeding.
func (a *Agents) Create(ctx context.Context, rec agents.Agent) error {
	return retryDeadlock(func() error {
		tx, err := a.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }()
		held, err := lockAgents(ctx, tx)
		if err != nil {
			return err
		}
		if len(held) >= agents.MaxAgents {
			return &agents.Invalid{Message: "invalid request"}
		}
		if nameTaken(held, rec.Name) {
			return agents.ErrNameTaken
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO stations_agents (id, name, name_key, instructions, revision, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
			rec.ID, rec.Name, strings.ToLower(rec.Name), rec.Instructions, rec.Revision, rec.UpdatedAt.UTC())
		if dupAgent(err) {
			return agents.ErrNameTaken
		}
		if err != nil {
			return err
		}
		return tx.Commit()
	})
}

// Update implements agents.Store. The lock serializes the revision check
// and a rename against concurrent creates and patches.
func (a *Agents) Update(ctx context.Context, id string, in agents.Patch) (agents.Agent, error) {
	var out agents.Agent
	err := retryDeadlock(func() error {
		tx, err := a.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }()
		var lockID int
		if err := tx.QueryRowContext(ctx, `SELECT id FROM stations_agent_lock WHERE id = 1 FOR UPDATE`).Scan(&lockID); err != nil {
			return err
		}
		rec, err := scanAgent(tx.QueryRowContext(ctx, `SELECT id, name, instructions, revision, updated_at FROM stations_agents WHERE id = ? FOR UPDATE`, id))
		if errors.Is(err, sql.ErrNoRows) {
			return agents.ErrNotFound
		}
		if err != nil {
			return err
		}
		if in.Revision != rec.Revision {
			return agents.ErrRevisionConflict
		}
		name, instructions := rec.Name, rec.Instructions
		if in.HasName && in.Name != nil {
			name = *in.Name
		}
		if in.HasInstructions {
			instructions = ""
			if in.Instructions != nil {
				instructions = *in.Instructions
			}
		}
		if in.HasName {
			var other string
			err := tx.QueryRowContext(ctx, `SELECT id FROM stations_agents WHERE name_key = ? AND id <> ?`, strings.ToLower(name), id).Scan(&other)
			if err == nil {
				return agents.ErrNameTaken
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}
		if name == rec.Name && instructions == rec.Instructions {
			out = rec
			return tx.Commit()
		}
		now := time.Now().UTC().Truncate(time.Microsecond)
		_, err = tx.ExecContext(ctx, `UPDATE stations_agents SET name=?, name_key=?, instructions=?, revision=revision+1, updated_at=? WHERE id=?`,
			name, strings.ToLower(name), instructions, now, id)
		if dupAgent(err) {
			return agents.ErrNameTaken
		}
		if err != nil {
			return err
		}
		if instructions != rec.Instructions {
			ids, err := activeStationsForWorker(ctx, tx, id, "")
			if err != nil {
				return err
			}
			if err := lockStations(ctx, tx, ids); err != nil {
				return err
			}
			for _, stationID := range ids {
				if err := recordBuilderHistory(ctx, tx, stationID, instructions, in.SavedBy, now); err != nil {
					return err
				}
			}
		}
		rec.Name = name
		rec.Instructions = instructions
		rec.Revision++
		rec.UpdatedAt = now
		out = rec
		return tx.Commit()
	})
	if err != nil {
		return agents.Agent{}, err
	}
	return out, nil
}

// List implements agents.Store.
func (a *Agents) List(ctx context.Context) ([]agents.Agent, error) {
	rows, err := a.db.QueryContext(ctx, `SELECT id, name, instructions, revision, updated_at FROM stations_agents ORDER BY LOWER(name) ASC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []agents.Agent{}
	for rows.Next() {
		rec, err := scanAgent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

type agentScanner interface {
	Scan(dest ...any) error
}

func scanAgent(row agentScanner) (agents.Agent, error) {
	var rec agents.Agent
	if err := row.Scan(&rec.ID, &rec.Name, &rec.Instructions, &rec.Revision, &rec.UpdatedAt); err != nil {
		return agents.Agent{}, err
	}
	rec.UpdatedAt = rec.UpdatedAt.UTC()
	return rec, nil
}

func lockAgents(ctx context.Context, tx *sql.Tx) ([]agents.Agent, error) {
	var lockID int
	if err := tx.QueryRowContext(ctx, `SELECT id FROM stations_agent_lock WHERE id = 1 FOR UPDATE`).Scan(&lockID); err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT id, name, instructions, revision, updated_at FROM stations_agents FOR UPDATE`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var held []agents.Agent
	for rows.Next() {
		rec, err := scanAgent(rows)
		if err != nil {
			return nil, err
		}
		held = append(held, rec)
	}
	return held, rows.Err()
}

func nameTaken(held []agents.Agent, name string) bool {
	key := strings.ToLower(name)
	for _, rec := range held {
		if strings.ToLower(rec.Name) == key {
			return true
		}
	}
	return false
}

func dupAgent(err error) bool {
	var me *mysql.MySQLError
	return errors.As(err, &me) && me.Number == 1062
}

func deadlock(err error) bool {
	var me *mysql.MySQLError
	return errors.As(err, &me) && me.Number == 1213
}

func retryDeadlock(fn func() error) error {
	var err error
	for i := 0; i < 8; i++ {
		err = fn()
		if !deadlock(err) {
			return err
		}
		time.Sleep(time.Duration(i+1) * time.Millisecond)
	}
	return err
}

var _ agents.Store = (*Agents)(nil)
