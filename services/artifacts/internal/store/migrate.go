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

// migrationsTable records which artifacts migrations have run. It carries
// the service prefix, so the artifacts schema can share a database with the
// other services (ADR 0001).
const migrationsTable = "artifacts_schema_migrations"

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
	applyErr := m.Up()
	// Close releases the connection the driver keeps checked out. Without
	// that, db.Close waits for it. Closing the database twice is harmless.
	_, _ = m.Close()
	if errors.Is(applyErr, migrate.ErrNoChange) {
		return nil
	}
	if applyErr != nil {
		return fmt.Errorf("migrate: %w", applyErr)
	}
	return nil
}
