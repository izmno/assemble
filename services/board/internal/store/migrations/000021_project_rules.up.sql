-- Per-project free-text rules. A project with no row reads as empty rules
-- at revision 0. revision increments only when the stored text changes.
-- project_id uses the same collation as board_projects.id so the foreign
-- key can be created.
CREATE TABLE board_project_rules (
    project_id CHAR(36) CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_as_ci NOT NULL,
    rules MEDIUMTEXT NOT NULL,
    revision INT NOT NULL,
    updated_at DATETIME(6) NOT NULL,
    PRIMARY KEY (project_id),
    CONSTRAINT board_project_rules_project_fk FOREIGN KEY (project_id) REFERENCES board_projects (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
