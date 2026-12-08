ALTER TABLE tasks
ADD COLUMN position BIGINT NOT NULL DEFAULT 0;

WITH ranked_tasks AS (
    SELECT
        id,
        ROW_NUMBER() OVER (
            PARTITION BY board_id, status
            ORDER BY created_at DESC, id DESC
        ) - 1 AS new_position
    FROM tasks
)
UPDATE tasks AS t
SET position = ranked_tasks.new_position
FROM ranked_tasks
WHERE t.id = ranked_tasks.id;

CREATE INDEX idx_tasks_board_status_position
    ON tasks (board_id, status, position, id);
