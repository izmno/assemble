package tests

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	gomysql "github.com/go-sql-driver/mysql"
	"github.com/testcontainers/testcontainers-go/modules/mysql"

	"github.com/Izmno/assemble/services/accounts"  // pragma: allowlist secret
	"github.com/Izmno/assemble/services/artifacts" // pragma: allowlist secret
	"github.com/Izmno/assemble/services/board"     // pragma: allowlist secret
	"github.com/Izmno/assemble/services/stations"  // pragma: allowlist secret
)

// service is one logical schema: who owns it, its prefix, and how to migrate it.
type service struct {
	name    string
	prefix  string
	env     string
	migrate func() error
}

var services = []service{
	{"accounts", "accounts_", "ACCOUNTS_DB_DSN", accounts.Migrate},
	{"stations", "stations_", "STATIONS_DB_DSN", stations.Migrate},
	{"board", "board_", "BOARD_DB_DSN", board.Migrate},
	{"artifacts", "artifacts_", "ARTIFACTS_DB_DSN", artifacts.Migrate},
}

// TestLogicalSchemas checks ADR 0001 against the real migrations. Each
// service migrates into a database of its own, or into one database shared
// with the others in any order, and both give the same schema. A shared
// database created before the ADR upgrades to that schema too, and keeps its
// rows.
func TestLogicalSchemas(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
	defer cancel()
	mysqlC, err := mysql.Run(ctx, "mysql:8.4",
		mysql.WithDatabase("assemble"),
		mysql.WithUsername("root"),
		mysql.WithPassword("root"),
	)
	if err != nil {
		t.Fatalf("mysql: %v", err)
	}
	t.Cleanup(func() { _ = mysqlC.Terminate(context.Background()) })
	baseDSN, err := mysqlC.ConnectionString(ctx)
	if err != nil {
		t.Fatal(err)
	}
	admin := open(t, baseDSN)

	// newDB creates an empty database and returns a DSN for it.
	newDB := func(t *testing.T, name string) string {
		t.Helper()
		if _, err := admin.ExecContext(ctx, "CREATE DATABASE `"+name+"` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci"); err != nil {
			t.Fatal(err)
		}
		cfg, err := gomysql.ParseDSN(baseDSN)
		if err != nil {
			t.Fatal(err)
		}
		cfg.DBName = name
		return cfg.FormatDSN()
	}
	migrate := func(t *testing.T, s service, dsn string) {
		t.Helper()
		t.Setenv(s.env, dsn)
		if s.name == "artifacts" {
			t.Setenv("ARTIFACTS_S3_ENDPOINT", "http://s3.example.com")
			t.Setenv("ARTIFACTS_S3_BUCKET", "assemble-artifacts")
			t.Setenv("ARTIFACTS_S3_ACCESS_KEY", "assemble")
			t.Setenv("ARTIFACTS_S3_SECRET_KEY", "assemble-dev-secret")
		}
		if err := s.migrate(); err != nil {
			t.Fatalf("%s migrate: %v", s.name, err)
		}
	}
	reversed := make([]service, len(services))
	for i, s := range services {
		reversed[len(services)-1-i] = s
	}

	// One database per service.
	var separate []string
	for _, s := range services {
		dsn := newDB(t, "only_"+s.name)
		migrate(t, s, dsn)
		desc := describe(t, open(t, dsn))
		for _, line := range desc {
			if prefix := ownerPrefix(line); prefix != s.prefix {
				t.Fatalf("%s created an object outside its prefix: %s", s.name, line)
			}
		}
		separate = append(separate, desc...)
	}
	sort.Strings(separate)
	want := strings.Join(separate, "\n")

	// One shared database, in startup order and in reverse, twice over.
	for _, order := range []struct {
		name string
		list []service
	}{{"shared_startup_order", services}, {"shared_reverse_order", reversed}} {
		t.Run(order.name, func(t *testing.T) {
			dsn := newDB(t, order.name)
			for range 2 {
				for _, s := range order.list {
					migrate(t, s, dsn)
				}
			}
			db := open(t, dsn)
			if got := strings.Join(describe(t, db), "\n"); got != want {
				t.Fatalf("shared schema differs from the separate ones\n got:\n%s\nwant:\n%s", got, want)
			}
			checkNoCrossReferences(t, db)
		})
	}

	// A shared database as the services left it before ADR 0001.
	for _, order := range []struct {
		name string
		list []service
	}{{"legacy_startup_order", services}, {"legacy_reverse_order", reversed}} {
		t.Run(order.name, func(t *testing.T) {
			dsn := newDB(t, order.name)
			db := open(t, dsn)
			for _, stmt := range legacySchema {
				if _, err := db.ExecContext(ctx, stmt); err != nil {
					t.Fatalf("%v\n%s", err, stmt)
				}
			}
			for _, s := range order.list {
				migrate(t, s, dsn)
			}
			if got := strings.Join(describe(t, db), "\n"); got != want {
				t.Fatalf("upgraded schema differs from a new one\n got:\n%s\nwant:\n%s", got, want)
			}
			checkNoCrossReferences(t, db)
			checkLegacyRows(ctx, t, db)
		})
	}
}

