package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/Arman9128/go-backend-engineering/internal/task"
	"github.com/google/uuid"
)

type PostgresStorage struct {
	db *sql.DB
}

func NewPostgresStorage(db *sql.DB) *PostgresStorage {
	return &PostgresStorage{
		db: db,
	}
}

func (s *PostgresStorage) Save(taskData *task.Task) error {
	return s.saveContext(context.Background(), taskData, nil)
}

func (s *PostgresStorage) SaveForUserContext(ctx context.Context, taskData *task.Task) error {
	if taskData == nil || taskData.UserID == nil || *taskData.UserID == uuid.Nil {
		return fmt.Errorf("save user task: valid user ID is required")
	}

	return s.saveContext(ctx, taskData, taskData.UserID)
}

func (s *PostgresStorage) saveContext(ctx context.Context, taskData *task.Task, userID *uuid.UUID) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if taskData == nil {
		return fmt.Errorf("save task: task is nil")
	}

	tags := taskData.Tags
	if tags == nil {
		tags = []string{}
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin task transaction: %w", err)
	}
	defer tx.Rollback()

	var taskID int64
	var createdAt time.Time
	var boardID *int64
	var position int64

	if userID == nil {
		err = tx.QueryRowContext(ctx, `
			SELECT COALESCE(MAX(position), -1) + 1
			FROM tasks
			WHERE board_id IS NULL AND status = $1
		`, taskData.Status).Scan(&position)
		if err == nil {
			err = tx.QueryRowContext(ctx, `
				INSERT INTO tasks (name, description, status, position, tags)
				VALUES ($1, $2, $3, $4, $5)
				RETURNING id, created_at
			`, taskData.Name, taskData.Description, taskData.Status, position, tags).Scan(&taskID, &createdAt)
		}
	} else {
		if taskData.BoardID == nil {
			_, err = tx.ExecContext(ctx, `
                                INSERT INTO boards (user_id, name, is_default)
                                VALUES ($1, 'My Board', TRUE)
                                ON CONFLICT (user_id) WHERE is_default = TRUE DO NOTHING
                        `, *userID)
			if err != nil {
				return fmt.Errorf("ensure default task board: %w", err)
			}

			var defaultBoardID int64
			err = tx.QueryRowContext(ctx, `
                                SELECT id
                                FROM boards
                                WHERE user_id = $1 AND is_default = TRUE
                                FOR UPDATE
                        `, *userID).Scan(&defaultBoardID)
			if err != nil {
				return fmt.Errorf("get default task board: %w", err)
			}
			boardID = &defaultBoardID
		} else {
			selectedBoardID := *taskData.BoardID
			err = tx.QueryRowContext(ctx, `
                                SELECT id
                                FROM boards
                                WHERE id = $1 AND user_id = $2
			FOR UPDATE
                        `, selectedBoardID, *userID).Scan(&selectedBoardID)
			if err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return task.ErrBoardNotFound
				}
				return fmt.Errorf("verify task board ownership: %w", err)
			}
			boardID = &selectedBoardID
		}
		if err == nil {
			err = tx.QueryRowContext(ctx, `
				SELECT COALESCE(MAX(position), -1) + 1
				FROM tasks
				WHERE board_id = $1 AND status = $2
			`, *boardID, taskData.Status).Scan(&position)
		}
		if err == nil {
			err = tx.QueryRowContext(ctx, `
				INSERT INTO tasks (user_id, board_id, name, description, status, position, tags)
				VALUES ($1, $2, $3, $4, $5, $6, $7)
				RETURNING id, created_at
			`, *userID, *boardID, taskData.Name, taskData.Description, taskData.Status, position, tags).Scan(&taskID, &createdAt)
		}
	}
	if err != nil {
		return fmt.Errorf("save task in PostgreSQL: %w", err)
	}

	if err := recordTaskChange(ctx, tx, taskID, userID,
		"task.created", map[string]any{
			"id":          taskID,
			"user_id":     userID,
			"board_id":    boardID,
			"name":        taskData.Name,
			"description": taskData.Description,
			"status":      taskData.Status,
			"position":    position,
			"created_at":  createdAt,
			"tags":        tags,
		},
		task.ActivityCreated, map[string]any{
			"name":        taskData.Name,
			"description": taskData.Description,
			"status":      taskData.Status,
			"tags":        tags,
		},
	); err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit task transaction: %w", err)
	}

	taskData.ID = taskID
	taskData.BoardID = boardID
	taskData.Position = position
	taskData.CreatedAt = createdAt

	return nil
}

