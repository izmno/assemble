-- Each artifact type keeps every version. The current type is the highest
-- version. Names stay unique ignoring case: only version 1 of a name is
-- stored in the unique index, and later versions reuse that name.
ALTER TABLE artifacts_types
    DROP PRIMARY KEY,
    DROP INDEX artifacts_types_name,
    ADD PRIMARY KEY (id, version),
    ADD UNIQUE KEY artifacts_types_name ((IF(version = 1, name, NULL)));
