// Package store is the MySQL persistence for board items.
//
// The board prefix is board_ (ADR 0001). Every table, and every index and
// constraint the migrations name, starts with it, and migrations record
// their state in board_schema_migrations. The schema can share a database
// with other services or have one of its own. Rows keep the creator's
// accounts user id without a foreign key; display names come from the
// accounts API. Each item has a station id, null while it is in the Inbox,
// and a status.
package store
