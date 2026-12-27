ALTER TABLE stations_stations
    DROP FOREIGN KEY stations_stations_line_fk,
    DROP COLUMN line_id;

DROP TABLE stations_lines_lock;
DROP TABLE stations_lines;
