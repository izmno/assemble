-- ADR 0001: every board object carries the board_ prefix, so the schema can
-- share a database with the other services. RENAME TABLE keeps the rows.
RENAME TABLE items TO board_items;

ALTER TABLE board_items
    RENAME INDEX items_seq TO board_items_seq,
    RENAME INDEX items_recent TO board_items_recent;
