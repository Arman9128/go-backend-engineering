package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Arman9128/go-backend-engineering/internal/task"
)

var _ task.ArchiveStorage = (*PostgresStorage)(nil)

const (
	// taskArchivedEvent tells a board's members that a task left the board
	// for its archive.
	taskArchivedEvent = "task.archived"
	// taskRestoredEvent tells a board's members that an archived task is
	// back at the end of its column.
	taskRestoredEvent = "task.restored"
)

// lockTaskForArchive locks, in the order task moves use, the task's board,
// the task and the task's column, and checks that the actor may change the
// board's tasks. A task the actor cannot see is reported as not found.
func lockTaskForArchive(ctx context.Context, tx *sql.Tx, taskID int64, actor task.Actor) (lockedTask, []int64, error) {
	var boardID int64
	err := tx.QueryRowContext(ctx, `SELECT board_id FROM tasks WHERE id = $1`, taskID).Scan(&boardID)
	if errors.Is(err, sql.ErrNoRows) {
		return lockedTask{}, nil, task.ErrNotFound
	}
	if err != nil {
		return lockedTask{}, nil, fmt.Errorf("find task %d: %w", taskID, err)
	}

	// An administrator acts on any board; anyone else must be an owner or
	// editor of it.
	member := &actor.ID
	if actor.Admin {
		member = nil
	}
	if err := lockBoardForUpdate(ctx, tx, boardID, member); err != nil {
		if errors.Is(err, task.ErrBoardNotFound) {
			return lockedTask{}, nil, task.ErrNotFound
		}
		return lockedTask{}, nil, err
	}

	current, err := lockTaskForUpdate(ctx, tx, taskID, nil)
	if err != nil {
		return lockedTask{}, nil, err
	}
	// Tasks never change boards; the check only guards the lock order,
	// since the board was read before the task was locked.
	if current.BoardID != boardID {
		return lockedTask{}, nil, task.ErrNotFound
	}

	columnIDs, err := lockColumnTaskIDs(ctx, tx, current.StatusID)
	if err != nil {
		return lockedTask{}, nil, err
	}
	return current, columnIDs, nil
}

// ArchiveTaskContext archives an active task: it leaves its column, whose
// gap is closed, and keeps its status for a later restore. The change, the
// task.archived event and the "archived" activity entry are written in one
// transaction.
func (s *PostgresStorage) ArchiveTaskContext(ctx context.Context, actor task.Actor, taskID int64) (task.Task, error) {
	var archived task.Task
	err := s.withTx(ctx, "task archive", func(tx *sql.Tx) error {
		current, columnIDs, err := lockTaskForArchive(ctx, tx, taskID, actor)
		if err != nil {
			return err
		}
		if current.Archived {
			return fmt.Errorf("archive task %d: %w", taskID, task.ErrTaskArchived)
		}

		var archivedAt time.Time
		if err := tx.QueryRowContext(ctx, `
			UPDATE tasks SET archived_at = NOW(), archived_by = $2
			WHERE id = $1
			RETURNING archived_at
		`, taskID, actor.ID).Scan(&archivedAt); err != nil {
			return fmt.Errorf("archive task %d: %w", taskID, err)
		}

		// Close the gap the task left in its column.
		remaining := slices.DeleteFunc(columnIDs, func(id int64) bool { return id == taskID })
		if err := setColumnOrder(ctx, tx, current.StatusID, remaining); err != nil {
			return err
		}

		if err := recordTaskChange(ctx, tx, taskID, &actor.ID,
			taskArchivedEvent, map[string]any{
				"id":          taskID,
				"user_id":     current.owner(),
				"board_id":    current.BoardID,
				"status_id":   current.StatusID,
				"archived_at": archivedAt,
				"archived_by": actor.ID,
			},
			task.ActivityArchived, map[string]any{
				"status":    current.StatusName,
				"status_id": current.StatusID,
				"position":  current.Position,
			},
		); err != nil {
			return err
		}

		archived, err = readTask(ctx, tx, taskID)
		return err
	})
	if err != nil {
		return task.Task{}, err
	}
	return archived, nil
}

