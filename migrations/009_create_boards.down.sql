DROP INDEX IF EXISTS idx_tasks_board_created_at;

ALTER TABLE tasks
DROP COLUMN IF EXISTS board_id;

DROP TABLE IF EXISTS boards;
