-- ADR 0001: every stations object carries the stations_ prefix, so the
-- schema can share a database with the other services. One row is stored
-- for each successful configuration save.
CREATE TABLE stations_config_revisions (
    station_id CHAR(36) NOT NULL,
    revision INT NOT NULL,
    guidelines MEDIUMTEXT NOT NULL,
    builder_instructions MEDIUMTEXT NOT NULL,
    inspector_enabled TINYINT(1) NOT NULL,
    inspector_instructions MEDIUMTEXT NOT NULL,
    inspector_blocks_approval TINYINT(1) NOT NULL,
    send_back VARCHAR(32) NOT NULL,
    -- accounts user id, no cross-service FK
    saved_by VARCHAR(64) NULL,
    saved_at DATETIME(6) NOT NULL,
    -- comma-separated section names; empty when nothing changed
    changed VARCHAR(64) NOT NULL DEFAULT '',
    PRIMARY KEY (station_id, revision),
    CONSTRAINT stations_config_revisions_station_fk FOREIGN KEY (station_id) REFERENCES stations_stations (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

INSERT INTO stations_config_revisions (
    station_id,
    revision,
    guidelines,
    builder_instructions,
    inspector_enabled,
    inspector_instructions,
    inspector_blocks_approval,
    send_back,
    saved_by,
    saved_at,
    changed
)
SELECT
    station_id,
    revision,
    guidelines,
    builder_instructions,
    inspector_enabled,
    inspector_instructions,
    inspector_blocks_approval,
    send_back,
    NULL,
    updated_at,
    ''
FROM stations_station_configs;
