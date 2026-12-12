ALTER TABLE board_items
    DROP KEY board_items_station_recent,
    DROP COLUMN station_id,
    DROP COLUMN status,
    DROP COLUMN status_changed_at;
