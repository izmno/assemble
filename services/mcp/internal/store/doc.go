// Package store is the MySQL persistence for MCP connection records.
//
// The prefix is mcp_ (ADR 0001). Every table and named index starts with
// it, and migrations record their state in mcp_schema_migrations. Rows keep
// an accounts user id without a foreign key.
package store
