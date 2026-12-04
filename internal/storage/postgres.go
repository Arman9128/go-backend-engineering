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
			INSERT INTO tasks (name, status, tags)
			VALUES ($1, $2, $3)
			RETURNING id, created_at
		`, taskData.Name, taskData.Status, tags).Scan(&taskID, &createdAt)
	} else {
		err = tx.QueryRowContext(ctx, `
			INSERT INTO tasks (user_id, name, status, tags)
			VALUES ($1, $2, $3, $4)
			RETURNING id, created_at
		`, *userID, taskData.Name, taskData.Status, tags).Scan(&taskID, &createdAt)
	}
	if err != nil {
		return fmt.Errorf("save task in PostgreSQL: %w", err)
	}

	payload, err := json.Marshal(map[string]any{
		"id":         taskID,
		"name":       taskData.Name,
		"status":     taskData.Status,
		"created_at": createdAt,
		"tags":       tags,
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

func (s *PostgresStorage) GetByID(id int64) (task.Task, error) {
	return s.GetByIDContext(context.Background(), id)
}

func (s *PostgresStorage) GetByIDContext(ctx context.Context, id int64) (task.Task, error) {
	return s.getTaskContext(ctx, `
		SELECT id, user_id, name, status, created_at, tags
		FROM tasks
		WHERE id = $1
	`, id)
}

func (s *PostgresStorage) GetByIDForUserContext(ctx context.Context, userID uuid.UUID, id int64) (task.Task, error) {
	if userID == uuid.Nil {
		return task.Task{}, fmt.Errorf("get user task: valid user ID is required")
	}

	return s.getTaskContext(ctx, `
		SELECT id, user_id, name, status, created_at, tags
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

func (s *PostgresStorage) CompleteTaskContext(ctx context.Context, id int64) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin task completion transaction: %w", err)
	}
	defer tx.Rollback()

	var currentStatus string
	err = tx.QueryRowContext(ctx, `
		SELECT status
		FROM tasks
		WHERE id = $1
		FOR UPDATE
	`, id).Scan(&currentStatus)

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
