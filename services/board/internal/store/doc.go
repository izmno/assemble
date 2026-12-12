// Package store is the MySQL persistence for board items.
//
// Migrations live in their own table, board_schema_migrations, so they can
// share a database with accounts. The items table still references users,
// so apply the accounts migrations before these. Rows keep the creator's
// user id only; display names come from the accounts API.
package store
