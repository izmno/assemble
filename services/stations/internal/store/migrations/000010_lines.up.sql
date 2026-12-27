-- Named assembly lines. Today's line is the first row, named Main line,
-- with a stable id. Every existing station is associated with that line
-- and keeps its id, order, and settings. is_first marks the first line so
-- list order does not depend on the name remaining "Main line".
-- stations_lines_lock serializes inserts so the 20-line limit and unique
-- names stay correct under concurrency.
CREATE TABLE stations_lines (
    id CHAR(36) NOT NULL,
    name VARCHAR(64) NOT NULL,
    name_key VARCHAR(255) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL,
    is_first TINYINT(1) NOT NULL,
    first_key TINYINT
        GENERATED ALWAYS AS (CASE WHEN is_first = 1 THEN 1 END) VIRTUAL,
    seq INT NOT NULL,
    created_at DATETIME(6) NOT NULL,
    PRIMARY KEY (id),
    UNIQUE KEY stations_lines_name_key (name_key),
    UNIQUE KEY stations_lines_one_first (first_key),
    UNIQUE KEY stations_lines_seq (seq)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

INSERT INTO stations_lines (id, name, name_key, is_first, seq, created_at)
VALUES (
    '6f1c2a90-4b8e-4d31-9c7a-1e5d8f0a2b46',
    'Main line',
    'main line',
    1,
    1,
    UTC_TIMESTAMP(6)
);

CREATE TABLE stations_lines_lock (
    id TINYINT NOT NULL,
    PRIMARY KEY (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

INSERT INTO stations_lines_lock (id) VALUES (1);

ALTER TABLE stations_stations
    ADD COLUMN line_id CHAR(36) NULL;

UPDATE stations_stations
SET line_id = '6f1c2a90-4b8e-4d31-9c7a-1e5d8f0a2b46';

ALTER TABLE stations_stations
    MODIFY COLUMN line_id CHAR(36) NOT NULL,
    ADD CONSTRAINT stations_stations_line_fk FOREIGN KEY (line_id) REFERENCES stations_lines (id);
