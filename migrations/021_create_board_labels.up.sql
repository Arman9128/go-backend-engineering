-- Board labels replace free-form task tags: each board keeps a list of
-- colored labels, and tasks pick labels from their own board's list.
CREATE TABLE board_labels (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    board_id BIGINT NOT NULL REFERENCES boards(id) ON DELETE CASCADE,
    name TEXT NOT NULL CHECK (char_length(name) BETWEEN 1 AND 50 AND name = btrim(name)),
    color TEXT NOT NULL CHECK (color ~ '^#[0-9a-f]{6}$'),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    -- Target of task_labels' foreign key, which keeps labels on their board.
    UNIQUE (board_id, id)
);

CREATE UNIQUE INDEX idx_board_labels_board_name ON board_labels (board_id, lower(name));

ALTER TABLE tasks ADD CONSTRAINT tasks_board_id_id_key UNIQUE (board_id, id);

-- board_id appears in both foreign keys, so a task can only carry labels of
-- its own board.
CREATE TABLE task_labels (
    board_id BIGINT NOT NULL,
    task_id BIGINT NOT NULL,
    label_id BIGINT NOT NULL,
    PRIMARY KEY (task_id, label_id),
    FOREIGN KEY (board_id, task_id) REFERENCES tasks (board_id, id) ON DELETE CASCADE,
    FOREIGN KEY (board_id, label_id) REFERENCES board_labels (board_id, id) ON DELETE CASCADE
);

CREATE INDEX idx_task_labels_label ON task_labels (label_id);

-- Turn every board's tags into labels: tags that differ only in case become
-- one label, spelled as most of its tasks spell it (capitals first on a
-- tie), trimmed to 50 characters, with colors from a fixed palette.
CREATE TEMP TABLE migrated_tags AS
SELECT DISTINCT t.board_id, t.id AS task_id, btrim(left(btrim(tag), 50)) AS name
FROM tasks AS t
CROSS JOIN LATERAL unnest(t.tags) AS tag
WHERE btrim(tag) <> '';

INSERT INTO board_labels (board_id, name, color)
SELECT board_id, name,
       (ARRAY['#5b67e8', '#2f9e6b', '#d97706', '#d14343',
              '#8b5cf6', '#0891b2', '#db2777', '#64748b'])[1 + (n - 1) % 8]
FROM (
    SELECT board_id,
           (array_agg(name ORDER BY uses DESC, name COLLATE "C"))[1] AS name,
           row_number() OVER (PARTITION BY board_id ORDER BY lower(name)) AS n
    FROM (
        SELECT board_id, name, COUNT(*) AS uses
        FROM migrated_tags
        GROUP BY board_id, name
    ) AS spellings
    GROUP BY board_id, lower(name)
) AS names;

INSERT INTO task_labels (board_id, task_id, label_id)
SELECT DISTINCT m.board_id, m.task_id, l.id
FROM migrated_tags AS m
JOIN board_labels AS l ON l.board_id = m.board_id AND lower(l.name) = lower(m.name);

DROP TABLE migrated_tags;

ALTER TABLE tasks DROP COLUMN tags;
