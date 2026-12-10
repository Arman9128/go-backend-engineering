-- Descriptions go back to plain text: line breaks are restored, tags are
-- removed and the escaped characters are decoded. Formatting is lost.
UPDATE tasks
SET description = replace(replace(replace(replace(replace(
        regexp_replace(
            regexp_replace(description, '<br\s*/?>|</p>\s*<p>|</li>\s*<li>', E'\n', 'gi'),
            '<[^>]*>', '', 'g'
        ),
        '&lt;', '<'), '&gt;', '>'), '&quot;', '"'), '&#39;', ''''), '&amp;', '&')
WHERE description <> '';

ALTER TABLE tasks
    DROP CONSTRAINT tasks_priority_check,
    DROP COLUMN priority;

-- Restore categories: the initial status is to do, the last column is
-- done, and everything in between is in progress.
ALTER TABLE board_statuses ADD COLUMN category TEXT;

UPDATE board_statuses AS s
SET category = CASE
    WHEN s.is_initial THEN 'todo'
    WHEN s.position = (SELECT MAX(o.position) FROM board_statuses AS o WHERE o.board_id = s.board_id) THEN 'done'
    ELSE 'in_progress'
END;

ALTER TABLE board_statuses
    ALTER COLUMN category SET NOT NULL,
    ADD CONSTRAINT board_statuses_category_check
        CHECK (category IN ('todo', 'in_progress', 'done'));

CREATE OR REPLACE FUNCTION create_default_board_statuses() RETURNS trigger AS $$
BEGIN
    INSERT INTO board_statuses (board_id, name, color, category, position, is_initial)
    VALUES
        (NEW.id, 'To Do',       '#8490a3', 'todo',        0, TRUE),
        (NEW.id, 'In Progress', '#5b67e8', 'in_progress', 1, FALSE),
        (NEW.id, 'Done',        '#2f9e6b', 'done',        2, FALSE);
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
