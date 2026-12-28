ALTER TABLE stations_stations
    DROP FOREIGN KEY stations_stations_line_fk;

ALTER TABLE stations_stations
    DROP INDEX stations_name_key,
    DROP INDEX stations_position,
    ADD UNIQUE KEY stations_name_key (active_name_key),
    ADD UNIQUE KEY stations_position (active_position);

ALTER TABLE stations_stations
    ADD CONSTRAINT stations_stations_line_fk FOREIGN KEY (line_id) REFERENCES stations_lines (id);