func (s *PostgresStorage) CreateBoardForUserContext(
	ctx context.Context,
	userID uuid.UUID,
	name string,
) (task.Board, error) {
	if err := ctx.Err(); err != nil {
		return task.Board{}, err
	}
	if userID == uuid.Nil || name == "" {
		return task.Board{}, fmt.Errorf("create user board: valid user ID and name are required")
	}

	var board task.Board
	err := s.db.QueryRowContext(ctx, `
                INSERT INTO boards (user_id, name, is_default)
                VALUES ($1, $2, FALSE)
                RETURNING id, user_id, name, is_default, created_at, updated_at
        `, userID, name).Scan(
		&board.ID,
		&board.UserID,
		&board.Name,
		&board.IsDefault,
		&board.CreatedAt,
		&board.UpdatedAt,
	)
	if err != nil {
		return task.Board{}, fmt.Errorf("create board in PostgreSQL: %w", err)
	}

	return board, nil
}

func (s *PostgresStorage) ListBoardsForUserContext(
	ctx context.Context,
	userID uuid.UUID,
) ([]task.Board, error) {
	if userID == uuid.Nil {
		return nil, fmt.Errorf("list user boards: valid user ID is required")
	}
	return s.listBoardsContext(ctx, `
                SELECT b.id, b.user_id, b.name, b.is_default,
                       (SELECT COUNT(*) FROM tasks t WHERE t.board_id = b.id),
                       b.created_at, b.updated_at
                FROM boards b
                WHERE b.user_id = $1
                ORDER BY b.created_at DESC, b.id DESC
        `, userID)
}

func (s *PostgresStorage) ListBoardsForAdminContext(ctx context.Context) ([]task.Board, error) {
	return s.listBoardsContext(ctx, `
                SELECT b.id, b.user_id, b.name, b.is_default,
                       (SELECT COUNT(*) FROM tasks t WHERE t.board_id = b.id),
                       b.created_at, b.updated_at
                FROM boards b
                ORDER BY b.created_at DESC, b.id DESC
        `)
}

func (s *PostgresStorage) listBoardsContext(
	ctx context.Context,
	query string,
	args ...any,
) ([]task.Board, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list boards from PostgreSQL: %w", err)
	}
	defer rows.Close()

	boards := make([]task.Board, 0)
	for rows.Next() {
		var board task.Board
		if err := rows.Scan(
			&board.ID,
			&board.UserID,
			&board.Name,
			&board.IsDefault,
			&board.TaskCount,
			&board.CreatedAt,
			&board.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan board from PostgreSQL: %w", err)
		}
		boards = append(boards, board)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate boards from PostgreSQL: %w", err)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("close board rows: %w", err)
	}
	return boards, nil
}

func (s *PostgresStorage) ListTasksForUserBoardContext(
	ctx context.Context,
	userID uuid.UUID,
	boardID int64,
	limit, offset int,
) ([]task.Task, int, error) {
	if userID == uuid.Nil || boardID <= 0 {
		return nil, 0, fmt.Errorf("list user board tasks: valid user and board IDs are required")
	}

	var exists bool
	err := s.db.QueryRowContext(ctx, `
                SELECT EXISTS (
                        SELECT 1 FROM boards WHERE id = $1 AND user_id = $2
                )
        `, boardID, userID).Scan(&exists)
	if err != nil {
		return nil, 0, fmt.Errorf("check user board: %w", err)
	}
	if !exists {
		return nil, 0, fmt.Errorf("board %d: %w", boardID, task.ErrBoardNotFound)
	}

	return s.listTasksContext(
		ctx,
		`SELECT COUNT(*) FROM tasks WHERE board_id = $1 AND user_id = $2`,
		`
                        SELECT id, user_id, board_id, name, description, status, position, created_at, tags
                        FROM tasks
                        WHERE board_id = $1 AND user_id = $2
                        ORDER BY position ASC, id ASC
                        LIMIT $3 OFFSET $4
                `,
		[]any{boardID, userID},
		[]any{boardID, userID, limit, offset},
		limit,
		offset,
	)
}

func (s *PostgresStorage) ListTasksForAdminBoardContext(
	ctx context.Context,
	boardID int64,
	limit, offset int,
) ([]task.Task, int, error) {
	if boardID <= 0 {
		return nil, 0, fmt.Errorf("list board tasks: valid board ID is required")
	}

	var exists bool
	err := s.db.QueryRowContext(ctx, `
                SELECT EXISTS (SELECT 1 FROM boards WHERE id = $1)
        `, boardID).Scan(&exists)
	if err != nil {
		return nil, 0, fmt.Errorf("check board: %w", err)
	}
	if !exists {
		return nil, 0, fmt.Errorf("board %d: %w", boardID, task.ErrBoardNotFound)
	}

	return s.listTasksContext(
		ctx,
		`SELECT COUNT(*) FROM tasks WHERE board_id = $1`,
		`
                        SELECT id, user_id, board_id, name, description, status, position, created_at, tags
                        FROM tasks
                        WHERE board_id = $1
                        ORDER BY position ASC, id ASC
                        LIMIT $2 OFFSET $3
                `,
		[]any{boardID},
		[]any{boardID, limit, offset},
		limit,
		offset,
	)
}

