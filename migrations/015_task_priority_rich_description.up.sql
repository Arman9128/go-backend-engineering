-- Columns speak for themselves: a status's meaning is its place on the
-- board, so the category is dropped. The template trigger is replaced
-- first because it still names the column.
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

ALTER TABLE board_statuses DROP COLUMN category;

-- Priorities follow Jira's five levels.
ALTER TABLE tasks
    ADD COLUMN priority TEXT NOT NULL DEFAULT 'medium',
    ADD CONSTRAINT tasks_priority_check
        CHECK (priority IN ('highest', 'high', 'medium', 'low', 'lowest'));

-- Descriptions are now sanitized HTML from the rich-text editor. Existing
-- plain-text descriptions are escaped and wrapped in a paragraph, with
-- line breaks kept.
UPDATE tasks
SET description = '<p>' || replace(
        replace(replace(replace(description, '&', '&amp;'), '<', '&lt;'), '>', '&gt;'),
        E'\n', '<br>'
    ) || '</p>'
WHERE description <> '';
