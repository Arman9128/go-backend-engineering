-- Task archive. An archived task keeps its board and status but leaves its
-- column: archived_at is set while it is archived, archived_by names who
-- archived it (cleared when that user is deleted).
ALTER TABLE tasks
    ADD COLUMN archived_at TIMESTAMPTZ NULL,
    ADD COLUMN archived_by UUID NULL REFERENCES users(id) ON DELETE SET NULL;

-- The archive list of a board, most recently archived first.
CREATE INDEX idx_tasks_board_archived
    ON tasks (board_id, archived_at DESC, id DESC)
    WHERE archived_at IS NOT NULL;

ALTER TABLE task_activity DROP CONSTRAINT task_activity_action_check;
ALTER TABLE task_activity ADD CONSTRAINT task_activity_action_check
    CHECK (action IN (
        'created',
        'updated',
        'status_changed',
        'moved',
        'deleted',
        'archived',
        'restored'
    ));