func (s *PostgresStorage) ListForUserContext(
	ctx context.Context,
	userID uuid.UUID,
	limit, offset int,
) ([]task.Task, int, error) {
	if userID == uuid.Nil {
		return nil, 0, fmt.Errorf("list user tasks: valid user ID is required")
	}

	return s.listTasksContext(
		ctx,
		`SELECT COUNT(*) FROM tasks WHERE user_id = $1`,
		`
			SELECT id, user_id, board_id, name, description, status, position, created_at, tags
			FROM tasks
			WHERE user_id = $1
			ORDER BY created_at DESC, id DESC
			LIMIT $2 OFFSET $3
		`,
		[]any{userID},
		[]any{userID, limit, offset},
		limit,
		offset,
	)
}

func (s *PostgresStorage) ListForAdminContext(
	ctx context.Context,
	limit, offset int,
) ([]task.Task, int, error) {
	return s.listTasksContext(
		ctx,
		`SELECT COUNT(*) FROM tasks`,
		`
			SELECT id, user_id, board_id, name, description, status, position, created_at, tags
			FROM tasks
			ORDER BY created_at DESC, id DESC
			LIMIT $1 OFFSET $2
		`,
		nil,
		[]any{limit, offset},
		limit,
		offset,
	)
}

func (s *PostgresStorage) listTasksContext(
	ctx context.Context,
	countQuery, listQuery string,
	countArgs, listArgs []any,
	limit, offset int,
) ([]task.Task, int, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	if limit < 1 || limit > task.MaxTaskListLimit || offset < 0 {
		return nil, 0, fmt.Errorf("list tasks: invalid pagination")
	}

	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{
		Isolation: sql.LevelRepeatableRead,
		ReadOnly:  true,
	})
	if err != nil {
		return nil, 0, fmt.Errorf("begin task list transaction: %w", err)
	}
	defer tx.Rollback()

	var total int
	if err := tx.QueryRowContext(ctx, countQuery, countArgs...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count tasks in PostgreSQL: %w", err)
	}

	rows, err := tx.QueryContext(ctx, listQuery, listArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("list tasks from PostgreSQL: %w", err)
	}
	defer rows.Close()

	items := make([]task.Task, 0)
	for rows.Next() {
		var (
			foundTask task.Task
			userID    sql.NullString
			boardID   sql.NullInt64
		)

		if err := rows.Scan(
			&foundTask.ID,
			&userID,
			&boardID,
			&foundTask.Name,
			&foundTask.Description,
			&foundTask.Status,
			&foundTask.Position,
			&foundTask.CreatedAt,
			&foundTask.Tags,
		); err != nil {
			return nil, 0, fmt.Errorf("scan task from PostgreSQL: %w", err)
		}

		if boardID.Valid {
			foundTask.BoardID = &boardID.Int64
		}

		if userID.Valid {
			parsedUserID, err := uuid.Parse(userID.String)
			if err != nil {
				return nil, 0, fmt.Errorf("parse task owner ID: %w", err)
			}
			foundTask.UserID = &parsedUserID
		}

		items = append(items, foundTask)
	}

	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate tasks from PostgreSQL: %w", err)
	}
	if err := rows.Close(); err != nil {
		return nil, 0, fmt.Errorf("close task list rows: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return nil, 0, fmt.Errorf("commit task list transaction: %w", err)
	}

	return items, total, nil
}

func (s *PostgresStorage) ListActivityForUserContext(
	ctx context.Context,
	userID uuid.UUID,
	taskID int64,
	limit, offset int,
) ([]task.Activity, int, error) {
	if userID == uuid.Nil || taskID <= 0 {
		return nil, 0, fmt.Errorf("list user task activity: invalid user or task ID")
	}

	return s.listActivityContext(
		ctx,
		`SELECT COUNT(*)
		 FROM task_activity a
		 WHERE a.task_id = $1
		   AND EXISTS (
		       SELECT 1 FROM tasks t
		       WHERE t.id = a.task_id AND t.user_id = $2
		   )`,
		`SELECT a.id, a.task_id, a.actor_id, a.action, a.details, a.created_at
		 FROM task_activity a
		 WHERE a.task_id = $1
		   AND EXISTS (
		       SELECT 1 FROM tasks t
		       WHERE t.id = a.task_id AND t.user_id = $2
		   )
		 ORDER BY a.created_at DESC, a.id DESC
		 LIMIT $3 OFFSET $4`,
		[]any{taskID, userID},
		[]any{taskID, userID, limit, offset},
		limit,
		offset,
	)
}

func (s *PostgresStorage) ListActivityForAdminContext(
	ctx context.Context,
	taskID int64,
	limit, offset int,
) ([]task.Activity, int, error) {
	if taskID <= 0 {
		return nil, 0, fmt.Errorf("list admin task activity: invalid task ID")
	}

	return s.listActivityContext(
		ctx,
		`SELECT COUNT(*) FROM task_activity WHERE task_id = $1`,
		`SELECT id, task_id, actor_id, action, details, created_at
		 FROM task_activity
		 WHERE task_id = $1
		 ORDER BY created_at DESC, id DESC
		 LIMIT $2 OFFSET $3`,
		[]any{taskID},
		[]any{taskID, limit, offset},
		limit,
		offset,
	)
}

