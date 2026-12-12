-- Append-only conversation for an item. station_id is null in the Inbox.
-- created_by is an accounts user id and has no foreign key across services.
CREATE TABLE board_messages (
    id CHAR(36) NOT NULL,
    item_id CHAR(36) NOT NULL,
    station_id CHAR(36) NULL,
    kind VARCHAR(20) NOT NULL,
    role VARCHAR(20) NOT NULL,
    created_by CHAR(36) NOT NULL,
    body TEXT NOT NULL,
    reply_to CHAR(36) NULL,
    created_at DATETIME(6) NOT NULL,
    seq BIGINT NOT NULL AUTO_INCREMENT,
    PRIMARY KEY (id),
    UNIQUE KEY board_messages_seq (seq),
    KEY board_messages_conversation (item_id, station_id, created_at, seq),
    KEY board_messages_reply_to (reply_to),
    CONSTRAINT board_messages_item_fk FOREIGN KEY (item_id) REFERENCES board_items (id),
    CONSTRAINT board_messages_reply_fk FOREIGN KEY (reply_to) REFERENCES board_messages (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
