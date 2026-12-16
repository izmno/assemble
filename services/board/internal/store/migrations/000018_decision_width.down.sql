-- Fails while any changes_requested row exists: strict mode refuses to cut
-- the value, and a cut word would no longer name a decision. Delete or
-- rewrite those rows first.
ALTER TABLE board_decisions
    MODIFY COLUMN decision VARCHAR(16) NOT NULL;
