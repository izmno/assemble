-- Artifact types. name is stored trimmed and is unique ignoring case.
-- utf8mb4_0900_as_ci keeps accents apart, so cafe and café differ.
-- The built-in markdown type has a fixed id and no creator.
CREATE TABLE artifacts_types (
    id CHAR(36) NOT NULL,
    name VARCHAR(64) NOT NULL,
    kind VARCHAR(32) NOT NULL,
    version INT NOT NULL,
    media_type VARCHAR(64) NOT NULL,
    max_bytes BIGINT NULL,
    created_by VARCHAR(64) NULL,
    created_at DATETIME(6) NOT NULL,
    PRIMARY KEY (id),
    UNIQUE KEY artifacts_types_name (name)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_as_ci;

INSERT INTO artifacts_types (
    id, name, kind, version, media_type, max_bytes, created_by, created_at
) VALUES (
    '00000000-0000-4000-8000-000000000001',
    'markdown',
    'markdown',
    1,
    'text/markdown',
    NULL,
    NULL,
    '2026-12-25 00:00:00.000000'
);
