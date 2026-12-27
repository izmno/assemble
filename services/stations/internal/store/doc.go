// Package store is the MySQL persistence for stations: sqlc queries,
// the line.Store adapter, and versioned migrations.
//
// The stations prefix is stations_ (ADR 0001). Every table, and every index
// and constraint the migrations name, starts with it, and migrations record
// their state in stations_schema_migrations. The schema can share a database
// with other services or have one of its own.
//
// Each successful configuration save inserts one stations_config_revisions
// row in that same transaction. A change to a station's effective builder
// text also inserts a revision with changed "builder". A removed station
// keeps those rows; history reads still report that the station is gone.
//
// builder.instructions is read from and written to the station's worker.
// Migration 000009 copies existing non-empty builder text onto new agents.
// Migration 000010 stores the named lines and associates every station
// with the first line, named Main line.
package store
