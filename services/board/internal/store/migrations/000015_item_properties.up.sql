-- Named values on an item. kind is text, number, boolean, or link.
-- value holds the string, the number as written, true or false, or the url.
-- Deleting the item removes its properties.
CREATE TABLE board_item_properties (
    item_id CHAR(36) NOT NULL,
    -- Case-sensitive so badKey and badkey stay two keys. The table
    -- collation would fold them into one row.
    prop_key VARCHAR(40) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin NOT NULL,
    kind VARCHAR(16) NOT NULL,
    value TEXT NOT NULL,
    PRIMARY KEY (item_id, prop_key),
    CONSTRAINT board_item_properties_item_fk FOREIGN KEY (item_id) REFERENCES board_items (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
