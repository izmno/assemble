ALTER TABLE board_items
    RENAME INDEX board_items_seq TO items_seq,
    RENAME INDEX board_items_recent TO items_recent;

RENAME TABLE board_items TO items;
