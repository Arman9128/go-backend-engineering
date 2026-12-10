-- Rolling back drops 'moved' history entries: the previous constraint
-- cannot hold them.
DELETE FROM task_activity
WHERE action = 'moved';

ALTER TABLE task_activity
DROP CONSTRAINT task_activity_action_check;

ALTER TABLE task_activity
ADD CONSTRAINT task_activity_action_check
CHECK (action IN (
    'created',
    'updated',
    'status_changed',
    'deleted'
));
