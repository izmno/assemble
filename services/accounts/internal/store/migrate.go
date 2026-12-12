package store

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/golang-migrate/migrate/v4"
	migmysql "github.com/golang-migrate/migrate/v4/database/mysql"
	"github.com/golang-migrate/migrate/v4/source/iofs"
)

//go:embed migrations/*.sql
var migrations embed.FS

// migrationsTable records which accounts migrations have run. It carries
// the service prefix, so the accounts schema can share a database with the
// other services (ADR 0001).
const migrationsTable = "accounts_schema_migrations"

// legacyMigrationsTable is where accounts recorded its migrations before
// ADR 0001: golang-migrate's default name.
const legacyMigrationsTable = "schema_migrations"

// adoptLock serializes adoptLegacyHistory across processes.
const adoptLock = "assemble_accounts_schema_migrations"

// Migrate applies the embedded SQL migrations and then closes the connection
// it opens. The application pool should be a different *sql.DB: the migrate
// driver wants multi-statement execution, and request queries do not.
func Migrate(dsn string) error {
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil {
		return fmt.Errorf("parse dsn: %w", err)
	}
	cfg.ParseTime = true
	cfg.MultiStatements = true
	if cfg.Loc == nil {
		cfg.Loc = time.UTC
	}
	db, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		return err
	}
	defer db.Close()

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := adoptLegacyHistory(ctx, db); err != nil {
		return fmt.Errorf("adopt %s: %w", legacyMigrationsTable, err)
	}

	src, err := iofs.New(migrations, "migrations")
	if err != nil {
		return err
	}
	driver, err := migmysql.WithInstance(db, &migmysql.Config{MigrationsTable: migrationsTable})
	if err != nil {
		return err
	}
	m, err := migrate.NewWithInstance("iofs", src, "mysql", driver)
	if err != nil {
		return err
	}
	upErr := m.Up()
	// Close releases the connection the driver keeps checked out. Without
	// that, db.Close waits for it. Closing the database twice is harmless.
	_, _ = m.Close()
	if errors.Is(upErr, migrate.ErrNoChange) {
		return nil
	}
	if upErr != nil {
		return fmt.Errorf("migrate: %w", upErr)
	}
	return nil
}

// adoptLegacyHistory renames schema_migrations to accounts_schema_migrations
// in a database that accounts migrated before ADR 0001, so the migrations
// recorded there are not applied a second time. It does nothing once
// accounts_schema_migrations exists, and it leaves schema_migrations alone
// unless the accounts users table sits next to it: only then is the table
// known to be accounts'. A named lock keeps two processes that start
// together from both trying the rename.
func adoptLegacyHistory(ctx context.Context, db *sql.DB) error {
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()

	var locked sql.NullInt64
	if err := conn.QueryRowContext(ctx, "SELECT GET_LOCK(?, 30)", adoptLock).Scan(&locked); err != nil {
		return err
	}
	if !locked.Valid || locked.Int64 != 1 {
		return errors.New("timed out waiting for the migration lock")
	}
	defer func() {
		_, _ = conn.ExecContext(context.Background(), "SELECT RELEASE_LOCK(?)", adoptLock)
	}()

	exists := func(table string) (bool, error) {
		var n int
		err := conn.QueryRowContext(ctx, `
			SELECT COUNT(*) FROM information_schema.tables
			WHERE table_schema = DATABASE() AND table_name = ?`, table).Scan(&n)
		return n > 0, err
	}
	for _, check := range []struct {
		table string
		want  bool
	}{
		{migrationsTable, false},
		{legacyMigrationsTable, true},
		{"users", true},
	} {
		ok, err := exists(check.table)
		if err != nil {
			return err
		}
		if ok != check.want {
			return nil
		}
	}
	_, err = conn.ExecContext(ctx, "RENAME TABLE "+legacyMigrationsTable+" TO "+migrationsTable)
	return err
}
