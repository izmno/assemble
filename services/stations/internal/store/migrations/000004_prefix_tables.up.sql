-- ADR 0001: every stations object carries the stations_ prefix, so the
-- schema can share a database with the other services. RENAME TABLE keeps
-- the rows. The indexes stations_name_key and stations_position already
-- carry the prefix.
RENAME TABLE
    line_lock TO stations_line_lock,
    stations TO stations_stations,
    station_configs TO stations_station_configs;

-- Foreign key names are unique per database and cannot be renamed in place,
-- so the constraint is dropped and added again under the new name.
ALTER TABLE stations_station_configs
    DROP FOREIGN KEY station_configs_station_fk;

ALTER TABLE stations_station_configs
    ADD CONSTRAINT stations_station_configs_station_fk FOREIGN KEY (station_id) REFERENCES stations_stations (id);
