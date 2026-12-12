-- ADR 0001: every accounts object carries the accounts_ prefix, so the
-- schema can share a database with the other services. RENAME TABLE keeps
-- the rows, and foreign keys that point at users follow it.
RENAME TABLE users TO accounts_users, sessions TO accounts_sessions;

ALTER TABLE accounts_users
    RENAME INDEX users_issuer_subject TO accounts_users_issuer_subject;

-- Foreign key names are unique per database and cannot be renamed in place,
-- so the constraint is dropped and added again under the new name.
ALTER TABLE accounts_sessions
    DROP FOREIGN KEY sessions_user_fk,
    RENAME INDEX sessions_user_id TO accounts_sessions_user_id,
    RENAME INDEX sessions_expires_at TO accounts_sessions_expires_at;

ALTER TABLE accounts_sessions
    ADD CONSTRAINT accounts_sessions_user_fk FOREIGN KEY (user_id) REFERENCES accounts_users (id);
