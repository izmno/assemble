package store

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"sort"
	"testing"
	"time"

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

// reset drops every accounts table and migrates from scratch.
func reset(t *testing.T) *sql.DB {
	t.Helper()
	db, err := Open(testDSN)
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`DROP TABLE IF EXISTS sessions`,
		`DROP TABLE IF EXISTS users`,
		`DROP TABLE IF EXISTS schema_migrations`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			_ = db.Close()
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(testDSN); err != nil {
		t.Fatal(err)
	}
	db, err = Open(testDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}
