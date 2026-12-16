-- A request for changes is stored as changes_requested, 17 characters, which
-- did not fit in 16. The column keeps the table's charset and collation and
-- stays NOT NULL with no default.
ALTER TABLE board_decisions
    MODIFY COLUMN decision VARCHAR(32) NOT NULL;
