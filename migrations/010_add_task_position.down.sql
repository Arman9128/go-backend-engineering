DROP INDEX IF EXISTS idx_tasks_board_status_position;

ALTER TABLE tasks
DROP COLUMN IF EXISTS position;
