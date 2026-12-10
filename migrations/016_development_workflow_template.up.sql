-- New boards start with a software development workflow: a manager creates
-- tasks in Pending, assigns them, and they go through development, code
-- review and testing before they are returned or done. Existing boards keep
-- their columns.
CREATE OR REPLACE FUNCTION create_default_board_statuses() RETURNS trigger AS $$
BEGIN
    INSERT INTO board_statuses (board_id, name, color, position, is_initial)
    VALUES
        (NEW.id, 'Pending',        '#8490a3', 0, TRUE),
        (NEW.id, 'Assigned',       '#8b5cf6', 1, FALSE),
        (NEW.id, 'In Development', '#5b67e8', 2, FALSE),
        (NEW.id, 'Code Review',    '#d97706', 3, FALSE),
        (NEW.id, 'Testing',        '#0891b2', 4, FALSE),
        (NEW.id, 'Returned',       '#d14343', 5, FALSE),
        (NEW.id, 'Done',           '#2f9e6b', 6, FALSE);
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
