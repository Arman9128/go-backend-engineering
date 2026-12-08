package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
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

	payload, err := json.Marshal(map[string]any{
		"id":          taskID,
		"user_id":     userID,
		"board_id":    boardID,
		"name":        taskData.Name,
		"description": taskData.Description,
		"status":      taskData.Status,
		"position":    position,
		"created_at":  createdAt,
		"tags":        tags,
	})
	if err != nil {
		return fmt.Errorf("marshal task event: %w", err)
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO outbox_events (
			aggregate_type, aggregate_id, event_type, payload
		)
		VALUES ($1, $2, $3, $4)
	`, "task", taskID, "task.created", string(payload))
	if err != nil {
		return fmt.Errorf("save task event in outbox: %w", err)
	}

	if err := insertTaskActivity(ctx, tx, taskID, userID, task.ActivityCreated, map[string]any{
		"name":        taskData.Name,
		"description": taskData.Description,
		"status":      taskData.Status,
		"tags":        tags,
	}); err != nil {
		return fmt.Errorf("save task creation activity: %w", err)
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
	if err := ctx.Err(); err != nil {
		return err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin task update transaction: %w", err)
	}
	defer tx.Rollback()

	var currentStatus string
	var currentName, currentDescription string
	var ownerID sql.NullString
	err = tx.QueryRowContext(ctx, `
		SELECT status, user_id, name, description
		FROM tasks
		WHERE id = $1
		FOR UPDATE
	`, id).Scan(&currentStatus, &ownerID, &currentName, &currentDescription)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && userID != nil &&
		(!ownerID.Valid || ownerID.String != userID.String())) {
		return fmt.Errorf("update task %d: %w", id, task.ErrNotFound)
	}
	if err != nil {
		return fmt.Errorf("lock task %d for update: %w", id, err)
	}
	if currentStatus != task.StatusPending {
		return fmt.Errorf("update task %d: %w", id, task.ErrInvalidTransition)
	}

	_, err = tx.ExecContext(ctx, `
                UPDATE tasks
                SET name = $1, description = $2
                WHERE id = $3
        `, name, description, id)
	if err != nil {
		return fmt.Errorf("update task %d: %w", id, err)
	}

	var owner any
	if ownerID.Valid {
		owner = ownerID.String
	}
	payload, err := json.Marshal(map[string]any{
		"id":          id,
		"user_id":     owner,
		"name":        name,
		"description": description,
	})
	if err != nil {
		return fmt.Errorf("marshal task updated event: %w", err)
	}
	_, err = tx.ExecContext(ctx, `
                INSERT INTO outbox_events (aggregate_type, aggregate_id, event_type, payload)
                VALUES ($1, $2, $3, $4)
        `, "task", id, "task.updated", string(payload))
	if err != nil {
		return fmt.Errorf("save task updated event: %w", err)
	}

	if err := insertTaskActivity(ctx, tx, id, actorID, task.ActivityUpdated, map[string]any{
		"name": map[string]any{
			"old": currentName,
			"new": name,
		},
		"description": map[string]any{
			"old": currentDescription,
			"new": description,
		},
	}); err != nil {
		return fmt.Errorf("save task update activity: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit task update: %w", err)
	}
	return nil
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
	if err := ctx.Err(); err != nil {
		return err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin task deletion transaction: %w", err)
	}
	defer tx.Rollback()

	var currentStatus, currentName, currentDescription string
	var ownerID sql.NullString
	err = tx.QueryRowContext(ctx, `
		SELECT status, user_id, name, description
		FROM tasks
		WHERE id = $1
		FOR UPDATE
	`, id).Scan(&currentStatus, &ownerID, &currentName, &currentDescription)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && userID != nil &&
		(!ownerID.Valid || ownerID.String != userID.String())) {
		return fmt.Errorf("delete task %d: %w", id, task.ErrNotFound)
	}
	if err != nil {
		return fmt.Errorf("lock task %d for deletion: %w", id, err)
	}

	var owner any
	if ownerID.Valid {
		owner = ownerID.String
	}
	payload, err := json.Marshal(map[string]any{
		"id":      id,
		"user_id": owner,
	})
	if err != nil {
		return fmt.Errorf("marshal task deleted event: %w", err)
	}
	_, err = tx.ExecContext(ctx, `
                INSERT INTO outbox_events (aggregate_type, aggregate_id, event_type, payload)
                VALUES ($1, $2, $3, $4)
        `, "task", id, "task.deleted", string(payload))
	if err != nil {
		return fmt.Errorf("save task deleted event: %w", err)
	}

	if err := insertTaskActivity(ctx, tx, id, actorID, task.ActivityDeleted, map[string]any{
		"name":        currentName,
		"description": currentDescription,
		"status":      currentStatus,
		"user_id":     owner,
	}); err != nil {
		return fmt.Errorf("save task deletion activity: %w", err)
	}

	_, err = tx.ExecContext(ctx, `DELETE FROM tasks WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("delete task %d: %w", id, err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit task deletion: %w", err)
	}
	return nil
}

