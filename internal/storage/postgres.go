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

	if userID == nil {
		err = tx.QueryRowContext(ctx, `
			INSERT INTO tasks (name, description, status, tags)
			VALUES ($1, $2, $3, $4)
			RETURNING id, created_at
		`, taskData.Name, taskData.Description, taskData.Status, tags).Scan(&taskID, &createdAt)
	} else {
		err = tx.QueryRowContext(ctx, `
			INSERT INTO tasks (user_id, name, description, status, tags)
			VALUES ($1, $2, $3, $4, $5)
			RETURNING id, created_at
		`, *userID, taskData.Name, taskData.Description, taskData.Status, tags).Scan(&taskID, &createdAt)
	}
	if err != nil {
		return fmt.Errorf("save task in PostgreSQL: %w", err)
	}

	payload, err := json.Marshal(map[string]any{
		"id":          taskID,
		"user_id":     userID,
		"name":        taskData.Name,
		"description": taskData.Description,
		"status":      taskData.Status,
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

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit task transaction: %w", err)
	}

	taskData.ID = taskID
	taskData.CreatedAt = createdAt

	return nil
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
			SELECT id, user_id, name, description, status, created_at, tags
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
			SELECT id, user_id, name, description, status, created_at, tags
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
		)

		if err := rows.Scan(
			&foundTask.ID,
			&userID,
			&foundTask.Name,
			&foundTask.Description,
			&foundTask.Status,
			&foundTask.CreatedAt,
			&foundTask.Tags,
		); err != nil {
			return nil, 0, fmt.Errorf("scan task from PostgreSQL: %w", err)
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

func (s *PostgresStorage) GetByID(id int64) (task.Task, error) {
	return s.GetByIDContext(context.Background(), id)
}

func (s *PostgresStorage) GetByIDContext(ctx context.Context, id int64) (task.Task, error) {
	return s.getTaskContext(ctx, `
		SELECT id, user_id, name, description, status, created_at, tags
		FROM tasks
		WHERE id = $1
	`, id)
}

func (s *PostgresStorage) GetByIDForUserContext(ctx context.Context, userID uuid.UUID, id int64) (task.Task, error) {
	if userID == uuid.Nil {
		return task.Task{}, fmt.Errorf("get user task: valid user ID is required")
	}

	return s.getTaskContext(ctx, `
		SELECT id, user_id, name, description, status, created_at, tags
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
	)

	err := s.db.QueryRowContext(ctx, query, args...).Scan(
		&foundTask.ID,
		&userID,
		&foundTask.Name,
		&foundTask.Description,
		&foundTask.Status,
		&foundTask.CreatedAt,
		&foundTask.Tags,
	)

	if errors.Is(err, sql.ErrNoRows) {
		return task.Task{}, fmt.Errorf("get task: %w", task.ErrNotFound)
	}
	if err != nil {
		return task.Task{}, fmt.Errorf("get task from PostgreSQL: %w", err)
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
        if userID == uuid.Nil {
                return fmt.Errorf("update user task: valid user ID is required")
        }
        return s.updateTaskContext(ctx, &userID, id, name, description)
}

func (s *PostgresStorage) UpdateForAdminContext(
        ctx context.Context,
        id int64,
        name, description string,
) error {
        return s.updateTaskContext(ctx, nil, id, name, description)
}

func (s *PostgresStorage) updateTaskContext(
        ctx context.Context,
        userID *uuid.UUID,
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
        if userID == uuid.Nil {
                return fmt.Errorf("delete user task: valid user ID is required")
        }
        return s.deleteTaskContext(ctx, &userID, id)
}

func (s *PostgresStorage) DeleteForAdminContext(ctx context.Context, id int64) error {
        return s.deleteTaskContext(ctx, nil, id)
}

func (s *PostgresStorage) deleteTaskContext(
        ctx context.Context,
        userID *uuid.UUID,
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

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit task completion transaction: %w", err)
	}

	return nil
}

func (s *PostgresStorage) UpdateStatusForUserContext(ctx context.Context, userID uuid.UUID, id int64, status string) error {
	if userID == uuid.Nil {
		return fmt.Errorf("update user task: valid user ID is required")
	}
	if !task.IsValidStatus(status) {
		return fmt.Errorf("update task status: invalid status %q", status)
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	result, err := s.db.ExecContext(ctx, `
		UPDATE tasks
		SET status = $1
		WHERE id = $2 AND user_id = $3
	`, status, id, userID)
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

func (s *PostgresStorage) UpdateStatusForAdminContext(ctx context.Context, id int64, status string) error {
	if !task.IsValidStatus(status) {
		return fmt.Errorf("update task status: invalid status %q", status)
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	result, err := s.db.ExecContext(ctx, `
		UPDATE tasks
		SET status = $1
		WHERE id = $2
	`, status, id)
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
