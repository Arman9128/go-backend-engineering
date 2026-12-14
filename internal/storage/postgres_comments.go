package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/Arman9128/go-backend-engineering/internal/task"
	"github.com/google/uuid"
)

// commentsChangedEvent tells the task's board that its comments changed;
// clients with the task open reload them.
const commentsChangedEvent = "task.comments_changed"

const commentSelect = `
	SELECT c.id, c.task_id, c.author_id, u.name, u.email, c.body, c.created_at, c.updated_at
	FROM task_comments AS c
	LEFT JOIN users AS u ON u.id = c.author_id
`

func scanComment(row rowScanner) (task.Comment, error) {
	var (
		comment     task.Comment
		authorID    uuid.NullUUID
		authorName  sql.NullString
		authorEmail sql.NullString
	)
	if err := row.Scan(&comment.ID, &comment.TaskID, &authorID, &authorName, &authorEmail,
		&comment.Body, &comment.CreatedAt, &comment.UpdatedAt); err != nil {
		return task.Comment{}, err
	}
	comment.Author = scanAssignee(authorID, authorName, authorEmail)
	return comment, nil
}

// taskAccess returns the board of a task and the actor's role on it: ""
// for an administrator who is not a member. A task the actor cannot see
// is reported as not found.
func taskAccess(ctx context.Context, q rowQueryer, boardID int64, actor task.Actor) (string, error) {
	role, err := boardRole(ctx, q, boardID, actor.ID)
	if err != nil {
		return "", err
	}
	if role == "" && !actor.Admin {
		return "", task.ErrNotFound
	}
	return role, nil
}

// lockTaskForComments locks a task for a comment change and returns it
// with the actor's role on its board.
func lockTaskForComments(ctx context.Context, tx *sql.Tx, taskID int64, actor task.Actor) (lockedTask, string, error) {
	current, err := lockTaskForUpdate(ctx, tx, taskID, nil)
	if err != nil {
		return lockedTask{}, "", err
	}
	role, err := taskAccess(ctx, tx, current.BoardID, actor)
	if err != nil {
		return lockedTask{}, "", err
	}
	return current, role, nil
}

