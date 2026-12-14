package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Arman9128/go-backend-engineering/internal/task"
)

var _ task.LabelStorage = (*PostgresStorage)(nil)

// labelsChangedEvent is published after every change to a board's labels;
// clients reload the board, whose cards show the labels.
const labelsChangedEvent = "board.labels_changed"

// taskLabelsColumn selects the labels of the task with alias t as a JSON
// array, in name order.
const taskLabelsColumn = `
	COALESCE((
		SELECT jsonb_agg(jsonb_build_object('id', l.id, 'name', l.name, 'color', l.color)
		                 ORDER BY lower(l.name), l.id)
		FROM task_labels AS tl
		JOIN board_labels AS l ON l.id = tl.label_id
		WHERE tl.task_id = t.id
	), '[]'::jsonb)`

// decodeLabels decodes a taskLabelsColumn value.
func decodeLabels(raw []byte) ([]task.LabelRef, error) {
	labels := []task.LabelRef{}
	if err := json.Unmarshal(raw, &labels); err != nil {
		return nil, fmt.Errorf("decode task labels: %w", err)
	}
	return labels, nil
}

// taskLabels returns the labels of a task, in name order.
func taskLabels(ctx context.Context, q rowQueryer, taskID int64) ([]task.LabelRef, error) {
	var raw []byte
	if err := q.QueryRowContext(ctx, `SELECT `+taskLabelsColumn+` FROM tasks AS t WHERE t.id = $1`, taskID).Scan(&raw); err != nil {
		return nil, fmt.Errorf("read labels of task %d: %w", taskID, err)
	}
	return decodeLabels(raw)
}