func (s *PostgresStorage) listActivityContext(
	ctx context.Context,
	countQuery, listQuery string,
	countArgs, listArgs []any,
	limit, offset int,
) ([]task.Activity, int, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	if limit < 1 || limit > task.MaxTaskListLimit || offset < 0 {
		return nil, 0, fmt.Errorf("list task activity: invalid pagination")
	}

	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{
		Isolation: sql.LevelRepeatableRead,
		ReadOnly:  true,
	})
	if err != nil {
		return nil, 0, fmt.Errorf("begin task activity list transaction: %w", err)
	}
	defer tx.Rollback()

	var total int
	if err := tx.QueryRowContext(ctx, countQuery, countArgs...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count task activity: %w", err)
	}

	rows, err := tx.QueryContext(ctx, listQuery, listArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("list task activity: %w", err)
	}
	defer rows.Close()

	items := make([]task.Activity, 0)
	for rows.Next() {
		var (
			activity task.Activity
			actorID  sql.NullString
			details  []byte
		)

		if err := rows.Scan(
			&activity.ID,
			&activity.TaskID,
			&actorID,
			&activity.Action,
			&details,
			&activity.CreatedAt,
		); err != nil {
			return nil, 0, fmt.Errorf("scan task activity: %w", err)
		}

		if actorID.Valid {
			parsedActorID, err := uuid.Parse(actorID.String)
			if err != nil {
				return nil, 0, fmt.Errorf("parse task activity actor ID: %w", err)
			}
			activity.ActorID = &parsedActorID
		}

		if err := json.Unmarshal(details, &activity.Details); err != nil {
			return nil, 0, fmt.Errorf("decode task activity details: %w", err)
		}

		items = append(items, activity)
	}

	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate task activity: %w", err)
	}
	if err := rows.Close(); err != nil {
		return nil, 0, fmt.Errorf("close task activity rows: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return nil, 0, fmt.Errorf("commit task activity list transaction: %w", err)
	}

	return items, total, nil
}

func (s *PostgresStorage) GetByID(id int64) (task.Task, error) {
	return s.GetByIDContext(context.Background(), id)
}

func (s *PostgresStorage) GetByIDContext(ctx context.Context, id int64) (task.Task, error) {
	return s.getTaskContext(ctx, `
		SELECT id, user_id, board_id, name, description, status, position, created_at, tags
		FROM tasks
		WHERE id = $1
	`, id)
}

func (s *PostgresStorage) GetByIDForUserContext(ctx context.Context, userID uuid.UUID, id int64) (task.Task, error) {
	if userID == uuid.Nil {
		return task.Task{}, fmt.Errorf("get user task: valid user ID is required")
	}

	return s.getTaskContext(ctx, `
		SELECT id, user_id, board_id, name, description, status, position, created_at, tags
		FROM tasks
		WHERE id = $1 AND user_id = $2
	`, id, userID)
}

func (s *PostgresStorage) GetByIDForAdminContext(ctx context.Context, id int64) (task.Task, error) {
	return s.GetByIDContext(ctx, id)
}

func (s *PostgresStorage) getTaskContext(ctx context.Context, query string, args ...any) (task.Task, error) {
	var (
		foundTask task.Task
		userID    sql.NullString
		boardID   sql.NullInt64
	)

	err := s.db.QueryRowContext(ctx, query, args...).Scan(
		&foundTask.ID,
		&userID,
		&boardID,
		&foundTask.Name,
		&foundTask.Description,
		&foundTask.Status,
		&foundTask.Position,
		&foundTask.CreatedAt,
		&foundTask.Tags,
	)

	if errors.Is(err, sql.ErrNoRows) {
		return task.Task{}, fmt.Errorf("get task: %w", task.ErrNotFound)
	}
	if err != nil {
		return task.Task{}, fmt.Errorf("get task from PostgreSQL: %w", err)
	}

	if boardID.Valid {
		foundTask.BoardID = &boardID.Int64
	}

	if userID.Valid {
		parsedUserID, err := uuid.Parse(userID.String)
		if err != nil {
			return task.Task{}, fmt.Errorf("parse task owner ID: %w", err)
		}
		foundTask.UserID = &parsedUserID
	}

	return foundTask, nil
}

func (s *PostgresStorage) UpdateForUserContext(
	ctx context.Context,
	userID uuid.UUID,
	id int64,
	name, description string,
) error {
	return s.UpdateForUserActorContext(ctx, userID, userID, id, name, description)
}

func (s *PostgresStorage) UpdateForUserActorContext(
	ctx context.Context,
	userID, actorID uuid.UUID,
	id int64,
	name, description string,
) error {
	if userID == uuid.Nil || actorID == uuid.Nil {
		return fmt.Errorf("update user task: valid user and actor IDs are required")
	}
	return s.updateTaskContext(ctx, &userID, &actorID, id, name, description)
}