// RestoreTaskContext puts an archived task back at the end of its status
// column: the column it was archived from, or the board's initial column
// when that one was deleted meanwhile. The change, the task.restored event
// and the "restored" activity entry are written in one transaction.
func (s *PostgresStorage) RestoreTaskContext(ctx context.Context, actor task.Actor, taskID int64) (task.Task, error) {
	var restored task.Task
	err := s.withTx(ctx, "task restore", func(tx *sql.Tx) error {
		current, columnIDs, err := lockTaskForArchive(ctx, tx, taskID, actor)
		if err != nil {
			return err
		}
		if !current.Archived {
			return fmt.Errorf("restore task %d: %w", taskID, task.ErrNotArchived)
		}

		position := int64(len(columnIDs))
		if _, err := tx.ExecContext(ctx, `
			UPDATE tasks SET archived_at = NULL, archived_by = NULL, position = $2
			WHERE id = $1
		`, taskID, position); err != nil {
			return fmt.Errorf("restore task %d: %w", taskID, err)
		}
		// Deleting a task does not renumber its column, so the active
		// positions may have gaps: renumber the column with the restored
		// task last.
		order := append(slices.Clone(columnIDs), taskID)
		if err := setColumnOrder(ctx, tx, current.StatusID, order); err != nil {
			return err
		}

		if err := recordTaskChange(ctx, tx, taskID, &actor.ID,
			taskRestoredEvent, map[string]any{
				"id":        taskID,
				"user_id":   current.owner(),
				"board_id":  current.BoardID,
				"status_id": current.StatusID,
				"position":  position,
			},
			task.ActivityRestored, map[string]any{
				"status":    current.StatusName,
				"status_id": current.StatusID,
				"position":  position,
			},
		); err != nil {
			return err
		}

		restored, err = readTask(ctx, tx, taskID)
		return err
	})
	if err != nil {
		return task.Task{}, err
	}
	return restored, nil
}

// readTask reads a task inside a transaction.
func readTask(ctx context.Context, tx *sql.Tx, taskID int64) (task.Task, error) {
	found, err := scanTask(tx.QueryRowContext(ctx, taskSelect+`WHERE t.id = $1`, taskID))
	if err != nil {
		return task.Task{}, fmt.Errorf("read task %d: %w", taskID, err)
	}
	return found, nil
}

// escapeLike escapes the LIKE wildcards % and _, and the escape character
// \ itself, so text matches literally in LIKE ... ESCAPE '\'.
func escapeLike(text string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(text)
}

// archivedTaskFilter holds for the archived tasks of board $1 whose name
// contains the escaped text $2, ignoring case; an empty $2 matches all.
const archivedTaskFilter = `
	t.board_id = $1 AND t.archived_at IS NOT NULL
	AND ($2 = '' OR t.name ILIKE '%' || $2 || '%' ESCAPE '\')
`

// ListArchivedTasksContext lists a board's archived tasks, most recently
// archived first. The access check, the count and the page are read in one
// read-only REPEATABLE READ transaction.
func (s *PostgresStorage) ListArchivedTasksContext(
	ctx context.Context,
	actor task.Actor,
	boardID int64,
	search string,
	limit, offset int,
) ([]task.Task, int, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	if !task.ValidPage(limit, offset) {
		return nil, 0, fmt.Errorf("list archived tasks: invalid pagination: %w", task.ErrInvalidArchiveQuery)
	}

	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return nil, 0, fmt.Errorf("begin archived task list transaction: %w", err)
	}
	defer tx.Rollback()

	// Members of any role read the archive; administrators read any board's.
	if _, err := boardAccess(ctx, tx, boardID, actor); err != nil {
		return nil, 0, err
	}

	pattern := escapeLike(search)
	var total int
	if err := tx.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM tasks AS t WHERE `+archivedTaskFilter,
		boardID, pattern).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count archived tasks of board %d: %w", boardID, err)
	}

	rows, err := tx.QueryContext(ctx, taskSelect+`
		WHERE `+archivedTaskFilter+`
		ORDER BY t.archived_at DESC, t.id DESC
		LIMIT $3 OFFSET $4
	`, boardID, pattern, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list archived tasks of board %d: %w", boardID, err)
	}
	defer rows.Close()

	items := make([]task.Task, 0)
	for rows.Next() {
		found, err := scanTask(rows)
		if err != nil {
			return nil, 0, fmt.Errorf("scan archived task: %w", err)
		}
		items = append(items, found)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate archived tasks of board %d: %w", boardID, err)
	}
	if err := rows.Close(); err != nil {
		return nil, 0, fmt.Errorf("close archived task rows: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, 0, fmt.Errorf("commit archived task list transaction: %w", err)
	}
	return items, total, nil
}
