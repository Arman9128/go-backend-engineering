DROP INDEX idx_tasks_board_assignee;

ALTER TABLE tasks
    DROP CONSTRAINT tasks_assignee_member_fkey,
    DROP COLUMN assignee_id;
