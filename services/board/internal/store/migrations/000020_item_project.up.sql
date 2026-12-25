-- An item may belong to one project. Existing rows stay null. The name is
-- read from board_projects at read time, so a rename shows immediately.
ALTER TABLE board_items
    ADD COLUMN project_id CHAR(36) CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_as_ci NULL,
    ADD KEY board_items_project (project_id);