// resolveLabels returns the labels with the given IDs, in name order, and
// share-locks them so they cannot be deleted before the transaction ends.
// Every ID must name a label of the board.
func resolveLabels(ctx context.Context, tx *sql.Tx, boardID int64, ids []int64) ([]task.LabelRef, error) {
	labels := []task.LabelRef{}
	if len(ids) == 0 {
		return labels, nil
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT id, name, color FROM board_labels
		WHERE board_id = $1 AND id = ANY($2)
		ORDER BY lower(name), id
		FOR SHARE
	`, boardID, ids)
	if err != nil {
		return nil, fmt.Errorf("resolve labels of board %d: %w", boardID, err)
	}
	defer rows.Close()
	for rows.Next() {
		var label task.LabelRef
		if err := rows.Scan(&label.ID, &label.Name, &label.Color); err != nil {
			return nil, fmt.Errorf("scan label of board %d: %w", boardID, err)
		}
		labels = append(labels, label)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate labels of board %d: %w", boardID, err)
	}
	if len(labels) != len(ids) {
		return nil, fmt.Errorf("board %d: %w", boardID, task.ErrLabelNotFound)
	}
	return labels, nil
}

// setTaskLabels replaces a task's labels.
func setTaskLabels(ctx context.Context, tx *sql.Tx, boardID, taskID int64, labels []task.LabelRef) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM task_labels WHERE task_id = $1`, taskID); err != nil {
		return fmt.Errorf("clear labels of task %d: %w", taskID, err)
	}
	if len(labels) == 0 {
		return nil
	}
	ids := make([]int64, 0, len(labels))
	for _, label := range labels {
		ids = append(ids, label.ID)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO task_labels (board_id, task_id, label_id)
		SELECT $1, $2, unnest($3::bigint[])
	`, boardID, taskID, ids); err != nil {
		return fmt.Errorf("label task %d: %w", taskID, err)
	}
	return nil
}

// labelNames lists label names for activity entries.
func labelNames(labels []task.LabelRef) string {
	names := make([]string, 0, len(labels))
	for _, label := range labels {
		names = append(names, label.Name)
	}
	return strings.Join(names, ", ")
}

// boardLabelSelect selects the columns scanBoardLabel reads. The task count
// covers active tasks only, like the board's other counts.
const boardLabelSelect = `
	SELECT l.id, l.board_id, l.name, l.color,
	       (SELECT COUNT(*) FROM task_labels AS tl
	        JOIN tasks AS t ON t.id = tl.task_id
	        WHERE tl.label_id = l.id AND t.archived_at IS NULL),
	       l.created_at, l.updated_at
	FROM board_labels AS l
`

func scanBoardLabel(row rowScanner) (task.Label, error) {
	var label task.Label
	err := row.Scan(&label.ID, &label.BoardID, &label.Name, &label.Color, &label.TaskCount, &label.CreatedAt, &label.UpdatedAt)
	return label, err
}

func getBoardLabel(ctx context.Context, q rowQueryer, boardID, labelID int64) (task.Label, error) {
	label, err := scanBoardLabel(q.QueryRowContext(ctx, boardLabelSelect+`
		WHERE l.id = $1 AND l.board_id = $2
	`, labelID, boardID))
	if errors.Is(err, sql.ErrNoRows) {
		return task.Label{}, fmt.Errorf("label %d: %w", labelID, task.ErrLabelNotFound)
	}
	if err != nil {
		return task.Label{}, fmt.Errorf("read label %d: %w", labelID, err)
	}
	return label, nil
}

// lockBoardForLabels locks a board against concurrent label changes and
// checks that the actor may change its labels: an owner, an editor or an
// administrator. The lock does not block task writes, whose foreign keys
// only key-share-lock the board.
func lockBoardForLabels(ctx context.Context, tx *sql.Tx, boardID int64, actor task.Actor) error {
	var role string
	err := tx.QueryRowContext(ctx, `
		SELECT COALESCE(m.role, '')
		FROM boards AS b
		LEFT JOIN board_members AS m ON m.board_id = b.id AND m.user_id = $2
		WHERE b.id = $1
		FOR NO KEY UPDATE OF b
	`, boardID, actor.ID).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("board %d: %w", boardID, task.ErrBoardNotFound)
	}
	if err != nil {
		return fmt.Errorf("lock board %d: %w", boardID, err)
	}
	switch {
	case actor.Admin, task.CanEditBoard(role):
		return nil
	case role == "":
		return fmt.Errorf("board %d: %w", boardID, task.ErrBoardNotFound)
	default:
		return fmt.Errorf("change labels of board %d: %w", boardID, task.ErrForbidden)
	}
}

func labelWriteError(boardID int64, err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "idx_board_labels_board_name" {
		return fmt.Errorf("board %d: %w", boardID, task.ErrLabelExists)
	}
	return fmt.Errorf("save label of board %d: %w", boardID, err)
}

func recordLabelChange(ctx context.Context, tx *sql.Tx, boardID int64, actor task.Actor, change string, labelID int64) error {
	return insertOutboxEvent(ctx, tx, "board", boardID, labelsChangedEvent, map[string]any{
		"board_id": boardID,
		"actor_id": actor.ID,
		"change":   change,
		"label_id": labelID,
	})
}

func (s *PostgresStorage) ListBoardLabelsContext(ctx context.Context, actor task.Actor, boardID int64) ([]task.Label, error) {
	if _, err := taskAccess(ctx, s.db, boardID, actor); err != nil {
		if errors.Is(err, task.ErrNotFound) {
			return nil, fmt.Errorf("board %d: %w", boardID, task.ErrBoardNotFound)
		}
		return nil, err
	}
	var exists bool
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM boards WHERE id = $1)`, boardID).Scan(&exists); err != nil {
		return nil, fmt.Errorf("check board %d: %w", boardID, err)
	}
	if !exists {
		return nil, fmt.Errorf("board %d: %w", boardID, task.ErrBoardNotFound)
	}

	rows, err := s.db.QueryContext(ctx, boardLabelSelect+`
		WHERE l.board_id = $1
		ORDER BY lower(l.name), l.id
	`, boardID)
	if err != nil {
		return nil, fmt.Errorf("list labels of board %d: %w", boardID, err)
	}
	defer rows.Close()

	labels := []task.Label{}
	for rows.Next() {
		label, err := scanBoardLabel(rows)
		if err != nil {
			return nil, fmt.Errorf("scan label of board %d: %w", boardID, err)
		}
		labels = append(labels, label)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate labels of board %d: %w", boardID, err)
	}
	return labels, nil
}

