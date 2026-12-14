-- The old check does not allow the archive's activity entries.
DELETE FROM task_activity WHERE action IN ('archived', 'restored');

ALTER TABLE task_activity DROP CONSTRAINT task_activity_action_check;
ALTER TABLE task_activity ADD CONSTRAINT task_activity_action_check
    CHECK (action IN (
        'created',
        'updated',
        'status_changed',
        'moved',
        'deleted'
    ));

DROP INDEX IF EXISTS idx_tasks_board_archived;

-- Archived tasks become ordinary tasks again, at the end of their columns
-- in the order they were archived, so no two tasks share a position.
UPDATE tasks AS t
SET position = ranked.new_position
FROM (
    SELECT a.id,
           (SELECT COALESCE(MAX(x.position), -1) FROM tasks AS x
            WHERE x.status_id = a.status_id AND x.archived_at IS NULL)
           + ROW_NUMBER() OVER (PARTITION BY a.status_id ORDER BY a.archived_at, a.id) AS new_position
    FROM tasks AS a
    WHERE a.archived_at IS NOT NULL
) AS ranked
WHERE t.id = ranked.id;

ALTER TABLE tasks
    DROP COLUMN archived_by,
    DROP COLUMN archived_at;
