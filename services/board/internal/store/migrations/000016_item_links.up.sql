-- A link from one item to another. depends_on and derived_from are the
-- only types. Deleting either item removes the row.
CREATE TABLE board_item_links (
    item_id CHAR(36) NOT NULL,
    link_type VARCHAR(16) NOT NULL,
    target_id CHAR(36) NOT NULL,
    created_by CHAR(36) NOT NULL,
    created_at DATETIME(6) NOT NULL,
    seq BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    PRIMARY KEY (item_id, link_type, target_id),
    UNIQUE KEY board_item_links_seq (seq),
    KEY board_item_links_from (item_id, link_type, created_at, seq),
    KEY board_item_links_to (target_id, link_type, created_at, seq),
    CONSTRAINT board_item_links_item_fk FOREIGN KEY (item_id) REFERENCES board_items (id) ON DELETE CASCADE,
    CONSTRAINT board_item_links_target_fk FOREIGN KEY (target_id) REFERENCES board_items (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
