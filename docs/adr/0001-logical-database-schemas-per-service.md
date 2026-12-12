# 0001. Logical database schemas per service

- Status: Accepted
- Date: 2026-12-12

## Context

Assemble is composed of services (accounts, stations, board) that can run either in a single process (`assemble all`) or as separate processes (see `compose.services.yaml`). The services persist their data in MySQL.

The deployment topology is a choice of the operator, not of the code. Depending on the environment, an operator may reasonably want either of the following:

- a single physical database (schema) shared by all services, which is the cheapest to run and is what a small deployment needs; or
- one physical database per service, which allows independent scaling, backup, access control and, eventually, relocation of a service onto its own database server.

If the code assumes either topology, the other becomes expensive or impossible. In particular, a service that reads or constrains another service's tables cannot be moved to a separate database without a rewrite, and two services that happen to use the same table name cannot share a database.

## Decision

Each service owns a **logical schema**: the set of tables, indexes, constraints and migration history that it defines in its own code. The application MUST work unchanged whether the logical schemas are deployed to separate physical databases or to a single one. This is achieved by the following rules.

1. **Ownership.** A logical schema belongs to exactly one service. Only that service reads or writes its tables.

2. **No cross-boundary access.** A service MUST NOT query another service's tables. This includes joins, subqueries, views, triggers, and foreign key constraints that reference a table in another logical schema. A service that needs data owned by another service obtains it through that service's API (in-process or over the network, as configured), or stores the minimum copy it needs, keyed by the other service's identifier.

3. **Prefixed names.** Every database object in a logical schema carries the service's prefix, so that logical schemas cannot collide inside a single physical database. This applies to tables, and to explicitly named indexes, constraints and other objects whose names are unique per database. The prefixes are `accounts_`, `stations_` and `board_`. A new service chooses a prefix that is unique among the services and states it in its store package documentation.

4. **Separate migration history.** Each service records its migration state in its own table, named `<prefix>_schema_migrations`, and applies only its own migrations. No service depends on the migration state, or the order of migration, of another. Running the migrations of all services against one database in any order, or each against its own database, produces the same result.

5. **One DSN per service.** Each service is configured with its own DSN (`ACCOUNTS_DB_DSN`, `STATIONS_DB_DSN`, `BOARD_DB_DSN`). Pointing several DSNs at the same database, or at different ones, is a deployment decision and requires no code change.

6. **Referential integrity across services is application-level.** Because the database cannot enforce relations across logical schemas, consistency between services is the responsibility of the application: the owning service validates references through its API on write, and readers tolerate a referenced record that has since changed or disappeared.

## Consequences

Positive:

- The same build can be deployed to one shared database or to one database per service. Moving a service to its own database is a configuration change.
- Services can be developed, migrated and tested in isolation. A service's tests need only its own schema.
- The boundaries that the services already have in code are also enforced in the data layer.

Negative:

- The database no longer guarantees integrity between services, and cross-service reads cost an API call or a stored copy instead of a join. Data that is displayed from another service (for example a creator's display name) is either fetched or denormalised.
- Prefixes make table names longer.

## Implementation

The code conforms as of #10:

- **Ownership and cross-boundary access (rules 1, 2 and 6).** The board stores the creator's accounts user id without a foreign key. It checks the user through the accounts API (`GET /v1/users`) when an item is created, and resolves display names through the same endpoint when it lists items. A creator that accounts no longer knows is listed with an empty name. The board finds accounts in-process in `assemble all`, and through `BOARD_ACCOUNTS_BASE_URL` when it runs on its own.
- **Prefixed names (rule 3).** Tables, named indexes and constraints carry `accounts_`, `stations_` or `board_`. Each store package states its prefix.
- **Separate migration history (rule 4).** The services record their state in `accounts_schema_migrations`, `stations_schema_migrations` and `board_schema_migrations`. No migration depends on another service's schema.
- **Existing databases.** Databases created before this decision upgrade in place on startup, in any order, and keep their rows. Accounts takes over its earlier `schema_migrations` table, and the board drops its old foreign key to `users`.

`tests/schemas_test.go` checks rules 2 to 4 against the real migrations: separate databases, one shared database in either order, and an upgraded pre-ADR database must all end with the same schema.
