-- Move every board to the development workflow of migration 016:
-- Pending → Assigned → In Development → Code Review → Testing → Returned / Done.
--
-- Old columns map by name (ignoring case):
--   Pending, To Do      → Pending
--   In Progress         → In Development
--   Completed           → Done
--   Failed, Rejected    → Returned
--   any other column    → Pending
-- Columns already named like a template column are kept and restyled.
-- Moved tasks go after the target column's tasks, keep their order, and
-- get a "moved" activity with reason "workflow_migrated". The old columns
-- are then deleted.

CREATE TEMPORARY TABLE workflow_template (name, color, position, is_initial) AS
VALUES
    ('Pending',        '#8490a3', 0, TRUE),
    ('Assigned',       '#8b5cf6', 1, FALSE),
    ('In Development', '#5b67e8', 2, FALSE),
    ('Code Review',    '#d97706', 3, FALSE),
    ('Testing',        '#0891b2', 4, FALSE),
    ('Returned',       '#d14343', 5, FALSE),
    ('Done',           '#2f9e6b', 6, FALSE);

CREATE TEMPORARY TABLE workflow_mapping (old_name, new_name) AS
VALUES
    ('pending',     'Pending'),
    ('to do',       'Pending'),
    ('in progress', 'In Development'),
    ('completed',   'Done'),
    ('failed',      'Returned'),
    ('rejected',    'Returned');

-- The initial flag moves to Pending at the end; positions are rewritten.
UPDATE board_statuses SET is_initial = FALSE WHERE is_initial;

-- Add the template columns each board lacks.
INSERT INTO board_statuses (board_id, name, color, position, is_initial)
SELECT b.id, tmpl.name, tmpl.color, 1000 + tmpl.position, FALSE
FROM boards AS b
CROSS JOIN workflow_template AS tmpl
WHERE NOT EXISTS (
    SELECT 1 FROM board_statuses AS s
    WHERE s.board_id = b.id AND LOWER(s.name) = LOWER(tmpl.name)
);

-- Pair every non-template column with its target column on the same board.
CREATE TEMPORARY TABLE workflow_moves AS
SELECT old.id AS old_id, old.name AS old_name, old.position AS old_position,
       target.id AS new_id, target.name AS new_name, old.board_id
FROM board_statuses AS old
LEFT JOIN workflow_mapping AS m ON m.old_name = LOWER(old.name)
JOIN board_statuses AS target
  ON target.board_id = old.board_id
 AND LOWER(target.name) = LOWER(COALESCE(m.new_name, 'Pending'))
WHERE NOT EXISTS (
    SELECT 1 FROM workflow_template AS tmpl WHERE LOWER(tmpl.name) = LOWER(old.name)
);

-- New positions: after the target's own tasks, in old column order, then
-- old task order.
CREATE TEMPORARY TABLE workflow_task_moves AS
SELECT t.id AS task_id, mv.old_id, mv.old_name, mv.new_id, mv.new_name,
       t.position AS old_position,
       COALESCE((SELECT MAX(o.position) FROM tasks AS o WHERE o.status_id = mv.new_id), -1)
         + ROW_NUMBER() OVER (PARTITION BY mv.new_id ORDER BY mv.old_position, t.position, t.id)
         AS new_position
FROM tasks AS t
JOIN workflow_moves AS mv ON mv.old_id = t.status_id;

UPDATE tasks AS t
SET status_id = tm.new_id, position = tm.new_position
FROM workflow_task_moves AS tm
WHERE t.id = tm.task_id;

INSERT INTO task_activity (task_id, actor_id, action, details)
SELECT tm.task_id, NULL, 'moved', jsonb_build_object(
    'old_status', tm.old_name,
    'new_status', tm.new_name,
    'old_status_id', tm.old_id,
    'new_status_id', tm.new_id,
    'old_position', tm.old_position,
    'new_position', tm.new_position,
    'reason', 'workflow_migrated'
)
FROM workflow_task_moves AS tm;

DELETE FROM board_statuses AS s
USING workflow_moves AS mv
WHERE s.id = mv.old_id;

-- Template columns take the template's name, color, place and initial flag.
UPDATE board_statuses AS s
SET name = tmpl.name,
    color = tmpl.color,
    position = tmpl.position,
    is_initial = tmpl.is_initial,
    updated_at = NOW()
FROM workflow_template AS tmpl
WHERE LOWER(s.name) = LOWER(tmpl.name);

DROP TABLE workflow_task_moves, workflow_moves, workflow_mapping, workflow_template;
