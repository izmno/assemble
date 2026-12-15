-- A notice on an item. upstream_changed is the only kind: an item this one
-- depends on got a new version or was sent back. At most one flag per
-- (item, kind, source item); a later change updates that row. Deleting the
-- flagged item removes its flags. source_item_id has no foreign key, so a
-- flag keeps its message if the source goes away.
CREATE TABLE board_item_flags (
    id CHAR(36) NOT NULL,
    item_id CHAR(36) NOT NULL,
    kind VARCHAR(32) NOT NULL,
    message VARCHAR(1000) NOT NULL,
    source_item_id CHAR(36) NOT NULL,
    reason VARCHAR(32) NOT NULL,
    raised_at DATETIME(6) NOT NULL,
    PRIMARY KEY (id),
    UNIQUE KEY board_item_flags_source (item_id, kind, source_item_id),
    KEY board_item_flags_item (item_id, raised_at),
    CONSTRAINT board_item_flags_item_fk FOREIGN KEY (item_id) REFERENCES board_items (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
