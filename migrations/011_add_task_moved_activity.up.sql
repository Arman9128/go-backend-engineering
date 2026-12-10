ALTER TABLE task_activity
DROP CONSTRAINT task_activity_action_check;

ALTER TABLE task_activity
ADD CONSTRAINT task_activity_action_check
CHECK (action IN (
    'created',
    'updated',
    'status_changed',
    'moved',
    'deleted'
));
