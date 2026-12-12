-- A send-back records the station the item returns to.
ALTER TABLE board_decisions ADD COLUMN target_station_id CHAR(36) NULL AFTER decision;
