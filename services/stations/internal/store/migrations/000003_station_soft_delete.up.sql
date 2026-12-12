-- Removed stations stay in the table. Name and position are unique only
-- while deleted_at is null, so a removed station frees both.
ALTER TABLE stations
    ADD COLUMN deleted_at DATETIME(6) NULL,
    ADD COLUMN active_name_key VARCHAR(255) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin
        GENERATED ALWAYS AS (CASE WHEN deleted_at IS NULL THEN name_key END) VIRTUAL,
    ADD COLUMN active_position INT
        GENERATED ALWAYS AS (CASE WHEN deleted_at IS NULL THEN position END) VIRTUAL,
    DROP INDEX stations_name_key,
    DROP INDEX stations_position,
    ADD UNIQUE KEY stations_name_key (active_name_key),
    ADD UNIQUE KEY stations_position (active_position);
