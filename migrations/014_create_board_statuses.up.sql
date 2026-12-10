-- Workflow columns become per-board database records. Every task lives on
-- a board, in one of that board's statuses.

CREATE TABLE board_statuses (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    board_id BIGINT NOT NULL REFERENCES boards(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    color TEXT NOT NULL,
    category TEXT NOT NULL,
    position INTEGER NOT NULL,
    is_initial BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT board_statuses_name_check
        CHECK (name = btrim(name) AND char_length(name) BETWEEN 1 AND 50),
    CONSTRAINT board_statuses_color_check
        CHECK (color ~ '^#[0-9a-f]{6}$'),
    CONSTRAINT board_statuses_category_check
        CHECK (category IN ('todo', 'in_progress', 'done')),
    CONSTRAINT board_statuses_position_check
        CHECK (position >= 0),
    -- Target of the tasks (board_id, status_id) foreign key, which keeps a
    -- task's status on the task's own board.
    CONSTRAINT board_statuses_board_id_id_key
        UNIQUE (board_id, id)
);

CREATE UNIQUE INDEX idx_board_statuses_board_name
    ON board_statuses (board_id, LOWER(name));

CREATE UNIQUE INDEX idx_board_statuses_one_initial
    ON board_statuses (board_id)
    WHERE is_initial;

CREATE INDEX idx_board_statuses_board_position
    ON board_statuses (board_id, position, id);

-- Existing boards keep their columns: the former fixed statuses become the
-- board's workflow, and the owner can rename or remove them.
INSERT INTO board_statuses (board_id, name, color, category, position, is_initial)
SELECT b.id, legacy.name, legacy.color, legacy.category, legacy.position, legacy.position = 0
FROM boards AS b
CROSS JOIN (VALUES
    ('Pending',     '#8490a3', 'todo',        0),
    ('In progress', '#5b67e8', 'in_progress', 1),
    ('Completed',   '#2f9e6b', 'done',        2),
    ('Failed',      '#d14343', 'done',        3),
    ('Rejected',    '#a0a7b4', 'done',        4)
) AS legacy (name, color, category, position);

-- Every new board starts with a template workflow. A trigger covers all
-- the places that create boards, including user registration.
CREATE FUNCTION create_default_board_statuses() RETURNS trigger AS $$
BEGIN
    INSERT INTO board_statuses (board_id, name, color, category, position, is_initial)
    VALUES
        (NEW.id, 'To Do',       '#8490a3', 'todo',        0, TRUE),
        (NEW.id, 'In Progress', '#5b67e8', 'in_progress', 1, FALSE),
        (NEW.id, 'Done',        '#2f9e6b', 'done',        2, FALSE);
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER boards_default_statuses
AFTER INSERT ON boards
FOR EACH ROW
EXECUTE FUNCTION create_default_board_statuses();

-- Tasks without a board come from the removed unauthenticated API: no user
-- can reach them, so they are dropped with their history.
DELETE FROM task_activity
WHERE task_id IN (SELECT id FROM tasks WHERE board_id IS NULL);

DELETE FROM tasks WHERE board_id IS NULL;

ALTER TABLE tasks
ADD COLUMN status_id BIGINT,
ADD COLUMN processed_at TIMESTAMPTZ;

UPDATE tasks AS t
SET status_id = s.id
FROM board_statuses AS s
WHERE s.board_id = t.board_id
  AND s.name = CASE t.status
      WHEN 'pending' THEN 'Pending'
      WHEN 'processing' THEN 'In progress'
      WHEN 'completed' THEN 'Completed'
      WHEN 'failed' THEN 'Failed'
      WHEN 'rejected' THEN 'Rejected'
  END;

-- The worker used to move every new task from pending to completed; a task
-- it reached is now marked as processed instead.
UPDATE tasks
SET processed_at = created_at
WHERE status <> 'pending';

ALTER TABLE tasks
DROP CONSTRAINT tasks_board_id_fkey,
ALTER COLUMN board_id SET NOT NULL,
ALTER COLUMN status_id SET NOT NULL,
ADD CONSTRAINT tasks_board_id_fkey
    FOREIGN KEY (board_id) REFERENCES boards(id) ON DELETE CASCADE,
ADD CONSTRAINT tasks_board_status_fkey
    FOREIGN KEY (board_id, status_id) REFERENCES board_statuses (board_id, id);

DROP INDEX idx_tasks_board_status_position;
DROP INDEX idx_tasks_status_created_at;

ALTER TABLE tasks DROP COLUMN status;

CREATE INDEX idx_tasks_status_position
    ON tasks (status_id, position, id);
