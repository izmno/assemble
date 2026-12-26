-- Drop later versions so the original one-row-per-type keys can return.
DELETE FROM artifacts_types WHERE version > 1;

ALTER TABLE artifacts_types
    DROP PRIMARY KEY,
    DROP INDEX artifacts_types_name,
    ADD PRIMARY KEY (id),
    ADD UNIQUE KEY artifacts_types_name (name);
