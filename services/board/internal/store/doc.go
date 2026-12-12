// Package store is the MySQL persistence for board items, conversations,
// and artifact versions.
//
// The board prefix is board_ (ADR 0001). Every table, and every index and
// constraint the migrations name, starts with it, and migrations record
// their state in board_schema_migrations. The schema can share a database
// with other services or have one of its own. Rows keep an accounts user
// id without a foreign key; display names come from the accounts API. Each
// item has a station id, null while it is in the Inbox, and a status.
// Messages belong to an item and to one station, or to the Inbox when
// station id is null. An artifact version belongs to an item and a station,
// one row per version.
package store
