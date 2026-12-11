-- A board marks one status as final: its tasks are done. Project analytics
-- and the overdue marks used the board's last column instead, so adding a
-- column after Done, or reordering, silently changed what counted as done.
ALTER TABLE board_statuses
    ADD COLUMN is_final BOOLEAN NOT NULL DEFAULT FALSE;

-- Keep today's meaning: each board's last column becomes its final status.
UPDATE board_statuses AS s
SET is_final = TRUE
FROM (
    SELECT DISTINCT ON (board_id) id
    FROM board_statuses
    ORDER BY board_id, position DESC, id DESC
) AS last
WHERE s.id = last.id;

CREATE UNIQUE INDEX idx_board_statuses_one_final
    ON board_statuses (board_id)
    WHERE is_final;

-- New boards: Done is final.
CREATE OR REPLACE FUNCTION create_default_board_statuses() RETURNS trigger AS $$
BEGIN
    INSERT INTO board_statuses (board_id, name, color, position, is_initial, is_final)
    VALUES
        (NEW.id, 'Pending',        '#8490a3', 0, TRUE,  FALSE),
        (NEW.id, 'Assigned',       '#8b5cf6', 1, FALSE, FALSE),
        (NEW.id, 'In Development', '#5b67e8', 2, FALSE, FALSE),
        (NEW.id, 'Code Review',    '#d97706', 3, FALSE, FALSE),
        (NEW.id, 'Testing',        '#0891b2', 4, FALSE, FALSE),
        (NEW.id, 'Returned',       '#d14343', 5, FALSE, FALSE),
        (NEW.id, 'Done',           '#2f9e6b', 6, FALSE, TRUE);
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
