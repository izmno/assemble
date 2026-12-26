-- Artifact references into the artifacts service. Existing rows keep
-- their inline content and leave both columns NULL.
ALTER TABLE board_artifacts
    ADD COLUMN artifact_id CHAR(36) NULL,
    ADD COLUMN artifact_version INT NULL;