func (s *PostgresStorage) UpdateForAdminContext(
	ctx context.Context,
	id int64,
	name, description string,
) error {
	return s.updateTaskContext(ctx, nil, nil, id, name, description)
}

func (s *PostgresStorage) UpdateForAdminActorContext(
	ctx context.Context,
	actorID uuid.UUID,
	id int64,
	name, description string,
) error {
	if actorID == uuid.Nil {
		return fmt.Errorf("update admin task: valid actor ID is required")
	}
	return s.updateTaskContext(ctx, nil, &actorID, id, name, description)
}

func (s *PostgresStorage) updateTaskContext(
	ctx context.Context,
	userID, actorID *uuid.UUID,
	id int64,
	name, description string,
) error {
	return s.withTx(ctx, "task update", func(tx *sql.Tx) error {
		current, err := lockTaskForUpdate(ctx, tx, id, userID)
		if err != nil {
			return fmt.Errorf("update task %d: %w", id, err)
		}
		if current.Status != task.StatusPending {
			return fmt.Errorf("update task %d: %w", id, task.ErrInvalidTransition)
		}

		if _, err := tx.ExecContext(ctx, `
			UPDATE tasks
			SET name = $1, description = $2
			WHERE id = $3
		`, name, description, id); err != nil {
			return fmt.Errorf("update task %d: %w", id, err)
		}

		return recordTaskChange(ctx, tx, id, actorID,
			"task.updated", map[string]any{
				"id":          id,
				"user_id":     current.owner(),
				"name":        name,
				"description": description,
			},
			task.ActivityUpdated, map[string]any{
				"name": map[string]any{
					"old": current.Name,
					"new": name,
				},
				"description": map[string]any{
					"old": current.Description,
					"new": description,
				},
			},
		)
	})
}

func (s *PostgresStorage) DeleteForUserContext(
	ctx context.Context,
	userID uuid.UUID,
	id int64,
) error {
	return s.DeleteForUserActorContext(ctx, userID, userID, id)
}

func (s *PostgresStorage) DeleteForUserActorContext(
	ctx context.Context,
	userID, actorID uuid.UUID,
	id int64,
) error {
	if userID == uuid.Nil || actorID == uuid.Nil {
		return fmt.Errorf("delete user task: valid user and actor IDs are required")
	}
	return s.deleteTaskContext(ctx, &userID, &actorID, id)
}

func (s *PostgresStorage) DeleteForAdminContext(ctx context.Context, id int64) error {
	return s.deleteTaskContext(ctx, nil, nil, id)
}

func (s *PostgresStorage) DeleteForAdminActorContext(
	ctx context.Context,
	actorID uuid.UUID,
	id int64,
) error {
	if actorID == uuid.Nil {
		return fmt.Errorf("delete admin task: valid actor ID is required")
	}
	return s.deleteTaskContext(ctx, nil, &actorID, id)
}

func (s *PostgresStorage) deleteTaskContext(
	ctx context.Context,
	userID, actorID *uuid.UUID,
	id int64,
) error {
	return s.withTx(ctx, "task deletion", func(tx *sql.Tx) error {
		current, err := lockTaskForUpdate(ctx, tx, id, userID)
		if err != nil {
			return fmt.Errorf("delete task %d: %w", id, err)
		}

		owner := current.owner()
		if err := recordTaskChange(ctx, tx, id, actorID,
			"task.deleted", map[string]any{
				"id":      id,
				"user_id": owner,
			},
			task.ActivityDeleted, map[string]any{
				"name":        current.Name,
				"description": current.Description,
				"status":      current.Status,
				"user_id":     owner,
			},
		); err != nil {
			return err
		}

		if _, err := tx.ExecContext(ctx, `DELETE FROM tasks WHERE id = $1`, id); err != nil {
			return fmt.Errorf("delete task %d: %w", id, err)
		}
		return nil
	})
}

func (s *PostgresStorage) CompleteTaskContext(ctx context.Context, id int64) error {
	return s.withTx(ctx, "task completion", func(tx *sql.Tx) error {
		current, err := lockTaskForUpdate(ctx, tx, id, nil)
		if err != nil {
			return fmt.Errorf("complete task %d: %w", id, err)
		}

		if current.Status == task.StatusCompleted {
			return nil
		}
		if current.Status != task.StatusPending {
			return fmt.Errorf(
				"complete task %d from status %q: %w",
				id,
				current.Status,
				task.ErrInvalidTransition,
			)
		}

		return applyStatusChange(ctx, tx, id, nil, current, task.StatusCompleted)
	})
}

func (s *PostgresStorage) UpdateStatusForUserContext(
	ctx context.Context,
	userID uuid.UUID,
	id int64,
	status string,
) error {
	if userID == uuid.Nil {
		return fmt.Errorf("update user task: valid user ID is required")
	}

	return s.updateStatusContext(ctx, &userID, &userID, id, status)
}

