-- Keep every saved rules text with its revision, caller, and save time.
-- Existing projects that already have saved rules get that current text as
-- the oldest history entry, with saved_by null.
CREATE TABLE board_project_rules_revisions (
    project_id CHAR(36) CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_as_ci NOT NULL,
    revision INT NOT NULL,
    rules MEDIUMTEXT NOT NULL,
    saved_by VARCHAR(64) NULL,
    saved_at DATETIME(6) NOT NULL,
    PRIMARY KEY (project_id, revision),
    CONSTRAINT board_project_rules_revisions_project_fk FOREIGN KEY (project_id) REFERENCES board_projects (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

INSERT INTO board_project_rules_revisions (project_id, revision, rules, saved_by, saved_at)
SELECT project_id, revision, rules, NULL, updated_at
FROM board_project_rules
WHERE revision >= 1;
