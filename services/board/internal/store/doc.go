// Package store is the MySQL persistence for board items.
//
// The schema is the board's alone (ADR 0001). It works in a database of its
// own or in one shared with other services, and migrations record their
// state in board_schema_migrations. Rows keep the creator's accounts user
// id without a foreign key; display names come from the accounts API.
package store
