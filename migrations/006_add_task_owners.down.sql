DROP INDEX IF EXISTS idx_tasks_user_id_created_at;

ALTER TABLE tasks
DROP COLUMN user_id;
