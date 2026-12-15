-- A rejected item keeps the status it had, and the time it was rejected.
-- Reopen restores that status and clears the time. Both stay null while
-- the item is not rejected.
ALTER TABLE board_items
    ADD COLUMN status_before_reject VARCHAR(20) NULL,
    ADD COLUMN rejected_at DATETIME(6) NULL;
