-- worker_id optionally names the agent that works this station.
-- Existing stations stay NULL. Several stations may share one worker.
-- The column uses the agents table collation so the foreign key can be created.
ALTER TABLE stations_stations
    ADD COLUMN worker_id CHAR(36) CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_as_ci NULL,
    ADD CONSTRAINT stations_stations_worker_fk FOREIGN KEY (worker_id) REFERENCES stations_agents (id);