func (s *PostgresStorage) UpdateStatusForAdminContext(
	ctx context.Context,
	id int64,
	status string,
) error {
	return s.updateStatusContext(ctx, nil, nil, id, status)
}

func (s *PostgresStorage) UpdateStatusForAdminActorContext(
	ctx context.Context,
	actorID uuid.UUID,
	id int64,
	status string,
) error {
	if actorID == uuid.Nil {
		return fmt.Errorf("update admin task status: valid actor ID is required")
	}

	return s.updateStatusContext(ctx, nil, &actorID, id, status)
}

func (s *PostgresStorage) updateStatusContext(
	ctx context.Context,
	userID *uuid.UUID,
	actorID *uuid.UUID,
	id int64,
	status string,
) error {
	if !task.IsValidStatus(status) {
		return fmt.Errorf("update task status: invalid status %q", status)
	}

	return s.withTx(ctx, "task status update", func(tx *sql.Tx) error {
		current, err := lockTaskForUpdate(ctx, tx, id, userID)
		if err != nil {
			return fmt.Errorf("update task %d: %w", id, err)
		}

		if current.Status == status {
			return nil
		}

		return applyStatusChange(ctx, tx, id, actorID, current, status)
	})
}

func (s *PostgresStorage) UpdateStatus(id int64, status string) error {
	if !task.IsValidStatus(status) {
		return fmt.Errorf("update task status: invalid status %q", status)
	}

	query := `
		UPDATE tasks
		SET status = $1
		WHERE id = $2
	`

	result, err := s.db.Exec(query, status, id)
	if err != nil {
		return fmt.Errorf("update task %d status in PostgreSQL: %w", id, err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("get affected rows: %w", err)
	}

	if rowsAffected == 0 {
		return fmt.Errorf("update task %d: %w", id, task.ErrNotFound)
	}

	return nil
}

func insertTaskActivity(
	ctx context.Context,
	tx *sql.Tx,
	taskID int64,
	actorID *uuid.UUID,
	action string,
	details map[string]any,
) error {
	payload, err := json.Marshal(details)
	if err != nil {
		return fmt.Errorf("marshal task activity details: %w", err)
	}

	var actor any
	if actorID != nil {
		actor = *actorID
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO task_activity (task_id, actor_id, action, details)
		VALUES ($1, $2, $3, $4)
	`, taskID, actor, action, string(payload))
	if err != nil {
		return fmt.Errorf("insert task activity: %w", err)
	}

	return nil
}

// withTx runs fn inside a transaction. It rolls back when fn returns an
// error and commits otherwise; operation names the work in error messages.
func (s *PostgresStorage) withTx(
	ctx context.Context,
	operation string,
	fn func(tx *sql.Tx) error,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin %s transaction: %w", operation, err)
	}
	defer tx.Rollback()

	if err := fn(tx); err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit %s transaction: %w", operation, err)
	}
	return nil
}

// lockedTask is the current state of a task row locked with FOR UPDATE.
type lockedTask struct {
	Status      string
	Name        string
	Description string
	OwnerID     sql.NullString
	BoardID     sql.NullInt64
	Position    int64
}

// owner returns the owner ID for event payloads: a string, or nil for a
// task without an owner.
func (t lockedTask) owner() any {
	if t.OwnerID.Valid {
		return t.OwnerID.String
	}
	return nil
}

// lockTaskForUpdate locks the task row until the transaction ends. When
// userID is set, a task owned by anyone else is reported as task.ErrNotFound,
// so callers cannot tell foreign tasks from missing ones.
func lockTaskForUpdate(
	ctx context.Context,
	tx *sql.Tx,
	id int64,
	userID *uuid.UUID,
) (lockedTask, error) {
	var current lockedTask
	err := tx.QueryRowContext(ctx, `
		SELECT status, user_id, name, description, board_id, position
		FROM tasks
		WHERE id = $1
		FOR UPDATE
	`, id).Scan(
		&current.Status,
		&current.OwnerID,
		&current.Name,
		&current.Description,
		&current.BoardID,
		&current.Position,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return lockedTask{}, task.ErrNotFound
	}
	if err != nil {
		return lockedTask{}, fmt.Errorf("lock task: %w", err)
	}

	if userID != nil && (!current.OwnerID.Valid || current.OwnerID.String != userID.String()) {
		return lockedTask{}, task.ErrNotFound
	}
	return current, nil
}

// applyStatusChange moves a locked task to newStatus and records the change.
func applyStatusChange(
	ctx context.Context,
	tx *sql.Tx,
	id int64,
	actorID *uuid.UUID,
	current lockedTask,
	newStatus string,
) error {
	if _, err := tx.ExecContext(ctx, `
		UPDATE tasks
		SET status = $1
		WHERE id = $2
	`, newStatus, id); err != nil {
		return fmt.Errorf("update task %d status in PostgreSQL: %w", id, err)
	}

	return recordTaskChange(ctx, tx, id, actorID,
		"task.status_changed", map[string]any{
			"id":         id,
			"user_id":    current.owner(),
			"old_status": current.Status,
			"new_status": newStatus,
		},
		task.ActivityStatusChanged, map[string]any{
			"old_status": current.Status,
			"new_status": newStatus,
		},
	)
}

// recordTaskChange writes the outbox event and the activity entry that
// every task change produces, in the caller's transaction.
func recordTaskChange(
	ctx context.Context,
	tx *sql.Tx,
	taskID int64,
	actorID *uuid.UUID,
	eventType string,
	eventPayload map[string]any,
	action string,
	activityDetails map[string]any,
) error {
	if err := insertOutboxEvent(ctx, tx, taskID, eventType, eventPayload); err != nil {
		return err
	}
	if err := insertTaskActivity(ctx, tx, taskID, actorID, action, activityDetails); err != nil {
		return fmt.Errorf("save %s activity: %w", action, err)
	}
	return nil
}

func insertOutboxEvent(
	ctx context.Context,
	tx *sql.Tx,
	taskID int64,
	eventType string,
	payload map[string]any,
) error {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal %s event: %w", eventType, err)
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO outbox_events (aggregate_type, aggregate_id, event_type, payload)
		VALUES ($1, $2, $3, $4)
	`, "task", taskID, eventType, string(encoded)); err != nil {
		return fmt.Errorf("save %s event in outbox: %w", eventType, err)
	}
	return nil
}

func (s *PostgresStorage) ReorderTasksForUserContext(
	ctx context.Context,
	userID uuid.UUID,
	boardID int64,
	status string,
	taskIDs []int64,
) error {
	if userID == uuid.Nil {
		return fmt.Errorf("reorder user board tasks: invalid user ID")
	}
	return s.reorderBoardTasks(ctx, &userID, boardID, status, taskIDs)
}

func (s *PostgresStorage) ReorderTasksForAdminContext(
	ctx context.Context,
	boardID int64,
	status string,
	taskIDs []int64,
) error {
	return s.reorderBoardTasks(ctx, nil, boardID, status, taskIDs)
}

func (s *PostgresStorage) reorderBoardTasks(
	ctx context.Context,
	userID *uuid.UUID,
	boardID int64,
	status string,
	taskIDs []int64,
) error {
	return s.withTx(ctx, "task reorder", func(tx *sql.Tx) error {
		if err := lockBoardForUpdate(ctx, tx, boardID, userID); err != nil {
			return err
		}

		columnIDs, err := lockColumnTaskIDs(ctx, tx, boardID, status, userID)
		if err != nil {
			return err
		}

		if !sameTaskIDSet(columnIDs, taskIDs) {
			return fmt.Errorf("reorder board tasks: task list does not match column contents")
		}

		return setColumnOrder(ctx, tx, boardID, status, taskIDs)
	})
}

func (s *PostgresStorage) MoveTaskForUserContext(
	ctx context.Context,
	userID uuid.UUID,
	move task.TaskMove,
) error {
	if userID == uuid.Nil {
		return fmt.Errorf("move user task: valid user ID is required")
	}
	return s.moveTask(ctx, &userID, &userID, move)
}

func (s *PostgresStorage) MoveTaskForAdminContext(
	ctx context.Context,
	actorID uuid.UUID,
	move task.TaskMove,
) error {
	if actorID == uuid.Nil {
		return fmt.Errorf("move admin task: valid actor ID is required")
	}
	return s.moveTask(ctx, nil, &actorID, move)
}

// moveTask changes the task's status and the order of its destination
// column (closing the gap in the source column) in one transaction, together with the task.moved outbox event and
// the activity entry. The board row lock serializes moves on a board, and a
// destination order built from a stale view fails with task.ErrOrderConflict
// without changing anything.
func (s *PostgresStorage) moveTask(
	ctx context.Context,
	userID, actorID *uuid.UUID,
	move task.TaskMove,
) error {
	if !task.IsValidStatus(move.Status) {
		return fmt.Errorf("move task: invalid status %q: %w", move.Status, task.ErrInvalidMove)
	}

	return s.withTx(ctx, "task move", func(tx *sql.Tx) error {
		if err := lockBoardForUpdate(ctx, tx, move.BoardID, userID); err != nil {
			return err
		}

		current, err := lockTaskForUpdate(ctx, tx, move.TaskID, userID)
		if err != nil {
			return fmt.Errorf("move task %d: %w", move.TaskID, err)
		}
		if !current.BoardID.Valid || current.BoardID.Int64 != move.BoardID {
			return fmt.Errorf("move task %d: %w", move.TaskID, task.ErrNotFound)
		}

		columnIDs, err := lockColumnTaskIDs(ctx, tx, move.BoardID, move.Status, userID)
		if err != nil {
			return err
		}

		statusChanged := current.Status != move.Status
		expectedIDs := columnIDs
		if statusChanged {
			expectedIDs = append(slices.Clone(columnIDs), move.TaskID)
		}
		if !sameTaskIDSet(expectedIDs, move.TaskIDs) {
			return fmt.Errorf("move task %d: %w", move.TaskID, task.ErrOrderConflict)
		}

		if !statusChanged && slices.Equal(columnIDs, move.TaskIDs) {
			return nil
		}

		if statusChanged {
			if _, err := tx.ExecContext(ctx, `
				UPDATE tasks
				SET status = $1
				WHERE id = $2
			`, move.Status, move.TaskID); err != nil {
				return fmt.Errorf("update task %d status: %w", move.TaskID, err)
			}

			// Close the gap the task left in its source column.
			sourceIDs, err := lockColumnTaskIDs(ctx, tx, move.BoardID, current.Status, userID)
			if err != nil {
				return err
			}
			if err := setColumnOrder(ctx, tx, move.BoardID, current.Status, sourceIDs); err != nil {
				return err
			}
		}

		if err := setColumnOrder(ctx, tx, move.BoardID, move.Status, move.TaskIDs); err != nil {
			return err
		}

		newPosition := int64(slices.Index(move.TaskIDs, move.TaskID))

		return recordTaskChange(ctx, tx, move.TaskID, actorID,
			"task.moved", map[string]any{
				"id":           move.TaskID,
				"user_id":      current.owner(),
				"board_id":     move.BoardID,
				"old_status":   current.Status,
				"new_status":   move.Status,
				"old_position": current.Position,
				"new_position": newPosition,
				"task_ids":     move.TaskIDs,
			},
			task.ActivityMoved, map[string]any{
				"old_status":   current.Status,
				"new_status":   move.Status,
				"old_position": current.Position,
				"new_position": newPosition,
			},
		)
	})
}

// lockBoardForUpdate locks the board row until the transaction ends. When
// userID is set, a board owned by anyone else is reported as
// task.ErrBoardNotFound.
func lockBoardForUpdate(
	ctx context.Context,
	tx *sql.Tx,
	boardID int64,
	userID *uuid.UUID,
) error {
	query := `SELECT id FROM boards WHERE id = $1 FOR UPDATE`
	args := []any{boardID}
	if userID != nil {
		query = `SELECT id FROM boards WHERE id = $1 AND user_id = $2 FOR UPDATE`
		args = append(args, *userID)
	}

	var lockedID int64
	err := tx.QueryRowContext(ctx, query, args...).Scan(&lockedID)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("board %d: %w", boardID, task.ErrBoardNotFound)
	}
	if err != nil {
		return fmt.Errorf("lock board %d: %w", boardID, err)
	}
	return nil
}

