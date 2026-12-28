package store

import (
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

// migrationsTable records which board migrations have run. It carries the
// service prefix, so the board schema can share a database with the other
// services (ADR 0001).
const migrationsTable = "board_schema_migrations"

// ArtifactRefsVersion is the migration that adds artifact_id and
// artifact_version. Inline content is still present at this version.
const ArtifactRefsVersion = 22

// Migrate applies the embedded SQL migrations and then closes the connection
// it opens. The application pool should be a different *sql.DB: the migrate
// driver wants multi-statement execution, and request queries do not.
func Migrate(dsn string) error {
	return apply(dsn, func(m *migrate.Migrate) error { return m.Up() })
}

// MigrateTo migrates up or down to version and then closes the connection
// it opens. No change is not an error.
func MigrateTo(dsn string, version uint) error {
	return apply(dsn, func(m *migrate.Migrate) error { return m.Migrate(version) })
}

// Steps applies n migrations and then closes the connection it opens.
// A negative n migrates down. No change is not an error.
func Steps(dsn string, n int) error {
	return apply(dsn, func(m *migrate.Migrate) error { return m.Steps(n) })
}

// Version returns the applied schema version. A database with no
// migrations reports version 0. dirty is true when a migration stopped
// halfway.
func Version(dsn string) (uint, bool, error) {
	var version uint
	var dirty bool
	err := apply(dsn, func(m *migrate.Migrate) error {
		v, d, err := m.Version()
		if errors.Is(err, migrate.ErrNilVersion) {
			return nil
		}
		version, dirty = v, d
		return err
	})
	return version, dirty, err
}

func apply(dsn string, run func(*migrate.Migrate) error) error {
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
	runErr := run(m)
	// Close releases the connection the driver keeps checked out. Without
	// that, db.Close waits for it. Closing the database twice is harmless.
	_, _ = m.Close()
	if errors.Is(runErr, migrate.ErrNoChange) {
		return nil
	}
	if runErr != nil {
		return fmt.Errorf("migrate: %w", runErr)
	}
	return nil
}
