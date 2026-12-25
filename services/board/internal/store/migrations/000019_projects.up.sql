-- A project items can later belong to. name is stored trimmed and is unique
-- ignoring case. At most 100 rows are kept by the service. description is
-- null when the project has none. board_project_lock serializes writes so
-- the limit and the unique name stay correct under concurrency.
CREATE TABLE board_projects (
    id CHAR(36) NOT NULL,
    name VARCHAR(64) NOT NULL,
    description VARCHAR(500) NULL,
    created_at DATETIME(6) NOT NULL,
    PRIMARY KEY (id),
    UNIQUE KEY board_projects_name (name)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_as_ci;

CREATE TABLE board_project_lock (
    id TINYINT NOT NULL,
    PRIMARY KEY (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

INSERT INTO board_project_lock (id) VALUES (1);
