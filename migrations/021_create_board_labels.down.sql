ALTER TABLE tasks ADD COLUMN tags TEXT[] NOT NULL DEFAULT '{}';

-- Labels become tags again, in name order.
UPDATE tasks AS t
SET tags = labels.names
FROM (
    SELECT tl.task_id, array_agg(l.name ORDER BY lower(l.name)) AS names
    FROM task_labels AS tl
    JOIN board_labels AS l ON l.id = tl.label_id
    GROUP BY tl.task_id
) AS labels
WHERE labels.task_id = t.id;

DROP TABLE task_labels;
ALTER TABLE tasks DROP CONSTRAINT tasks_board_id_id_key;
DROP TABLE board_labels;