func (s *PostgresStorage) ListTaskCommentsContext(
	ctx context.Context,
	actor task.Actor,
	taskID int64,
	limit, offset int,
) ([]task.Comment, int, error) {
	var boardID int64
	err := s.db.QueryRowContext(ctx, `SELECT board_id FROM tasks WHERE id = $1`, taskID).Scan(&boardID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, 0, task.ErrNotFound
	}
	if err != nil {
		return nil, 0, fmt.Errorf("find task %d: %w", taskID, err)
	}
	if _, err := taskAccess(ctx, s.db, boardID, actor); err != nil {
		return nil, 0, err
	}

	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM task_comments WHERE task_id = $1`, taskID).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count comments of task %d: %w", taskID, err)
	}

	rows, err := s.db.QueryContext(ctx, commentSelect+`
		WHERE c.task_id = $1
		ORDER BY c.created_at, c.id
		LIMIT $2 OFFSET $3
	`, taskID, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list comments of task %d: %w", taskID, err)
	}
	defer rows.Close()

	comments := []task.Comment{}
	for rows.Next() {
		comment, err := scanComment(rows)
		if err != nil {
			return nil, 0, fmt.Errorf("scan comment: %w", err)
		}
		comments = append(comments, comment)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("read comments of task %d: %w", taskID, err)
	}
	return comments, total, nil
}

func (s *PostgresStorage) AddTaskCommentContext(
	ctx context.Context,
	actor task.Actor,
	taskID int64,
	body string,
) (task.Comment, error) {
	var comment task.Comment
	err := s.withTx(ctx, "comment creation", func(tx *sql.Tx) error {
		current, role, err := lockTaskForComments(ctx, tx, taskID, actor)
		if err != nil {
			return err
		}
		if !actor.Admin && !task.CanEditBoard(role) {
			return fmt.Errorf("comment as a %s: %w", role, task.ErrForbidden)
		}
		if current.Archived {
			return fmt.Errorf("comment on task %d: %w", taskID, task.ErrTaskArchived)
		}

		var id int64
		if err := tx.QueryRowContext(ctx, `
			INSERT INTO task_comments (task_id, author_id, body) VALUES ($1, $2, $3) RETURNING id
		`, taskID, actor.ID, body).Scan(&id); err != nil {
			return fmt.Errorf("save comment: %w", err)
		}
		if comment, err = scanComment(tx.QueryRowContext(ctx, commentSelect+`WHERE c.id = $1`, id)); err != nil {
			return fmt.Errorf("read new comment: %w", err)
		}
		return recordCommentChange(ctx, tx, taskID, current, comment.ID, actor.ID, "added")
	})
	if err != nil {
		return task.Comment{}, err
	}
	return comment, nil
}

// lockComment locks a comment of a task and returns its author.
func lockComment(ctx context.Context, tx *sql.Tx, taskID, commentID int64) (uuid.NullUUID, error) {
	var authorID uuid.NullUUID
	err := tx.QueryRowContext(ctx, `
		SELECT author_id FROM task_comments WHERE id = $1 AND task_id = $2 FOR UPDATE
	`, commentID, taskID).Scan(&authorID)
	if errors.Is(err, sql.ErrNoRows) {
		return uuid.NullUUID{}, task.ErrCommentNotFound
	}
	if err != nil {
		return uuid.NullUUID{}, fmt.Errorf("lock comment %d: %w", commentID, err)
	}
	return authorID, nil
}

func (s *PostgresStorage) UpdateTaskCommentContext(
	ctx context.Context,
	actor task.Actor,
	taskID, commentID int64,
	body string,
) (task.Comment, error) {
	var comment task.Comment
	err := s.withTx(ctx, "comment update", func(tx *sql.Tx) error {
		current, _, err := lockTaskForComments(ctx, tx, taskID, actor)
		if err != nil {
			return err
		}
		authorID, err := lockComment(ctx, tx, taskID, commentID)
		if err != nil {
			return err
		}
		// Only the author rewrites their words.
		if !authorID.Valid || authorID.UUID != actor.ID {
			return fmt.Errorf("edit another user's comment: %w", task.ErrForbidden)
		}
		if current.Archived {
			return fmt.Errorf("edit comment %d: %w", commentID, task.ErrTaskArchived)
		}

		if _, err := tx.ExecContext(ctx, `
			UPDATE task_comments SET body = $1, updated_at = NOW() WHERE id = $2
		`, body, commentID); err != nil {
			return fmt.Errorf("update comment %d: %w", commentID, err)
		}
		if comment, err = scanComment(tx.QueryRowContext(ctx, commentSelect+`WHERE c.id = $1`, commentID)); err != nil {
			return fmt.Errorf("read updated comment: %w", err)
		}
		return recordCommentChange(ctx, tx, taskID, current, commentID, actor.ID, "updated")
	})
	if err != nil {
		return task.Comment{}, err
	}
	return comment, nil
}

func (s *PostgresStorage) DeleteTaskCommentContext(
	ctx context.Context,
	actor task.Actor,
	taskID, commentID int64,
) error {
	return s.withTx(ctx, "comment deletion", func(tx *sql.Tx) error {
		current, role, err := lockTaskForComments(ctx, tx, taskID, actor)
		if err != nil {
			return err
		}
		authorID, err := lockComment(ctx, tx, taskID, commentID)
		if err != nil {
			return err
		}
		isAuthor := authorID.Valid && authorID.UUID == actor.ID
		if !isAuthor && !actor.Admin && role != task.BoardRoleOwner {
			return fmt.Errorf("delete another user's comment: %w", task.ErrForbidden)
		}
		if current.Archived {
			return fmt.Errorf("delete comment %d: %w", commentID, task.ErrTaskArchived)
		}

		if _, err := tx.ExecContext(ctx, `DELETE FROM task_comments WHERE id = $1`, commentID); err != nil {
			return fmt.Errorf("delete comment %d: %w", commentID, err)
		}
		return recordCommentChange(ctx, tx, taskID, current, commentID, actor.ID, "deleted")
	})
}

// recordCommentChange publishes task.comments_changed with the task's new
// comment count.
func recordCommentChange(
	ctx context.Context,
	tx *sql.Tx,
	taskID int64,
	current lockedTask,
	commentID int64,
	actorID uuid.UUID,
	change string,
) error {
	var count int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM task_comments WHERE task_id = $1`, taskID).Scan(&count); err != nil {
		return fmt.Errorf("count comments of task %d: %w", taskID, err)
	}
	return insertOutboxEvent(ctx, tx, "task", taskID, commentsChangedEvent, map[string]any{
		"id":            taskID,
		"user_id":       current.owner(),
		"board_id":      current.BoardID,
		"comment_id":    commentID,
		"actor_id":      actorID,
		"change":        change,
		"comment_count": count,
	})
}