func (s *PostgresStorage) CreateBoardLabelContext(
	ctx context.Context,
	actor task.Actor,
	boardID int64,
	draft task.LabelDraft,
) (task.Label, error) {
	if draft.Name == nil || draft.Color == nil {
		return task.Label{}, fmt.Errorf("create board label: %w", task.ErrInvalidLabel)
	}

	var created task.Label
	err := s.withTx(ctx, "label creation", func(tx *sql.Tx) error {
		if err := lockBoardForLabels(ctx, tx, boardID, actor); err != nil {
			return err
		}
		var count int
		if err := tx.QueryRowContext(ctx, `
			SELECT COUNT(*) FROM board_labels WHERE board_id = $1
		`, boardID).Scan(&count); err != nil {
			return fmt.Errorf("count labels of board %d: %w", boardID, err)
		}
		if count >= task.MaxBoardLabels {
			return fmt.Errorf("a board may have at most %d labels: %w", task.MaxBoardLabels, task.ErrInvalidLabel)
		}

		var id int64
		if err := tx.QueryRowContext(ctx, `
			INSERT INTO board_labels (board_id, name, color) VALUES ($1, $2, $3)
			RETURNING id
		`, boardID, *draft.Name, *draft.Color).Scan(&id); err != nil {
			return labelWriteError(boardID, err)
		}
		var err error
		if created, err = getBoardLabel(ctx, tx, boardID, id); err != nil {
			return err
		}
		return recordLabelChange(ctx, tx, boardID, actor, "created", id)
	})
	if err != nil {
		return task.Label{}, err
	}
	return created, nil
}

func (s *PostgresStorage) UpdateBoardLabelContext(
	ctx context.Context,
	actor task.Actor,
	boardID, labelID int64,
	draft task.LabelDraft,
) (task.Label, error) {
	var updated task.Label
	err := s.withTx(ctx, "label update", func(tx *sql.Tx) error {
		if err := lockBoardForLabels(ctx, tx, boardID, actor); err != nil {
			return err
		}
		result, err := tx.ExecContext(ctx, `
			UPDATE board_labels
			SET name = COALESCE($3, name), color = COALESCE($4, color), updated_at = NOW()
			WHERE id = $1 AND board_id = $2
		`, labelID, boardID, draft.Name, draft.Color)
		if err != nil {
			return labelWriteError(boardID, err)
		}
		if affected, err := result.RowsAffected(); err != nil {
			return fmt.Errorf("update label %d: %w", labelID, err)
		} else if affected == 0 {
			return fmt.Errorf("label %d: %w", labelID, task.ErrLabelNotFound)
		}
		if updated, err = getBoardLabel(ctx, tx, boardID, labelID); err != nil {
			return err
		}
		return recordLabelChange(ctx, tx, boardID, actor, "updated", labelID)
	})
	if err != nil {
		return task.Label{}, err
	}
	return updated, nil
}

// DeleteBoardLabelContext deletes a label; tasks lose it.
func (s *PostgresStorage) DeleteBoardLabelContext(ctx context.Context, actor task.Actor, boardID, labelID int64) error {
	return s.withTx(ctx, "label deletion", func(tx *sql.Tx) error {
		if err := lockBoardForLabels(ctx, tx, boardID, actor); err != nil {
			return err
		}
		result, err := tx.ExecContext(ctx, `
			DELETE FROM board_labels WHERE id = $1 AND board_id = $2
		`, labelID, boardID)
		if err != nil {
			return fmt.Errorf("delete label %d: %w", labelID, err)
		}
		if affected, err := result.RowsAffected(); err != nil {
			return fmt.Errorf("delete label %d: %w", labelID, err)
		} else if affected == 0 {
			return fmt.Errorf("label %d: %w", labelID, task.ErrLabelNotFound)
		}
		return recordLabelChange(ctx, tx, boardID, actor, "deleted", labelID)
	})
}
