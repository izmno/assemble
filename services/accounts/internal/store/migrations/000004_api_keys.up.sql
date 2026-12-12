CREATE TABLE accounts_api_keys (
    id CHAR(36) NOT NULL,
    user_id CHAR(36) NOT NULL,
    name VARCHAR(64) NOT NULL,
    prefix CHAR(8) NOT NULL,
    key_hash CHAR(64) NOT NULL,
    created_at DATETIME(6) NOT NULL,
    expires_at DATETIME(6) NOT NULL,
    last_used_at DATETIME(6) NULL,
    deleted_at DATETIME(6) NULL,
    PRIMARY KEY (id),
    UNIQUE KEY accounts_api_keys_key_hash_uq (key_hash),
    KEY accounts_api_keys_user_deleted_created (user_id, deleted_at, created_at),
    CONSTRAINT accounts_api_keys_user_fk FOREIGN KEY (user_id) REFERENCES accounts_users (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
