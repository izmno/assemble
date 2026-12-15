-- An item's title, description, and source can be edited. revision starts
-- at 1, including for rows already stored. A change saves the previous
-- text under that number, then increments the counter. Description is
-- widened past 5,000 characters so a later change can raise the limit.
-- The column change rebuilds the table.
ALTER TABLE board_items
    ADD COLUMN revision INT NOT NULL DEFAULT 1,
    MODIFY COLUMN description MEDIUMTEXT NULL;

CREATE TABLE board_item_revisions (
    item_id CHAR(36) NOT NULL,
    revision INT NOT NULL,
    title VARCHAR(200) NOT NULL,
    description MEDIUMTEXT NULL,
    source TEXT NULL,
    edited_by CHAR(36) NOT NULL,
    edited_at DATETIME(6) NOT NULL,
    PRIMARY KEY (item_id, revision),
    CONSTRAINT board_item_revisions_item_fk FOREIGN KEY (item_id) REFERENCES board_items (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
