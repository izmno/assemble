-- Store the media type of each pinned document. Rows with a stored
-- document reference are Markdown. Legacy rows without a reference stay NULL.
ALTER TABLE board_artifacts
    ADD COLUMN media_type VARCHAR(64) NULL AFTER artifact_version;

UPDATE board_artifacts
SET media_type = 'text/markdown'
WHERE artifact_id IS NOT NULL
    AND artifact_version IS NOT NULL;
