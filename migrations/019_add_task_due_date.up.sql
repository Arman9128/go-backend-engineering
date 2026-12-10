-- A due date is a calendar day, as in Jira: no time and no time zone.
ALTER TABLE tasks ADD COLUMN due_date DATE;

CREATE INDEX idx_tasks_board_due_date
    ON tasks (board_id, due_date)
    WHERE due_date IS NOT NULL;
