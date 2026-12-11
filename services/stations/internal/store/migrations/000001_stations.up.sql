CREATE TABLE line_lock (
    id TINYINT NOT NULL,
    PRIMARY KEY (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

INSERT INTO line_lock (id) VALUES (1);

CREATE TABLE stations (
    id CHAR(36) NOT NULL,
    name VARCHAR(64) NOT NULL,
    -- Case-folded key so a unique index rejects names that differ only by letter case.
    name_key VARCHAR(255) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL,
    artifact VARCHAR(64) NOT NULL,
    position INT NOT NULL,
    created_at DATETIME(6) NOT NULL,
    PRIMARY KEY (id),
    UNIQUE KEY stations_name_key (name_key),
    UNIQUE KEY stations_position (position)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