func (s *PostgresStorage) CompleteTaskContext(ctx context.Context, id int64) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin task completion transaction: %w", err)
	}
	defer tx.Rollback()

	var (
		currentStatus string
		userID        sql.NullString
	)
	err = tx.QueryRowContext(ctx, `
		SELECT status, user_id
		FROM tasks
		WHERE id = $1
		FOR UPDATE
	`, id).Scan(&currentStatus, &userID)

	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("complete task %d: %w", id, task.ErrNotFound)
	}
	if err != nil {
		return fmt.Errorf("get task %d status: %w", id, err)
	}

	if currentStatus == task.StatusCompleted {
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit task completion transaction: %w", err)
		}
		return nil
	}

	if currentStatus != task.StatusPending {
		return fmt.Errorf(
			"complete task %d from status %q: %w",
			id,
			currentStatus,
			task.ErrInvalidTransition,
		)
	}

	_, err = tx.ExecContext(ctx, `
		UPDATE tasks
		SET status = $1
		WHERE id = $2
	`, task.StatusCompleted, id)
	if err != nil {
		return fmt.Errorf("complete task %d in PostgreSQL: %w", id, err)
	}

	var ownerID any
	if userID.Valid {
		ownerID = userID.String
	}

	payload, err := json.Marshal(map[string]any{
		"id":         id,
		"user_id":    ownerID,
		"old_status": currentStatus,
		"new_status": task.StatusCompleted,
	})
	if err != nil {
		return fmt.Errorf("marshal task status event: %w", err)
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO outbox_events (
			aggregate_type, aggregate_id, event_type, payload
		)
		VALUES ($1, $2, $3, $4)
	`, "task", id, "task.status_changed", string(payload))
	if err != nil {
		return fmt.Errorf("save task status event in outbox: %w", err)
	}

	if err := insertTaskActivity(ctx, tx, id, nil, task.ActivityStatusChanged, map[string]any{
		"old_status": currentStatus,
		"new_status": task.StatusCompleted,
	}); err != nil {
		return fmt.Errorf("save task completion activity: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit task completion transaction: %w", err)
	}

	return nil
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
	if err := ctx.Err(); err != nil {
		return err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin task status update transaction: %w", err)
	}
	defer tx.Rollback()

	var currentStatus string
	var ownerID sql.NullString
	err = tx.QueryRowContext(ctx, `
		SELECT status, user_id
		FROM tasks
		WHERE id = $1
		FOR UPDATE
	`, id).Scan(&currentStatus, &ownerID)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && userID != nil &&
		(!ownerID.Valid || ownerID.String != userID.String())) {
		return fmt.Errorf("update task %d: %w", id, task.ErrNotFound)
	}
	if err != nil {
		return fmt.Errorf("lock task %d for status update: %w", id, err)
	}

	if currentStatus == status {
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit unchanged task status: %w", err)
		}
		return nil
	}

	_, err = tx.ExecContext(ctx, `
		UPDATE tasks
		SET status = $1
		WHERE id = $2
	`, status, id)
	if err != nil {
		return fmt.Errorf("update task %d status in PostgreSQL: %w", id, err)
	}

	var owner any
	if ownerID.Valid {
		owner = ownerID.String
	}
	payload, err := json.Marshal(map[string]any{
		"id":         id,
		"user_id":    owner,
		"old_status": currentStatus,
		"new_status": status,
	})
	if err != nil {
		return fmt.Errorf("marshal task status event: %w", err)
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO outbox_events (aggregate_type, aggregate_id, event_type, payload)
		VALUES ($1, $2, $3, $4)
	`, "task", id, "task.status_changed", string(payload))
	if err != nil {
		return fmt.Errorf("save task status event in outbox: %w", err)
	}

	if err := insertTaskActivity(ctx, tx, id, actorID, task.ActivityStatusChanged, map[string]any{
		"old_status": currentStatus,
		"new_status": status,
	}); err != nil {
		return fmt.Errorf("save task status activity: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit task status update: %w", err)
	}

	return nil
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
	if err := ctx.Err(); err != nil {
		return err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin task reorder transaction: %w", err)
	}
	defer tx.Rollback()

	var lockedBoardID int64
	if userID != nil {
		err = tx.QueryRowContext(ctx, `
                        SELECT id
                        FROM boards
                        WHERE id = $1 AND user_id = $2
                        FOR UPDATE
                `, boardID, *userID).Scan(&lockedBoardID)
	} else {
		err = tx.QueryRowContext(ctx, `
                        SELECT id
                        FROM boards
                        WHERE id = $1
                        FOR UPDATE
                `, boardID).Scan(&lockedBoardID)
	}

	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("board %d: %w", boardID, task.ErrBoardNotFound)
	}
	if err != nil {
		return fmt.Errorf("lock board %d for task reorder: %w", boardID, err)
	}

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
                        WHERE board_id = $1 AND user_id = $2 AND status = $3
                        ORDER BY position ASC, id ASC
                        FOR UPDATE
                `
		args = []any{boardID, *userID, status}
	}

	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("lock tasks for board %d reorder: %w", boardID, err)
	}

	existingIDs := make(map[int64]struct{})
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return fmt.Errorf("scan task ID for board reorder: %w", err)
		}
		existingIDs[id] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("iterate tasks for board reorder: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close task rows for board reorder: %w", err)
	}

	if len(existingIDs) != len(taskIDs) {
		return fmt.Errorf("reorder board tasks: task list does not match column contents")
	}

	seen := make(map[int64]struct{}, len(taskIDs))
	for _, id := range taskIDs {
		if err := ctx.Err(); err != nil {
			return err
		}
		if _, duplicate := seen[id]; duplicate {
			return fmt.Errorf("reorder board tasks: duplicate task ID %d", id)
		}
		seen[id] = struct{}{}

		if _, exists := existingIDs[id]; !exists {
			return fmt.Errorf("reorder board tasks: task %d does not belong to this column", id)
		}
	}

	for position, id := range taskIDs {
		if err := ctx.Err(); err != nil {
			return err
		}

		_, err := tx.ExecContext(ctx, `
                        UPDATE tasks
                        SET position = $1
                        WHERE id = $2 AND board_id = $3 AND status = $4
                `, position, id, boardID, status)
		if err != nil {
			return fmt.Errorf("update position for task %d: %w", id, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit task reorder transaction: %w", err)
	}

	return nil
}

var _ task.TaskOrderingStorage = (*PostgresStorage)(nil)
