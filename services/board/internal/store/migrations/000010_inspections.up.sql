-- ADR 0001: the board_ prefix lets this table share a database.
-- One active inspection per inspector and artifact version. created_by is
-- an accounts user id and has no foreign key across services. A replaced
-- inspection keeps its row with superseded_at set.
CREATE TABLE board_inspections (
    id CHAR(36) NOT NULL,
    item_id CHAR(36) NOT NULL,
    station_id CHAR(36) NOT NULL,
    artifact_version INT UNSIGNED NOT NULL,
    created_by CHAR(36) NOT NULL,
    kind VARCHAR(16) NOT NULL,
    verdict VARCHAR(16) NOT NULL,
    findings JSON NOT NULL,
    major_findings SMALLINT UNSIGNED NOT NULL,
    summary VARCHAR(2000) NULL,
    created_at DATETIME(6) NOT NULL,
    superseded_at DATETIME(6) NULL,
    seq BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    PRIMARY KEY (id),
    UNIQUE KEY board_inspections_seq (seq),
    KEY board_inspections_version (item_id, station_id, artifact_version, superseded_at),
    CONSTRAINT board_inspections_item_fk FOREIGN KEY (item_id) REFERENCES board_items (id),
    CONSTRAINT board_inspections_artifact_fk FOREIGN KEY (item_id, station_id, artifact_version)
        REFERENCES board_artifacts (item_id, station_id, version)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- Repeated in 000011 so a database that already applied this file still gains it.
CREATE TABLE IF NOT EXISTS board_claims (
    item_id CHAR(36) NOT NULL,
    station_id CHAR(36) NOT NULL,
    role VARCHAR(16) NOT NULL,
    claimed_by CHAR(36) NOT NULL,
    claimed_at DATETIME(6) NOT NULL,
    expires_at DATETIME(6) NOT NULL,
    PRIMARY KEY (item_id),
    CONSTRAINT board_claims_item_fk FOREIGN KEY (item_id) REFERENCES board_items (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
