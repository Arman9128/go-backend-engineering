-- A task's assignee is a member of its board. The composite foreign key
-- keeps it that way: when a member leaves the board, the database clears
-- the assignee of their tasks. The service also clears it, with events
-- and activity, before removing a member or making them a viewer.
ALTER TABLE tasks
    ADD COLUMN assignee_id UUID,
    ADD CONSTRAINT tasks_assignee_member_fkey
        FOREIGN KEY (board_id, assignee_id)
        REFERENCES board_members (board_id, user_id)
        ON DELETE SET NULL (assignee_id);

CREATE INDEX idx_tasks_board_assignee
    ON tasks (board_id, assignee_id)
    WHERE assignee_id IS NOT NULL;
