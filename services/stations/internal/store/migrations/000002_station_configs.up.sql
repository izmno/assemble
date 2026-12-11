CREATE TABLE station_configs (
    station_id CHAR(36) NOT NULL,
    guidelines MEDIUMTEXT NOT NULL,
    builder_instructions MEDIUMTEXT NOT NULL,
    inspector_enabled TINYINT(1) NOT NULL,
    inspector_instructions MEDIUMTEXT NOT NULL,
    inspector_blocks_approval TINYINT(1) NOT NULL,
    send_back VARCHAR(32) NOT NULL,
    revision INT NOT NULL,
    updated_at DATETIME(6) NOT NULL,
    PRIMARY KEY (station_id),
    CONSTRAINT station_configs_station_fk FOREIGN KEY (station_id) REFERENCES stations (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
