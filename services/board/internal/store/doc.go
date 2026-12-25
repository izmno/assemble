// Package store is the MySQL persistence for board items, conversations,
// artifact versions, review decisions, and projects.
//
// The board prefix is board_ (ADR 0001). Every table, and every index and
// constraint the migrations name, starts with it, and migrations record
// their state in board_schema_migrations. The schema can share a database
// with other services or have one of its own. Rows keep an accounts user
// id without a foreign key; display names come from the accounts API. Each
// item has a station id, null while it is in the Inbox, and a status.
// Messages belong to an item and to one station, or to the Inbox when
// station id is null. An artifact version belongs to an item and a station,
// one row per version. A review decision belongs to one artifact version
// at one station, one row per decision. send_back stores the target station
// and marks current artifacts at later stations outdated. Recorded
// decisions are listed newest first, optionally by type and time.
// An edit of an item's text stores the previous title, description, and
// source and increments the item's revision. The description column holds
// more than 5,000 characters. An item's properties are named values, one
// row per key. A link is a depends_on or derived_from edge from one item
// to another, indexed from both ends. Deleting an item removes its links
// and writes item.changed for the other item. A flag is a notice on an item,
// at most one per item, kind, and source item. A new version at the same
// station or a send-back writes one on every item that depends on the
// changed item, in the same transaction. A project has a trimmed name,
// unique ignoring case, and an optional description. At most 100 projects
// are stored. Writes take board_project_lock so the limit and the unique
// name stay correct when two requests arrive together. An item may belong
// to one project. The item stores the project id; the current name is read
// from board_projects. Existing items have no project. A project may store
// free-text rules and a revision in board_project_rules. A project with no
// row there reads as empty rules at revision 0.
package store
