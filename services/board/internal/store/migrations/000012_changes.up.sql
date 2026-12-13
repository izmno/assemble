-- Ids of board writes, in commit order. expired_seq is the highest seq
-- retention has deleted, or 0. No foreign keys.
CREATE TABLE board_changes (
    seq BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    kind VARCHAR(32) NOT NULL,
    item_id CHAR(36) NOT NULL,
    station_id CHAR(36) NULL,
    created_at DATETIME(6) NOT NULL,
    PRIMARY KEY (seq),
    KEY board_changes_created (created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE board_change_log (
    id TINYINT NOT NULL,
    expired_seq BIGINT UNSIGNED NOT NULL,
    PRIMARY KEY (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

INSERT INTO board_change_log (id, expired_seq) VALUES (1, 0);