func open(t *testing.T, dsn string) *sql.DB {
	t.Helper()
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// describe lists the tables, columns, indexes, foreign keys and recorded
// migration versions of the database, one sorted line each. Each line starts
// with the table it belongs to.
func describe(t *testing.T, db *sql.DB) []string {
	t.Helper()
	var out []string
	add := func(query string, format func(cols []string) string) {
		rows, err := db.Query(query)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		names, err := rows.Columns()
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			vals := make([]sql.NullString, len(names))
			ptrs := make([]any, len(names))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				t.Fatal(err)
			}
			cols := make([]string, len(vals))
			for i, v := range vals {
				cols[i] = v.String
			}
			out = append(out, format(cols))
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
	}
	add(`SELECT table_name, column_name, column_type, is_nullable, IFNULL(collation_name, '')
		FROM information_schema.columns WHERE table_schema = DATABASE()`,
		func(c []string) string {
			return fmt.Sprintf("%s column %s %s null=%s %s", c[0], c[1], c[2], c[3], c[4])
		})
	add(`SELECT table_name, index_name, non_unique, GROUP_CONCAT(column_name ORDER BY seq_in_index)
		FROM information_schema.statistics WHERE table_schema = DATABASE()
		GROUP BY table_name, index_name, non_unique`,
		func(c []string) string { return fmt.Sprintf("%s index %s non_unique=%s (%s)", c[0], c[1], c[2], c[3]) })
	add(`SELECT table_name, constraint_name, referenced_table_name
		FROM information_schema.referential_constraints WHERE constraint_schema = DATABASE()`,
		func(c []string) string { return fmt.Sprintf("%s foreign key %s -> %s", c[0], c[1], c[2]) })
	tables := map[string]bool{}
	for _, line := range out {
		tables[strings.Fields(line)[0]] = true
	}
	for table := range tables {
		if !strings.HasSuffix(table, "_schema_migrations") {
			continue
		}
		var version int
		var dirty bool
		if err := db.QueryRow("SELECT version, dirty FROM `"+table+"`").Scan(&version, &dirty); err != nil {
			t.Fatalf("%s: %v", table, err)
		}
		out = append(out, fmt.Sprintf("%s version %d dirty=%v", table, version, dirty))
	}
	sort.Strings(out)
	return out
}

// ownerPrefix returns the prefix of the service that owns the object a
// describe line is about, or "" when no single service owns it. The table,
// a named index, and both ends of a foreign key must all carry the prefix.
func ownerPrefix(line string) string {
	fields := strings.Fields(line)
	names := []string{fields[0]}
	switch fields[1] {
	case "index": // <table> index <name> ...
		if fields[2] != "PRIMARY" {
			names = append(names, fields[2])
		}
	case "foreign": // <table> foreign key <name> -> <referenced table>
		names = append(names, fields[3], fields[5])
	}
	for _, s := range services {
		owned := true
		for _, name := range names {
			owned = owned && strings.HasPrefix(name, s.prefix)
		}
		if owned {
			return s.prefix
		}
	}
	return ""
}

// checkNoCrossReferences fails when a foreign key joins two services, or when
// an object carries no service's prefix.
func checkNoCrossReferences(t *testing.T, db *sql.DB) {
	t.Helper()
	for _, line := range describe(t, db) {
		if ownerPrefix(line) == "" {
			t.Fatalf("object outside every service's prefix: %s", line)
		}
	}
}

