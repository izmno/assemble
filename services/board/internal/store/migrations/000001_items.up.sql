-- Databases migrated before ADR 0001 also got
--   CONSTRAINT items_user_fk FOREIGN KEY (created_by) REFERENCES users (id)
-- here. 000002 removes it from those, so both end up with the same schema.
CREATE TABLE items (
    id CHAR(36) NOT NULL,
    title VARCHAR(200) NOT NULL,
    description VARCHAR(5000) NULL,
    source TEXT NULL,
    created_by CHAR(36) NOT NULL,
    created_at DATETIME(6) NOT NULL,
    seq BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    PRIMARY KEY (id),
    UNIQUE KEY items_seq (seq),
    KEY items_recent (created_at, seq)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
