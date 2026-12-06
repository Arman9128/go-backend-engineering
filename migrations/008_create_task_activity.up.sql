CREATE TABLE task_activity (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    task_id BIGINT NOT NULL,
    actor_id UUID REFERENCES users(id) ON DELETE SET NULL,
    action VARCHAR(30) NOT NULL,
    details JSONB NOT NULL DEFAULT '{}',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT task_activity_action_check
        CHECK (action IN (
            'created',
            'updated',
            'status_changed',
            'deleted'
        ))
);

CREATE INDEX idx_task_activity_task_created_at
    ON task_activity (task_id, created_at DESC, id DESC);

CREATE INDEX idx_task_activity_actor_created_at
    ON task_activity (actor_id, created_at DESC)
    WHERE actor_id IS NOT NULL;
