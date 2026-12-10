-- Statuses map back to the fixed set by category; renamed or added columns
-- cannot be restored, and tasks deleted by the up migration stay deleted.

ALTER TABLE tasks
ADD COLUMN status VARCHAR(20) NOT NULL DEFAULT 'pending';

UPDATE tasks AS t
SET status = CASE s.category
    WHEN 'todo' THEN 'pending'
    WHEN 'in_progress' THEN 'processing'
    ELSE 'completed'
END
FROM board_statuses AS s
WHERE s.id = t.status_id;

ALTER TABLE tasks
ADD CONSTRAINT tasks_status_check
    CHECK (status IN ('pending', 'processing', 'completed', 'failed', 'rejected'));

DROP INDEX idx_tasks_status_position;

ALTER TABLE tasks
DROP CONSTRAINT tasks_board_status_fkey,
DROP CONSTRAINT tasks_board_id_fkey,
ALTER COLUMN board_id DROP NOT NULL,
ADD CONSTRAINT tasks_board_id_fkey
    FOREIGN KEY (board_id) REFERENCES boards(id) ON DELETE SET NULL,
DROP COLUMN status_id,
DROP COLUMN processed_at;

CREATE INDEX idx_tasks_status_created_at
    ON tasks (status, created_at);

CREATE INDEX idx_tasks_board_status_position
    ON tasks (board_id, status, position, id);

DROP TRIGGER boards_default_statuses ON boards;
DROP FUNCTION create_default_board_statuses();

DROP TABLE board_statuses;
