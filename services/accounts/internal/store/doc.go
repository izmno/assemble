// Package store is the MySQL persistence for accounts: sqlc queries,
// the identity and API key stores, and versioned migrations.
//
// The accounts prefix is accounts_ (ADR 0001). Every table, and every index
// and constraint the migrations name, starts with it, and migrations record
// their state in accounts_schema_migrations. The schema can share a database
// with other services or have one of its own.
package store
