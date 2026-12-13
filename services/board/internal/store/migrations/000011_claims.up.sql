-- One claim per item. claimed_by is an accounts user id and has no
-- foreign key across services. Ending a claim deletes the row.
-- The same statement is in 000010 so the query generator can see the table.
CREATE TABLE IF NOT EXISTS board_claims (
    item_id CHAR(36) NOT NULL,
    station_id CHAR(36) NOT NULL,
    role VARCHAR(16) NOT NULL,
    claimed_by CHAR(36) NOT NULL,
    claimed_at DATETIME(6) NOT NULL,
    expires_at DATETIME(6) NOT NULL,
    PRIMARY KEY (item_id),
    CONSTRAINT board_claims_item_fk FOREIGN KEY (item_id) REFERENCES board_items (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
