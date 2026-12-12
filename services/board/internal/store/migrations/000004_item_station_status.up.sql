-- Every item has a current station and a status. Existing rows are Inbox
-- items already in progress; status_changed_at starts equal to created_at.
-- The timestamp is added nullable so the backfill can run, then required.
ALTER TABLE board_items
    ADD COLUMN station_id CHAR(36) NULL,
    ADD COLUMN status VARCHAR(20) NOT NULL DEFAULT 'in_progress',
    ADD COLUMN status_changed_at DATETIME(6) NULL,
    ADD KEY board_items_station_recent (station_id, created_at, seq);

UPDATE board_items SET status_changed_at = created_at;

ALTER TABLE board_items
    MODIFY COLUMN status_changed_at DATETIME(6) NOT NULL;
