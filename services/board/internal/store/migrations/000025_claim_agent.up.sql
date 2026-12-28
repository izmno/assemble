-- A claim may name the agent it was made as. Null means no agent.
-- agent_name is the agent's name at claim time and is not updated later.
ALTER TABLE board_claims
    ADD COLUMN agent_id CHAR(36) NULL AFTER claimed_by,
    ADD COLUMN agent_name VARCHAR(80) NULL AFTER agent_id;
