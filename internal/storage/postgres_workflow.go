package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Arman9128/go-backend-engineering/internal/task"
)

var (
	_ task.WorkflowStorage      = (*PostgresStorage)(nil)
	_ task.BoardActivityStorage = (*PostgresStorage)(nil)
)

// workflowChangedEvent is published after every change to a board's
// statuses; clients reload the board's columns and tasks when they get it.
const workflowChangedEvent = "board.workflow_changed"

// boardStatusSelect selects the columns scanBoardStatus reads. The task
// count covers active tasks only: archived tasks are not in the column.
const boardStatusSelect = `
	SELECT s.id, s.board_id, s.name, s.color, s.position, s.is_initial, s.is_final,
	       (SELECT COUNT(*) FROM tasks AS t WHERE t.status_id = s.id AND t.archived_at IS NULL),
	       s.created_at, s.updated_at
	FROM board_statuses AS s
`

func scanBoardStatus(row rowScanner) (task.BoardStatus, error) {
	var status task.BoardStatus
	err := row.Scan(
		&status.ID,
		&status.BoardID,
		&status.Name,
		&status.Color,
		&status.Position,
		&status.IsInitial,
		&status.IsFinal,
		&status.TaskCount,
		&status.CreatedAt,
		&status.UpdatedAt,
	)
	return status, err
}

func listBoardStatuses(ctx context.Context, q interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, boardID int64) ([]task.BoardStatus, error) {
	rows, err := q.QueryContext(ctx, boardStatusSelect+`
		WHERE s.board_id = $1
		ORDER BY s.position ASC, s.id ASC
	`, boardID)
	if err != nil {
		return nil, fmt.Errorf("list statuses of board %d: %w", boardID, err)
	}
	defer rows.Close()

	statuses := make([]task.BoardStatus, 0)
	for rows.Next() {
		status, err := scanBoardStatus(rows)
		if err != nil {
			return nil, fmt.Errorf("scan status of board %d: %w", boardID, err)
		}
		statuses = append(statuses, status)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate statuses of board %d: %w", boardID, err)
	}
	return statuses, nil
}

func (s *PostgresStorage) ListBoardStatusesContext(
	ctx context.Context,
	actor task.Actor,
	boardID int64,
) ([]task.BoardStatus, error) {
	if _, err := boardAccess(ctx, s.db, boardID, actor); err != nil {
		return nil, err
	}
	return listBoardStatuses(ctx, s.db, boardID)
}

func (s *PostgresStorage) CreateBoardStatusContext(
	ctx context.Context,
	actor task.Actor,
	boardID int64,
	draft task.StatusDraft,
) (task.BoardStatus, error) {
	if draft.Name == nil || draft.Color == nil {
		return task.BoardStatus{}, fmt.Errorf("create board status: %w", task.ErrInvalidStatus)
	}

	var created task.BoardStatus
	err := s.withTx(ctx, "status creation", func(tx *sql.Tx) error {
		if err := lockBoardAsOwner(ctx, tx, boardID, actor); err != nil {
			return err
		}

		var count int
		if err := tx.QueryRowContext(ctx, `
			SELECT COUNT(*) FROM board_statuses WHERE board_id = $1
		`, boardID).Scan(&count); err != nil {
			return fmt.Errorf("count statuses of board %d: %w", boardID, err)
		}
		if count >= task.MaxBoardStatuses {
			return fmt.Errorf("board %d already has %d statuses: %w", boardID, count, task.ErrWorkflowConflict)
		}

		initial := draft.IsInitial != nil && *draft.IsInitial
		if initial {
			if err := clearStatusFlag(ctx, tx, boardID, "is_initial"); err != nil {
				return err
			}
		}
		final := draft.IsFinal != nil && *draft.IsFinal
		if final {
			if err := clearStatusFlag(ctx, tx, boardID, "is_final"); err != nil {
				return err
			}
		}

		var id int64
		err := tx.QueryRowContext(ctx, `
			INSERT INTO board_statuses (board_id, name, color, position, is_initial, is_final)
			VALUES ($1, $2, $3, $4, $5, $6)
			RETURNING id
		`, boardID, *draft.Name, *draft.Color, count, initial, final).Scan(&id)
		if err != nil {
			return statusWriteError(boardID, err)
		}

		if created, err = getBoardStatus(ctx, tx, boardID, id); err != nil {
			return err
		}
		return recordWorkflowChange(ctx, tx, boardID, actor, task.BoardActivityStatusCreated, created.ID, map[string]any{
			"status_id":  created.ID,
			"name":       created.Name,
			"color":      created.Color,
			"is_initial": created.IsInitial,
			"is_final":   created.IsFinal,
		})
	})
	if err != nil {
		return task.BoardStatus{}, err
	}
	return created, nil
}