// legacySchema is a shared database as accounts, stations and the board
// left it before ADR 0001, with one row of each kind. It is the old
// migrations' DDL, unchanged.
var legacySchema = []string{
	`CREATE TABLE users (
		id CHAR(36) NOT NULL,
		issuer VARCHAR(255) NOT NULL,
		subject VARCHAR(255) NOT NULL,
		email VARCHAR(320) NOT NULL,
		display_name VARCHAR(255) NOT NULL,
		avatar_url VARCHAR(2048) NULL,
		created_at DATETIME(6) NOT NULL,
		updated_at DATETIME(6) NOT NULL,
		last_login_at DATETIME(6) NOT NULL,
		PRIMARY KEY (id),
		UNIQUE KEY users_issuer_subject (issuer, subject)
	) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`,
	`CREATE TABLE sessions (
		id CHAR(36) NOT NULL,
		user_id CHAR(36) NOT NULL,
		expires_at DATETIME(6) NOT NULL,
		created_at DATETIME(6) NOT NULL,
		PRIMARY KEY (id),
		KEY sessions_user_id (user_id),
		KEY sessions_expires_at (expires_at),
		CONSTRAINT sessions_user_fk FOREIGN KEY (user_id) REFERENCES users (id)
	) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`,
	`CREATE TABLE schema_migrations (version BIGINT NOT NULL, dirty BOOLEAN NOT NULL, PRIMARY KEY (version))`,
	`INSERT INTO schema_migrations VALUES (2, false)`,

	`CREATE TABLE line_lock (
		id TINYINT NOT NULL,
		PRIMARY KEY (id)
	) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`,
	`INSERT INTO line_lock (id) VALUES (1)`,
	`CREATE TABLE stations (
		id CHAR(36) NOT NULL,
		name VARCHAR(64) NOT NULL,
		name_key VARCHAR(255) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL,
		artifact VARCHAR(64) NOT NULL,
		position INT NOT NULL,
		created_at DATETIME(6) NOT NULL,
		PRIMARY KEY (id),
		UNIQUE KEY stations_name_key (name_key),
		UNIQUE KEY stations_position (position)
	) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`,
	`CREATE TABLE station_configs (
		station_id CHAR(36) NOT NULL,
		guidelines MEDIUMTEXT NOT NULL,
		builder_instructions MEDIUMTEXT NOT NULL,
		inspector_enabled TINYINT(1) NOT NULL,
		inspector_instructions MEDIUMTEXT NOT NULL,
		inspector_blocks_approval TINYINT(1) NOT NULL,
		send_back VARCHAR(32) NOT NULL,
		revision INT NOT NULL,
		updated_at DATETIME(6) NOT NULL,
		PRIMARY KEY (station_id),
		CONSTRAINT station_configs_station_fk FOREIGN KEY (station_id) REFERENCES stations (id)
	) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`,
	`CREATE TABLE stations_schema_migrations (version BIGINT NOT NULL, dirty BOOLEAN NOT NULL, PRIMARY KEY (version))`,
	`INSERT INTO stations_schema_migrations VALUES (2, false)`,

	`CREATE TABLE items (
		id CHAR(36) NOT NULL,
		title VARCHAR(200) NOT NULL,
		description VARCHAR(5000) NULL,
		source TEXT NULL,
		created_by CHAR(36) NOT NULL,
		created_at DATETIME(6) NOT NULL,
		seq BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
		PRIMARY KEY (id),
		UNIQUE KEY items_seq (seq),
		KEY items_recent (created_at, seq),
		CONSTRAINT items_user_fk FOREIGN KEY (created_by) REFERENCES users (id)
	) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`,
	`CREATE TABLE board_schema_migrations (version BIGINT NOT NULL, dirty BOOLEAN NOT NULL, PRIMARY KEY (version))`,
	`INSERT INTO board_schema_migrations VALUES (1, false)`,

	`INSERT INTO users VALUES ('user-ada', 'https://idp.example', 'ada', 'ada@example.com', 'Ada', NULL,
		'2026-12-01 10:00:00', '2026-12-01 10:00:00', '2026-12-01 10:00:00')`,
	`INSERT INTO sessions VALUES ('session-1', 'user-ada', '2027-01-01 00:00:00', '2026-12-01 10:00:00')`,
	`INSERT INTO stations VALUES ('station-1', 'Spec', 'spec', 'Spec page', 1, '2026-12-01 10:00:00')`,
	`INSERT INTO station_configs VALUES ('station-1', 'Be brief', 'Draft', 1, 'Check', 0, 'any_earlier', 3, '2026-12-01 10:00:00')`,
	`INSERT INTO items (id, title, created_by, created_at) VALUES ('item-1', 'Dark mode', 'user-ada', '2026-12-01 10:00:00')`,
}

// checkLegacyRows fails unless every row legacySchema inserted is still
// there under the new table names.
func checkLegacyRows(ctx context.Context, t *testing.T, db *sql.DB) {
	t.Helper()
	for query, want := range map[string]string{
		`SELECT display_name FROM accounts_users WHERE id = 'user-ada'`:                  "Ada",
		`SELECT user_id FROM accounts_sessions WHERE id = 'session-1'`:                   "user-ada",
		`SELECT CAST(COUNT(*) AS CHAR) FROM stations_line_lock`:                          "1",
		`SELECT name FROM stations_stations WHERE id = 'station-1'`:                      "Spec",
		`SELECT guidelines FROM stations_station_configs WHERE station_id = 'station-1'`: "Be brief",
		`SELECT created_by FROM board_items WHERE id = 'item-1'`:                         "user-ada",
	} {
		var got string
		if err := db.QueryRowContext(ctx, query).Scan(&got); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		if got != want {
			t.Fatalf("%s = %q, want %q", query, got, want)
		}
	}
}
