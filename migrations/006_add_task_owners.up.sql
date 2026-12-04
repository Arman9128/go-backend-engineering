ALTER TABLE tasks
ADD COLUMN user_id UUID REFERENCES users(id) ON DELETE SET NULL;

CREATE INDEX idx_tasks_user_id_created_at
    ON tasks (user_id, created_at DESC);