func (s *PostgresStorage) UpdateBoardStatusContext(
	ctx context.Context,
	actor task.Actor,
	boardID, statusID int64,
	draft task.StatusDraft,
) (task.BoardStatus, error) {
	var updated task.BoardStatus
	err := s.withTx(ctx, "status update", func(tx *sql.Tx) error {
		if err := lockBoardAsOwner(ctx, tx, boardID, actor); err != nil {
			return err
		}
		previous, err := getBoardStatus(ctx, tx, boardID, statusID)
		if err != nil {
			return err
		}

		if draft.IsInitial != nil && *draft.IsInitial {
			if err := clearStatusFlag(ctx, tx, boardID, "is_initial"); err != nil {
				return err
			}
		}
		if draft.IsFinal != nil && *draft.IsFinal {
			if err := clearStatusFlag(ctx, tx, boardID, "is_final"); err != nil {
				return err
			}
		}

		// A nil field keeps its value. IsInitial and IsFinal can only be
		// set to true: the service rejects false.
		if _, err := tx.ExecContext(ctx, `
			UPDATE board_statuses
			SET name = COALESCE($3, name),
			    color = COALESCE($4, color),
			    is_initial = is_initial OR COALESCE($5, FALSE),
			    is_final = is_final OR COALESCE($6, FALSE),
			    updated_at = NOW()
			WHERE id = $1 AND board_id = $2
		`, statusID, boardID, draft.Name, draft.Color, draft.IsInitial, draft.IsFinal); err != nil {
			return statusWriteError(boardID, err)
		}

		if updated, err = getBoardStatus(ctx, tx, boardID, statusID); err != nil {
			return err
		}
		return recordWorkflowChange(ctx, tx, boardID, actor, task.BoardActivityStatusUpdated, statusID,
			statusUpdateDetails(previous, updated))
	})
	if err != nil {
		return task.BoardStatus{}, err
	}
	return updated, nil
}

// ReorderBoardStatusesContext sets the column order. statusIDs must list
// every status of the board exactly once; a list built from an outdated
// view fails with task.ErrWorkflowConflict.
func (s *PostgresStorage) ReorderBoardStatusesContext(
	ctx context.Context,
	actor task.Actor,
	boardID int64,
	statusIDs []int64,
) ([]task.BoardStatus, error) {
	var statuses []task.BoardStatus
	err := s.withTx(ctx, "status reorder", func(tx *sql.Tx) error {
		if err := lockBoardAsOwner(ctx, tx, boardID, actor); err != nil {
			return err
		}

		current, err := listBoardStatuses(ctx, tx, boardID)
		if err != nil {
			return err
		}
		currentIDs := make([]int64, len(current))
		for i, status := range current {
			currentIDs[i] = status.ID
		}
		if !sameTaskIDSet(currentIDs, statusIDs) {
			return fmt.Errorf("reorder statuses of board %d: list does not match the board: %w", boardID, task.ErrWorkflowConflict)
		}

		if err := setStatusOrder(ctx, tx, boardID, statusIDs); err != nil {
			return err
		}
		if statuses, err = listBoardStatuses(ctx, tx, boardID); err != nil {
			return err
		}
		newIDs := make([]int64, len(statuses))
		for i, status := range statuses {
			newIDs[i] = status.ID
		}
		return recordWorkflowChange(ctx, tx, boardID, actor, task.BoardActivityStatusesReordered, 0, map[string]any{
			"old_order": currentIDs,
			"new_order": newIDs,
		})
	})
	if err != nil {
		return nil, err
	}
	return statuses, nil
}

