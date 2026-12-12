-- wip_limit is an optional soft cap. NULL means the station has no limit.
-- Existing rows stay NULL.
ALTER TABLE stations_stations
    ADD COLUMN wip_limit SMALLINT UNSIGNED NULL;
