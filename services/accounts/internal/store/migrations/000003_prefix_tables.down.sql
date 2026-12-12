ALTER TABLE accounts_sessions
    DROP FOREIGN KEY accounts_sessions_user_fk,
    RENAME INDEX accounts_sessions_user_id TO sessions_user_id,
    RENAME INDEX accounts_sessions_expires_at TO sessions_expires_at;

ALTER TABLE accounts_users
    RENAME INDEX accounts_users_issuer_subject TO users_issuer_subject;

RENAME TABLE accounts_users TO users, accounts_sessions TO sessions;

ALTER TABLE sessions
    ADD CONSTRAINT sessions_user_fk FOREIGN KEY (user_id) REFERENCES users (id);
