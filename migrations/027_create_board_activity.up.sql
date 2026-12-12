-- Board workflow history. board_id has no foreign key: like task_activity,
-- the history outlives a deleted board, and administrators may audit it.
CREATE TABLE board_activity (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    board_id BIGINT NOT NULL,
    actor_id UUID REFERENCES users(id) ON DELETE SET NULL,
    action VARCHAR(30) NOT NULL,
    details JSONB NOT NULL DEFAULT '{}',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT board_activity_action_check
        CHECK (action IN (
            'status_created',
            'status_updated',
            'statuses_reordered',
            'status_deleted'
        ))
);

CREATE INDEX idx_board_activity_board_created_at
    ON board_activity (board_id, created_at DESC, id DESC);

-- The retention cleanup finds old rows by creation time in both history tables.
CREATE INDEX idx_board_activity_created_at
    ON board_activity (created_at);

CREATE INDEX idx_task_activity_created_at
    ON task_activity (created_at);
