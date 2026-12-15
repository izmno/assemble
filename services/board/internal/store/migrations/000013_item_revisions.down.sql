UPDATE board_items
SET description = LEFT(description, 5000)
WHERE CHAR_LENGTH(description) > 5000;

ALTER TABLE board_items
    MODIFY COLUMN description VARCHAR(5000) NULL,
    DROP COLUMN revision;

DROP TABLE board_item_revisions;
