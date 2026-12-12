package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	gomysql "github.com/go-sql-driver/mysql"
	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/testcontainers/testcontainers-go/modules/mysql"

	"github.com/Izmno/assemble/services/accounts/internal/identity" // pragma: allowlist secret
)

var testDSN string

func TestMain(m *testing.M) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	mysqlC, err := mysql.Run(ctx, "mysql:8.4",
		mysql.WithDatabase("assemble"),
		mysql.WithUsername("assemble"),
		mysql.WithPassword("assemble"),
	)
	if err != nil {
		fmt.Fprintf(os.Stderr, "mysql: %v\n", err)
		os.Exit(1)
	}
	testDSN, err = mysqlC.ConnectionString(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "dsn: %v\n", err)
		_ = mysqlC.Terminate(context.Background())
		os.Exit(1)
	}
	code := m.Run()
	_ = mysqlC.Terminate(context.Background())
	os.Exit(code)
}

func TestMySQLFindUsers(t *testing.T) {
	db := reset(t)
	svc := identity.New(NewMySQL(db), time.Hour)
	ctx := context.Background()
	var ids []string
	for _, name := range []string{"ada", "grace", "edsger"} {
		u, _, err := svc.Login(ctx, identity.Identity{
			Issuer: "https://idp.example", Subject: name, Email: name + "@example.com", DisplayName: name,
		})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, u.ID)
	}
	got, err := svc.Users(ctx, []string{ids[2], "00000000-0000-4000-8000-000000000000", ids[0], ids[0]})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, u := range got {
		names = append(names, u.DisplayName)
	}
	sort.Strings(names)
	if len(names) != 2 || names[0] != "ada" || names[1] != "edsger" {
		t.Fatalf("names %v", names)
	}
}

func TestMigrateRecordsHistoryUnderPrefix(t *testing.T) {
	db := reset(t)
	if err := Migrate(testDSN); err != nil {
		t.Fatalf("second migrate: %v", err)
	}
	if v := version(t, db, migrationsTable); v != latestVersion(t) {
		t.Fatalf("version %d", v)
	}
	if tableExists(t, db, legacyMigrationsTable) {
		t.Fatal("migrate wrote schema_migrations")
	}
}

func TestMigrateDownAndUpAgain(t *testing.T) {
	db := reset(t)
	src, err := iofs.New(migrations, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	m, err := migrate.NewWithSourceInstance("iofs", src, "mysql://"+multiStatementDSN(t)+"&x-migrations-table="+migrationsTable)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Down(); err != nil {
		t.Fatal(err)
	}
	_, _ = m.Close()
	for _, table := range []string{"users", "sessions", "accounts_users", "accounts_sessions", "accounts_api_keys"} {
		if tableExists(t, db, table) {
			t.Fatalf("%s left after down", table)
		}
	}
	if err := Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	if v := version(t, db, migrationsTable); v != latestVersion(t) {
		t.Fatalf("version %d", v)
	}
}

func TestMigrateAdoptsLegacyHistory(t *testing.T) {
	db := empty(t)
	// A database migrated before ADR 0001: version 2 recorded in
	// schema_migrations, with a user and a session in it.
	legacyMigrate(t, 2)
	if _, err := db.Exec(`
		INSERT INTO users (id, issuer, subject, email, display_name, created_at, updated_at, last_login_at)
		VALUES ('user-ada', 'https://idp.example', 'ada', 'ada@example.com', 'Ada', NOW(6), NOW(6), NOW(6))`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`
		INSERT INTO sessions (id, user_id, expires_at, created_at)
		VALUES ('session-1', 'user-ada', NOW(6) + INTERVAL 1 DAY, NOW(6))`); err != nil {
		t.Fatal(err)
	}

	if err := Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	if tableExists(t, db, legacyMigrationsTable) {
		t.Fatal("schema_migrations is still there")
	}
	if v := version(t, db, migrationsTable); v != latestVersion(t) {
		t.Fatalf("version %d", v)
	}
	user, sess, err := identity.New(NewMySQL(db), time.Hour).Authenticate(context.Background(), "session-1")
	if err != nil {
		t.Fatal(err)
	}
	if user.ID != "user-ada" || user.DisplayName != "Ada" || sess.UserID != "user-ada" {
		t.Fatalf("user %+v session %+v", user, sess)
	}
}

func TestMigrateLeavesForeignSchemaMigrations(t *testing.T) {
	db := empty(t)
	// Some other tool's history table, without accounts tables next to it.
	if _, err := db.Exec(`CREATE TABLE schema_migrations (version BIGINT NOT NULL, dirty BOOLEAN NOT NULL, PRIMARY KEY (version))`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO schema_migrations (version, dirty) VALUES (42, false)`); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	if v := version(t, db, legacyMigrationsTable); v != 42 {
		t.Fatalf("foreign version %d", v)
	}
	if v := version(t, db, migrationsTable); v != latestVersion(t) {
		t.Fatalf("version %d", v)
	}
}

// empty drops every table in the test database.
func empty(t *testing.T) *sql.DB {
	t.Helper()
	db, err := Open(testDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	rows, err := db.Query(`SELECT table_name FROM information_schema.tables WHERE table_schema = DATABASE()`)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		names = append(names, "`"+name+"`")
	}
	_ = rows.Close()
	if len(names) == 0 {
		return db
	}
	// One connection, so the session variable applies to the drop.
	conn, err := db.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	for _, stmt := range []string{
		`SET FOREIGN_KEY_CHECKS = 0`,
		`DROP TABLE ` + strings.Join(names, ", "),
		`SET FOREIGN_KEY_CHECKS = 1`,
	} {
		if _, err := conn.ExecContext(context.Background(), stmt); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

// legacyMigrate applies the migrations up to version the way accounts did
// before ADR 0001, recording them in schema_migrations.
func legacyMigrate(t *testing.T, version uint) {
	t.Helper()
	src, err := iofs.New(migrations, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	m, err := migrate.NewWithSourceInstance("iofs", src, "mysql://"+multiStatementDSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = m.Close() }()
	if err := m.Migrate(version); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		t.Fatal(err)
	}
}

func multiStatementDSN(t *testing.T) string {
	t.Helper()
	cfg, err := gomysql.ParseDSN(testDSN)
	if err != nil {
		t.Fatal(err)
	}
	cfg.MultiStatements = true
	return cfg.FormatDSN()
}

func version(t *testing.T, db *sql.DB, table string) int {
	t.Helper()
	var v int
	var dirty bool
	if err := db.QueryRow(`SELECT version, dirty FROM `+table).Scan(&v, &dirty); err != nil {
		t.Fatalf("%s: %v", table, err)
	}
	if dirty {
		t.Fatalf("%s is dirty at %d", table, v)
	}
	return v
}

func latestVersion(t *testing.T) int {
	t.Helper()
	names, err := fs.Glob(migrations, "migrations/*.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	latest := 0
	for _, name := range names {
		n, err := strconv.Atoi(strings.SplitN(strings.TrimPrefix(name, "migrations/"), "_", 2)[0])
		if err != nil {
			t.Fatal(err)
		}
		latest = max(latest, n)
	}
	return latest
}

func tableExists(t *testing.T, db *sql.DB, table string) bool {
	t.Helper()
	var n int
	if err := db.QueryRow(`
		SELECT COUNT(*) FROM information_schema.tables
		WHERE table_schema = DATABASE() AND table_name = ?`, table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n > 0
}

// reset drops every table and migrates from scratch.
func reset(t *testing.T) *sql.DB {
	t.Helper()
	db := empty(t)
	if err := Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	return db
}
