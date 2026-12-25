-- Copy non-empty builder text from active stations that have no worker
-- into a new agent, then point the station at that agent. History rows
-- are left unchanged. Soft-deleted stations and stations that already
-- have a worker are skipped.
DROP PROCEDURE IF EXISTS stations_migrate_builder_to_agents;

CREATE PROCEDURE stations_migrate_builder_to_agents()
BEGIN
    DECLARE done INT DEFAULT 0;
    DECLARE station_id CHAR(36) CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;
    DECLARE station_name VARCHAR(64) CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;
    DECLARE builder_text MEDIUMTEXT CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;
    DECLARE saved_at DATETIME(6);
    DECLARE base_name VARCHAR(80) CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_as_ci;
    DECLARE candidate VARCHAR(80) CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_as_ci;
    DECLARE suffix VARCHAR(16) CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_as_ci;
    DECLARE n INT;
    DECLARE keep INT;
    DECLARE agent_id CHAR(36) CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_as_ci;
    DECLARE cur CURSOR FOR
        SELECT s.id, s.name, c.builder_instructions, c.updated_at
        FROM stations_stations s
        INNER JOIN stations_station_configs c ON c.station_id = s.id
        WHERE s.deleted_at IS NULL
          AND s.worker_id IS NULL
          AND c.builder_instructions <> ''
        ORDER BY s.position ASC, s.id ASC;
    DECLARE CONTINUE HANDLER FOR NOT FOUND SET done = 1;

    OPEN cur;
    read_loop: LOOP
        FETCH cur INTO station_id, station_name, builder_text, saved_at;
        IF done = 1 THEN
            LEAVE read_loop;
        END IF;

        SET base_name = CONCAT(station_name, ' worker');
        IF CHAR_LENGTH(base_name) > 80 THEN
            SET keep = 80 - CHAR_LENGTH(' worker');
            SET base_name = CONCAT(LEFT(station_name, keep), ' worker');
        END IF;

        SET candidate = base_name;
        SET n = 2;
        WHILE EXISTS (
            SELECT 1 FROM stations_agents
            WHERE name_key = CONVERT(LOWER(candidate) USING utf8mb4) COLLATE utf8mb4_0900_as_ci
        ) DO
            SET suffix = CONCAT(' ', n);
            SET keep = 80 - CHAR_LENGTH(suffix);
            IF CHAR_LENGTH(base_name) > keep THEN
                SET candidate = CONCAT(LEFT(base_name, keep), suffix);
            ELSE
                SET candidate = CONCAT(base_name, suffix);
            END IF;
            SET n = n + 1;
        END WHILE;

        SET agent_id = UUID();
        INSERT INTO stations_agents (id, name, name_key, instructions, revision, updated_at)
        VALUES (
            agent_id,
            candidate,
            CONVERT(LOWER(candidate) USING utf8mb4) COLLATE utf8mb4_0900_as_ci,
            builder_text,
            1,
            saved_at
        );
        UPDATE stations_stations SET worker_id = agent_id WHERE id = station_id;
    END LOOP;
    CLOSE cur;
END;

CALL stations_migrate_builder_to_agents();
DROP PROCEDURE stations_migrate_builder_to_agents;