// DeleteBoardStatusContext deletes a status. Its active tasks move to the
// end of the target status, keeping their order, with a "moved" activity
// entry each. Its archived tasks move to the board's initial status, also
// with a "moved" entry each, so a later restore puts them there; they do
// not count as tasks of the status, so a status holding only archived
// tasks needs no target. The board's last status, its initial status and
// its final status cannot be deleted.
func (s *PostgresStorage) DeleteBoardStatusContext(
	ctx context.Context,
	actor task.Actor,
	deletion task.StatusDeletion,
) error {
	boardID, statusID, targetID := deletion.BoardID, deletion.StatusID, deletion.TargetStatusID

	return s.withTx(ctx, "status deletion", func(tx *sql.Tx) error {
		if err := lockBoardAsOwner(ctx, tx, boardID, actor); err != nil {
			return err
		}

		status, err := getBoardStatus(ctx, tx, boardID, statusID)
		if err != nil {
			return err
		}
		if status.IsInitial {
			return fmt.Errorf("delete the initial status; make another status initial first: %w", task.ErrWorkflowConflict)
		}
		if status.IsFinal {
			return fmt.Errorf("delete the final status; make another status final first: %w", task.ErrWorkflowConflict)
		}

		if status.TaskCount > 0 {
			if targetID == 0 {
				return fmt.Errorf("status %d has %d tasks; choose where to move them: %w", statusID, status.TaskCount, task.ErrWorkflowConflict)
			}
			if err := moveStatusTasks(ctx, tx, boardID, status, targetID, actor); err != nil {
				return err
			}
		}
		if err := remapArchivedStatusTasks(ctx, tx, boardID, status, actor); err != nil {
			return err
		}

		if _, err := tx.ExecContext(ctx, `
			DELETE FROM board_statuses WHERE id = $1 AND board_id = $2
		`, statusID, boardID); err != nil {
			return fmt.Errorf("delete status %d: %w", statusID, err)
		}

		// Close the gap in the column order.
		remaining, err := listBoardStatuses(ctx, tx, boardID)
		if err != nil {
			return err
		}
		ids := make([]int64, len(remaining))
		for i, remainingStatus := range remaining {
			ids[i] = remainingStatus.ID
		}
		if err := setStatusOrder(ctx, tx, boardID, ids); err != nil {
			return err
		}

		details := map[string]any{
			"status_id": statusID,
			"name":      status.Name,
		}
		if status.TaskCount > 0 {
			details["target_status_id"] = targetID
			details["moved_tasks"] = status.TaskCount
		}
		return recordWorkflowChange(ctx, tx, boardID, actor, task.BoardActivityStatusDeleted, statusID, details)
	})
}

// statusUpdateDetails describes a status update: the fields that changed,
// with their old and new values. The status's current name is included so
// the entry can be read without looking the status up.
func statusUpdateDetails(previous, updated task.BoardStatus) map[string]any {
	oldValues := map[string]any{}
	newValues := map[string]any{}
	if previous.Name != updated.Name {
		oldValues["name"], newValues["name"] = previous.Name, updated.Name
	}
	if previous.Color != updated.Color {
		oldValues["color"], newValues["color"] = previous.Color, updated.Color
	}
	if previous.IsInitial != updated.IsInitial {
		oldValues["is_initial"], newValues["is_initial"] = previous.IsInitial, updated.IsInitial
	}
	if previous.IsFinal != updated.IsFinal {
		oldValues["is_final"], newValues["is_final"] = previous.IsFinal, updated.IsFinal
	}
	return map[string]any{
		"status_id": updated.ID,
		"name":      updated.Name,
		"old":       oldValues,
		"new":       newValues,
	}
}

