-- A project may name the line it uses. Null means the first line.
-- Existing projects keep line_id null.
ALTER TABLE board_projects
    ADD COLUMN line_id CHAR(36) NULL AFTER description;
