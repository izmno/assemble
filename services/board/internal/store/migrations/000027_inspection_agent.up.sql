-- An inspection may name the agent it was recorded as. Null means no agent.
-- agent_name is the agent's name at inspect time. Re-inspecting as the same
-- agent updates that snapshot. Null is its own slot next to named agents.
ALTER TABLE board_inspections
    ADD COLUMN agent_id CHAR(36) NULL AFTER created_by,
    ADD COLUMN agent_name VARCHAR(80) NULL AFTER agent_id;
