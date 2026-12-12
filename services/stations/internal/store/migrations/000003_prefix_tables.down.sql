ALTER TABLE stations_station_configs
    DROP FOREIGN KEY stations_station_configs_station_fk;

RENAME TABLE
    stations_line_lock TO line_lock,
    stations_stations TO stations,
    stations_station_configs TO station_configs;

ALTER TABLE station_configs
    ADD CONSTRAINT station_configs_station_fk FOREIGN KEY (station_id) REFERENCES stations (id);
