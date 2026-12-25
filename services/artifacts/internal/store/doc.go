// Package store is the MySQL persistence for artifacts.
//
// The artifacts prefix is artifacts_ (ADR 0001). Migrations record their
// state in artifacts_schema_migrations. The schema can share a database
// with other services or have one of its own.
package store
