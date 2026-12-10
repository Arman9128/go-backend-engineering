-- Restore the To Do / In Progress / Done template of migration 015. Boards
-- created meanwhile keep their columns.
CREATE OR REPLACE FUNCTION create_default_board_statuses() RETURNS trigger AS $$
BEGIN
    INSERT INTO board_statuses (board_id, name, color, position, is_initial)
    VALUES
        (NEW.id, 'To Do',       '#8490a3', 0, TRUE),
        (NEW.id, 'In Progress', '#5b67e8', 1, FALSE),
        (NEW.id, 'Done',        '#2f9e6b', 2, FALSE);
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
