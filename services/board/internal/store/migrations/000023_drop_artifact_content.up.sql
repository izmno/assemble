-- Content lives in the artifacts service. Versions, stations, statuses,
-- notes, creators, artifact references, and inspection foreign keys stay.
ALTER TABLE board_artifacts DROP COLUMN content;
