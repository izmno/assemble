-- ADR 0001: the board_ prefix lets this table share a database.
-- One row per decision. decided_by is an accounts user id and
-- has no foreign key across services.
CREATE TABLE board_decisions (
    id CHAR(36) NOT NULL,
    item_id CHAR(36) NOT NULL,
    station_id CHAR(36) NOT NULL,
    artifact_version INT UNSIGNED NOT NULL,
    decision VARCHAR(16) NOT NULL,
    comment VARCHAR(2000) NULL,
    decided_by CHAR(36) NOT NULL,
    created_at DATETIME(6) NOT NULL,
    seq BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    PRIMARY KEY (id),
    UNIQUE KEY board_decisions_seq (seq),
    UNIQUE KEY board_decisions_version (item_id, station_id, artifact_version),
    CONSTRAINT board_decisions_item_fk FOREIGN KEY (item_id) REFERENCES board_items (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
