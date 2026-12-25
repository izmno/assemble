-- Named agents owned by stations. name is stored trimmed and is unique
-- ignoring case via name_key. At most 100 rows are kept by the service.
-- stations_agent_lock serializes inserts so the limit and the unique name
-- stay correct under concurrency.
CREATE TABLE stations_agents (
    id CHAR(36) NOT NULL,
    name VARCHAR(80) NOT NULL,
    name_key VARCHAR(80) NOT NULL,
    instructions MEDIUMTEXT NOT NULL,
    revision INT NOT NULL,
    updated_at DATETIME(6) NOT NULL,
    PRIMARY KEY (id),
    UNIQUE KEY stations_agents_name_key (name_key)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_as_ci;

CREATE TABLE stations_agent_lock (
    id TINYINT NOT NULL,
    PRIMARY KEY (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

INSERT INTO stations_agent_lock (id) VALUES (1);
