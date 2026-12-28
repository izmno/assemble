-- A version may name the agent that submitted it. Null means no agent.
-- agent_name is the agent's name at submit time and is not updated later.
ALTER TABLE board_artifacts
    ADD COLUMN agent_id CHAR(36) NULL AFTER created_by,
    ADD COLUMN agent_name VARCHAR(80) NULL AFTER agent_id;
