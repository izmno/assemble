-- ADR 0001: the board_ prefix lets this table share a database.
-- One row per artifact version. created_by is an accounts user id and
-- has no foreign key across services.
CREATE TABLE board_artifacts (
    id CHAR(36) NOT NULL,
    item_id CHAR(36) NOT NULL,
    station_id CHAR(36) NOT NULL,
    version INT UNSIGNED NOT NULL,
    type VARCHAR(16) NOT NULL DEFAULT 'text',
    status VARCHAR(16) NOT NULL,
    content MEDIUMTEXT NOT NULL,
    note VARCHAR(2000) NULL,
    created_by CHAR(36) NOT NULL,
    created_at DATETIME(6) NOT NULL,
    seq BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    PRIMARY KEY (id),
    UNIQUE KEY board_artifacts_seq (seq),
    UNIQUE KEY board_artifacts_version (item_id, station_id, version),
    KEY board_artifacts_current (item_id, station_id, status),
    CONSTRAINT board_artifacts_item_fk FOREIGN KEY (item_id) REFERENCES board_items (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
