-- Immutable artifact versions. Bytes live in the bucket under object_key.
-- This change stores version 1 of each artifact. Later versions use the
-- same table. Facts stay readable when the bucket is down.
CREATE TABLE artifacts_versions (
    artifact_id CHAR(36) NOT NULL,
    version INT NOT NULL,
    type_id CHAR(36) NOT NULL,
    type_version INT NOT NULL,
    media_type VARCHAR(64) NOT NULL,
    size_bytes BIGINT NOT NULL,
    sha256 CHAR(64) NOT NULL,
    object_key VARCHAR(255) NOT NULL,
    created_by VARCHAR(64) NOT NULL,
    created_at DATETIME(6) NOT NULL,
    PRIMARY KEY (artifact_id, version),
    UNIQUE KEY artifacts_versions_object_key (object_key)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
