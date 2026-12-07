CREATE TABLE boards (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    is_default BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_boards_user_created_at
    ON boards (user_id, created_at DESC, id DESC);

CREATE UNIQUE INDEX idx_boards_one_default_per_user
    ON boards (user_id)
    WHERE is_default = TRUE;

ALTER TABLE tasks
ADD COLUMN board_id BIGINT REFERENCES boards(id) ON DELETE SET NULL;

CREATE INDEX idx_tasks_board_created_at
    ON tasks (board_id, created_at DESC, id DESC);

INSERT INTO boards (user_id, name, is_default)
SELECT id, 'My Board', TRUE
FROM users
ON CONFLICT (user_id) WHERE is_default = TRUE DO NOTHING;

UPDATE tasks AS t
SET board_id = b.id
FROM boards AS b
WHERE t.user_id = b.user_id
  AND b.is_default = TRUE;
