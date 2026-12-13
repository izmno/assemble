CREATE TABLE mcp_connections (
    id CHAR(36) NOT NULL,
    user_id CHAR(36) NOT NULL,
    client_key VARCHAR(191) NOT NULL,
    client_name VARCHAR(120) NOT NULL,
    client_version VARCHAR(64) NOT NULL,
    connected_at DATETIME(6) NOT NULL,
    last_activity_at DATETIME(6) NOT NULL,
    ended_at DATETIME(6) NULL,
    revoked_before DATETIME(6) NULL,
    PRIMARY KEY (id),
    UNIQUE KEY mcp_connections_client_uq (user_id, client_key),
    KEY mcp_connections_user_activity (user_id, last_activity_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
