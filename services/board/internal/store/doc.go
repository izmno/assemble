// Package store is the MySQL persistence for board items.
//
// Migrations live in their own table, board_schema_migrations, so they can
// share a database with accounts. The items table references users, and
// lists join users so the display name is current at read time. Apply the
// accounts migrations before these.
package store
