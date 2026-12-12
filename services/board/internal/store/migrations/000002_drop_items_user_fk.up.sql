-- ADR 0001: the board does not reference tables of another service.
-- Databases created before that decision have a foreign key from items to
-- the accounts users table, plus the index MySQL added for it. Databases
-- created since have neither, so each is dropped only when it is present.
SET @board_fk = (
    SELECT COUNT(*) FROM information_schema.table_constraints
    WHERE constraint_schema = DATABASE()
        AND table_name = 'items'
        AND constraint_name = 'items_user_fk'
        AND constraint_type = 'FOREIGN KEY'
);
SET @board_sql = IF(@board_fk > 0, 'ALTER TABLE items DROP FOREIGN KEY items_user_fk', 'DO 0');
PREPARE board_stmt FROM @board_sql;
EXECUTE board_stmt;
DEALLOCATE PREPARE board_stmt;

SET @board_idx = (
    SELECT COUNT(*) FROM information_schema.statistics
    WHERE table_schema = DATABASE()
        AND table_name = 'items'
        AND index_name = 'items_user_fk'
);
SET @board_sql = IF(@board_idx > 0, 'ALTER TABLE items DROP INDEX items_user_fk', 'DO 0');
PREPARE board_stmt FROM @board_sql;
EXECUTE board_stmt;
DEALLOCATE PREPARE board_stmt;
