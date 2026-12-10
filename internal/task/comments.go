package task

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

var (
	ErrCommentNotFound = errors.New("comment not found")
	// ErrInvalidComment means a comment is empty or too long.
	ErrInvalidComment = errors.New("invalid comment")
)

// MaxCommentLength bounds a sanitized comment, in bytes of HTML.
const MaxCommentLength = 10000

// Comment is a message about a task. Author is nil once the author's
// account is deleted.
type Comment struct {
	ID        int64
	TaskID    int64
	Author    *UserRef
	Body      string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// CommentStorage keeps task comments. Members of the task's board read
// them; owners and editors write them; authors edit their own; authors,
// the board owner and administrators delete them.
type CommentStorage interface {
	ListTaskCommentsContext(ctx context.Context, actor Actor, taskID int64, limit, offset int) ([]Comment, int, error)
	AddTaskCommentContext(ctx context.Context, actor Actor, taskID int64, body string) (Comment, error)
	UpdateTaskCommentContext(ctx context.Context, actor Actor, taskID, commentID int64, body string) (Comment, error)
	DeleteTaskCommentContext(ctx context.Context, actor Actor, taskID, commentID int64) error
}

// sanitizeComment returns body as safe HTML, or ErrInvalidComment when it
// has no visible text or is too long.
func sanitizeComment(body string) (string, error) {
	clean, err := SanitizeDescription(body)
	if err != nil || len(clean) > MaxCommentLength {
		return "", fmt.Errorf("comment must be at most %d bytes: %w", MaxCommentLength, ErrInvalidComment)
	}
	if clean == "" {
		return "", fmt.Errorf("comment cannot be empty: %w", ErrInvalidComment)
	}
	return clean, nil
}

func (s *Service) commentStorage(ctx context.Context, operation string, actor Actor, taskID int64) (CommentStorage, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if actor.ID == uuid.Nil {
		return nil, fmt.Errorf("%s: invalid actor", operation)
	}
	if taskID <= 0 {
		return nil, fmt.Errorf("%s: %w", operation, ErrNotFound)
	}
	storage, ok := s.storage.(CommentStorage)
	if !ok {
		return nil, fmt.Errorf("%s: storage does not support comments", operation)
	}
	return storage, nil
}

func (s *Service) ListTaskComments(ctx context.Context, actor Actor, taskID int64, limit, offset int) ([]Comment, int, error) {
	storage, err := s.commentStorage(ctx, "list task comments", actor, taskID)
	if err != nil {
		return nil, 0, err
	}
	if limit <= 0 || limit > 100 || offset < 0 {
		return nil, 0, fmt.Errorf("list task comments: invalid pagination")
	}
	comments, total, err := storage.ListTaskCommentsContext(ctx, actor, taskID, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list comments of task %d: %w", taskID, err)
	}
	return comments, total, nil
}

func (s *Service) AddTaskComment(ctx context.Context, actor Actor, taskID int64, body string) (Comment, error) {
	storage, err := s.commentStorage(ctx, "add task comment", actor, taskID)
	if err != nil {
		return Comment{}, err
	}
	if body, err = sanitizeComment(body); err != nil {
		return Comment{}, fmt.Errorf("add task comment: %w", err)
	}
	comment, err := storage.AddTaskCommentContext(ctx, actor, taskID, body)
	if err != nil {
		return Comment{}, fmt.Errorf("comment on task %d: %w", taskID, err)
	}
	return comment, nil
}

func (s *Service) UpdateTaskComment(ctx context.Context, actor Actor, taskID, commentID int64, body string) (Comment, error) {
	storage, err := s.commentStorage(ctx, "update task comment", actor, taskID)
	if err != nil {
		return Comment{}, err
	}
	if commentID <= 0 {
		return Comment{}, fmt.Errorf("update task comment: %w", ErrCommentNotFound)
	}
	if body, err = sanitizeComment(body); err != nil {
		return Comment{}, fmt.Errorf("update task comment: %w", err)
	}
	comment, err := storage.UpdateTaskCommentContext(ctx, actor, taskID, commentID, body)
	if err != nil {
		return Comment{}, fmt.Errorf("update comment %d of task %d: %w", commentID, taskID, err)
	}
	return comment, nil
}

func (s *Service) DeleteTaskComment(ctx context.Context, actor Actor, taskID, commentID int64) error {
	storage, err := s.commentStorage(ctx, "delete task comment", actor, taskID)
	if err != nil {
		return err
	}
	if commentID <= 0 {
		return fmt.Errorf("delete task comment: %w", ErrCommentNotFound)
	}
	if err := storage.DeleteTaskCommentContext(ctx, actor, taskID, commentID); err != nil {
		return fmt.Errorf("delete comment %d of task %d: %w", commentID, taskID, err)
	}
	return nil
}