// moveStatusTasks moves every task of status to the end of the target
// status of the same board, in their current order.
func moveStatusTasks(
	ctx context.Context,
	tx *sql.Tx,
	boardID int64,
	status task.BoardStatus,
	targetID int64,
	actor task.Actor,
) error {
	targetName, err := boardStatusName(ctx, tx, boardID, targetID)
	if err != nil {
		return fmt.Errorf("move tasks of the deleted status: %w", err)
	}

	sourceIDs, err := lockColumnTaskIDs(ctx, tx, status.ID)
	if err != nil {
		return err
	}
	targetIDs, err := lockColumnTaskIDs(ctx, tx, targetID)
	if err != nil {
		return err
	}

	if _, err := tx.ExecContext(ctx, `
		UPDATE tasks SET status_id = $1 WHERE status_id = $2 AND archived_at IS NULL
	`, targetID, status.ID); err != nil {
		return fmt.Errorf("move tasks of status %d: %w", status.ID, err)
	}
	if err := setColumnOrder(ctx, tx, targetID, append(targetIDs, sourceIDs...)); err != nil {
		return err
	}

	// One activity entry per moved task, written in a single statement.
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO task_activity (task_id, actor_id, action, details)
		SELECT moved.id, $2, 'moved', jsonb_build_object(
		    'old_status', $3::text,
		    'new_status', $4::text,
		    'old_status_id', $5::bigint,
		    'new_status_id', $6::bigint,
		    'reason', 'status_deleted'
		)
		FROM unnest($1::bigint[]) AS moved(id)
	`, sourceIDs, actor.ID, status.Name, targetName, status.ID, targetID); err != nil {
		return fmt.Errorf("record moves of status %d: %w", status.ID, err)
	}
	return nil
}

// remapArchivedStatusTasks moves the archived tasks of a status that is
// being deleted to the board's initial status, where a restore will put
// them, and records a "moved" activity entry for each. Their positions are
// left alone: a restore appends the task to the end of the column.
func remapArchivedStatusTasks(
	ctx context.Context,
	tx *sql.Tx,
	boardID int64,
	status task.BoardStatus,
	actor task.Actor,
) error {
	var initialID int64
	var initialName string
	if err := tx.QueryRowContext(ctx, `
		SELECT id, name FROM board_statuses WHERE board_id = $1 AND is_initial
	`, boardID).Scan(&initialID, &initialName); err != nil {
		return fmt.Errorf("get initial status of board %d: %w", boardID, err)
	}

	// One statement moves the tasks and writes their activity entries.
	if _, err := tx.ExecContext(ctx, `
		WITH remapped AS (
		    UPDATE tasks SET status_id = $1
		    WHERE status_id = $2 AND archived_at IS NOT NULL
		    RETURNING id
		)
		INSERT INTO task_activity (task_id, actor_id, action, details)
		SELECT remapped.id, $3, 'moved', jsonb_build_object(
		    'old_status', $4::text,
		    'new_status', $5::text,
		    'old_status_id', $2::bigint,
		    'new_status_id', $1::bigint,
		    'reason', 'status_deleted'
		)
		FROM remapped
	`, initialID, status.ID, actor.ID, status.Name, initialName); err != nil {
		return fmt.Errorf("move archived tasks of status %d: %w", status.ID, err)
	}
	return nil
}

// lockBoardAsOwner locks the board row and fails unless the actor owns the
// board or is an administrator, so workflow changes on a board are
// serialized with each other and with task moves.
func lockBoardAsOwner(ctx context.Context, tx *sql.Tx, boardID int64, actor task.Actor) error {
	var role string
	err := tx.QueryRowContext(ctx, `
		SELECT COALESCE(m.role, '')
		FROM boards AS b
		LEFT JOIN board_members AS m ON m.board_id = b.id AND m.user_id = $2
		WHERE b.id = $1
		FOR UPDATE OF b
	`, boardID, actor.ID).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("board %d: %w", boardID, task.ErrBoardNotFound)
	}
	if err != nil {
		return fmt.Errorf("lock board %d: %w", boardID, err)
	}

	switch {
	case actor.Admin, role == task.BoardRoleOwner:
		return nil
	case role == "":
		return fmt.Errorf("board %d: %w", boardID, task.ErrBoardNotFound)
	default:
		return fmt.Errorf("manage workflow of board %d: %w", boardID, task.ErrForbidden)
	}
}

func getBoardStatus(ctx context.Context, tx *sql.Tx, boardID, statusID int64) (task.BoardStatus, error) {
	status, err := scanBoardStatus(tx.QueryRowContext(ctx, boardStatusSelect+`
		WHERE s.id = $1 AND s.board_id = $2
	`, statusID, boardID))
	if errors.Is(err, sql.ErrNoRows) {
		return task.BoardStatus{}, fmt.Errorf("status %d: %w", statusID, task.ErrStatusNotFound)
	}
	if err != nil {
		return task.BoardStatus{}, fmt.Errorf("get status %d of board %d: %w", statusID, boardID, err)
	}
	return status, nil
}

// clearStatusFlag unsets is_initial or is_final on the board, before
// another status takes it: a board has one status with each flag.
func clearStatusFlag(ctx context.Context, tx *sql.Tx, boardID int64, flag string) error {
	if flag != "is_initial" && flag != "is_final" {
		return fmt.Errorf("clear status flag: unknown flag %q", flag)
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE board_statuses SET `+flag+` = FALSE, updated_at = NOW()
		WHERE board_id = $1 AND `+flag+`
	`, boardID); err != nil {
		return fmt.Errorf("clear %s status of board %d: %w", flag, boardID, err)
	}
	return nil
}

func setStatusOrder(ctx context.Context, tx *sql.Tx, boardID int64, statusIDs []int64) error {
	if _, err := tx.ExecContext(ctx, `
		UPDATE board_statuses AS s
		SET position = ordered.ordinality - 1
		FROM unnest($1::bigint[]) WITH ORDINALITY AS ordered(id, ordinality)
		WHERE s.id = ordered.id AND s.board_id = $2 AND s.position <> ordered.ordinality - 1
	`, statusIDs, boardID); err != nil {
		return fmt.Errorf("order statuses of board %d: %w", boardID, err)
	}
	return nil
}

