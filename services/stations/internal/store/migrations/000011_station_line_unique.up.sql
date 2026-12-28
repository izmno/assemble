-- Names and positions are unique on each line. A removed station still
-- frees both, so a later station on that line can reuse the name and
-- the position. The foreign key is dropped while the unique keys change
-- because InnoDB may use those keys for the line_id constraint.
ALTER TABLE stations_stations
    DROP FOREIGN KEY stations_stations_line_fk;

ALTER TABLE stations_stations
    DROP INDEX stations_name_key,
    DROP INDEX stations_position,
    ADD UNIQUE KEY stations_name_key (line_id, active_name_key),
    ADD UNIQUE KEY stations_position (line_id, active_position);

ALTER TABLE stations_stations
    ADD CONSTRAINT stations_stations_line_fk FOREIGN KEY (line_id) REFERENCES stations_lines (id);
