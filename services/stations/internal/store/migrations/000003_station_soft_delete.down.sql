DELETE c FROM station_configs AS c
INNER JOIN stations AS s ON s.id = c.station_id
WHERE s.deleted_at IS NOT NULL;

DELETE FROM stations WHERE deleted_at IS NOT NULL;

ALTER TABLE stations
    DROP INDEX stations_name_key,
    DROP INDEX stations_position,
    ADD UNIQUE KEY stations_name_key (name_key),
    ADD UNIQUE KEY stations_position (position);

ALTER TABLE stations
    DROP COLUMN active_name_key,
    DROP COLUMN active_position,
    DROP COLUMN deleted_at;