// statusWriteError reports a duplicate name as task.ErrStatusExists.
func statusWriteError(boardID int64, err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "idx_board_statuses_board_name" {
		return fmt.Errorf("board %d: %w", boardID, task.ErrStatusExists)
	}
	return fmt.Errorf("save status of board %d: %w", boardID, err)
}

// recordWorkflowChange writes the board_activity entry of a workflow change
// and queues the board.workflow_changed event, in the transaction of the
// change itself. The board is the event's aggregate, so a board's workflow
// events stay in order.
func recordWorkflowChange(
	ctx context.Context,
	tx *sql.Tx,
	boardID int64,
	actor task.Actor,
	change string,
	statusID int64,
	details map[string]any,
) error {
	encoded, err := json.Marshal(details)
	if err != nil {
		return fmt.Errorf("marshal %s activity: %w", change, err)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO board_activity (board_id, actor_id, action, details)
		VALUES ($1, $2, $3, $4)
	`, boardID, actor.ID, change, string(encoded)); err != nil {
		return fmt.Errorf("save %s activity of board %d: %w", change, boardID, err)
	}

	payload := map[string]any{
		"board_id": boardID,
		"actor_id": actor.ID,
		"change":   change,
	}
	if statusID > 0 {
		payload["status_id"] = statusID
	}
	return insertOutboxEvent(ctx, tx, "board", boardID, workflowChangedEvent, payload)
}

// ListBoardActivityContext lists the workflow history of a board, newest
// first. Members of any role read the history of a board that exists.
// Administrators also read the history of a deleted board, as long as any
// remains. Everyone else gets task.ErrBoardNotFound, as for the board.
func (s *PostgresStorage) ListBoardActivityContext(
	ctx context.Context,
	actor task.Actor,
	boardID int64,
	limit, offset int,
) ([]task.BoardActivity, int, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	if !task.ValidPage(limit, offset) {
		return nil, 0, fmt.Errorf("list board activity: invalid pagination")
	}

	// One snapshot for the access check, the count and the page.
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return nil, 0, fmt.Errorf("begin board activity list transaction: %w", err)
	}
	defer tx.Rollback()

	if actor.Admin {
		var visible bool
		if err := tx.QueryRowContext(ctx, `
			SELECT EXISTS (SELECT 1 FROM boards WHERE id = $1)
			    OR EXISTS (SELECT 1 FROM board_activity WHERE board_id = $1)
		`, boardID).Scan(&visible); err != nil {
			return nil, 0, fmt.Errorf("check board %d for activity: %w", boardID, err)
		}
		if !visible {
			return nil, 0, fmt.Errorf("board %d: %w", boardID, task.ErrBoardNotFound)
		}
	} else if _, err := boardAccess(ctx, tx, boardID, actor); err != nil {
		return nil, 0, err
	}

	var total int
	if err := tx.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM board_activity WHERE board_id = $1
	`, boardID).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count activity of board %d: %w", boardID, err)
	}

	rows, err := tx.QueryContext(ctx, `
		SELECT a.id, a.board_id, a.actor_id, COALESCE(u.name, ''), a.action, a.details, a.created_at
		FROM board_activity AS a
		LEFT JOIN users AS u ON u.id = a.actor_id
		WHERE a.board_id = $1
		ORDER BY a.created_at DESC, a.id DESC
		LIMIT $2 OFFSET $3
	`, boardID, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list activity of board %d: %w", boardID, err)
	}
	defer rows.Close()

	items := make([]task.BoardActivity, 0)
	for rows.Next() {
		var (
			activity task.BoardActivity
			actorID  sql.NullString
			details  []byte
		)
		if err := rows.Scan(
			&activity.ID,
			&activity.BoardID,
			&actorID,
			&activity.ActorName,
			&activity.Action,
			&details,
			&activity.CreatedAt,
		); err != nil {
			return nil, 0, fmt.Errorf("scan activity of board %d: %w", boardID, err)
		}
		if actorID.Valid {
			parsed, err := uuid.Parse(actorID.String)
			if err != nil {
				return nil, 0, fmt.Errorf("parse board activity actor ID: %w", err)
			}
			activity.ActorID = &parsed
		}
		if err := json.Unmarshal(details, &activity.Details); err != nil {
			return nil, 0, fmt.Errorf("decode board activity details: %w", err)
		}
		items = append(items, activity)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate activity of board %d: %w", boardID, err)
	}
	if err := rows.Close(); err != nil {
		return nil, 0, fmt.Errorf("close board activity rows: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, 0, fmt.Errorf("commit board activity list transaction: %w", err)
	}
	return items, total, nil
}