// lockColumnTaskIDs locks the tasks of one status column of a board and
// returns their IDs in display order.
func lockColumnTaskIDs(
	ctx context.Context,
	tx *sql.Tx,
	boardID int64,
	status string,
	userID *uuid.UUID,
) ([]int64, error) {
	query := `
		SELECT id
		FROM tasks
		WHERE board_id = $1 AND status = $2
		ORDER BY position ASC, id ASC
		FOR UPDATE
	`
	args := []any{boardID, status}
	if userID != nil {
		query = `
			SELECT id
			FROM tasks
			WHERE board_id = $1 AND status = $2 AND user_id = $3
			ORDER BY position ASC, id ASC
			FOR UPDATE
		`
		args = append(args, *userID)
	}

	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("lock tasks of board %d column %q: %w", boardID, status, err)
	}
	defer rows.Close()

	ids := make([]int64, 0)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan task ID of board %d column %q: %w", boardID, status, err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate tasks of board %d column %q: %w", boardID, status, err)
	}
	return ids, nil
}

// setColumnOrder sets the positions of a column's tasks to their indexes in
// taskIDs, in a single statement.
func setColumnOrder(
	ctx context.Context,
	tx *sql.Tx,
	boardID int64,
	status string,
	taskIDs []int64,
) error {
	if _, err := tx.ExecContext(ctx, `
		UPDATE tasks AS t
		SET position = ordered.ordinality - 1
		FROM unnest($1::bigint[]) WITH ORDINALITY AS ordered(id, ordinality)
		WHERE t.id = ordered.id AND t.board_id = $2 AND t.status = $3
	`, taskIDs, boardID, status); err != nil {
		return fmt.Errorf("update positions of board %d column %q: %w", boardID, status, err)
	}
	return nil
}

// sameTaskIDSet reports whether got holds exactly the IDs in want, each
// once, in any order.
func sameTaskIDSet(want, got []int64) bool {
	if len(want) != len(got) {
		return false
	}

	remaining := make(map[int64]struct{}, len(want))
	for _, id := range want {
		remaining[id] = struct{}{}
	}
	for _, id := range got {
		if _, ok := remaining[id]; !ok {
			return false
		}
		delete(remaining, id)
	}
	return len(remaining) == 0
}

var (
	_ task.TaskOrderingStorage = (*PostgresStorage)(nil)
	_ task.TaskMoveStorage     = (*PostgresStorage)(nil)
)
