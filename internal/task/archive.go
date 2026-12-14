package task

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
)

// ErrInvalidArchiveQuery means an archive list request has an invalid
// search text or page.
var ErrInvalidArchiveQuery = errors.New("invalid archive query")

// MaxArchiveSearchLength bounds the search text of the archive list, in
// characters, after trimming.
const MaxArchiveSearchLength = 200

// ArchiveStorage keeps a board's archive. Owners, editors and
// administrators archive and restore tasks; members of any role and
// administrators read the archive. An archived task keeps its status but
// leaves its column, the board's task lists and every task count.
type ArchiveStorage interface {
	// ArchiveTaskContext archives an active task and returns it.
	ArchiveTaskContext(ctx context.Context, actor Actor, taskID int64) (Task, error)
	// RestoreTaskContext puts an archived task back at the end of its
	// status column and returns it.
	RestoreTaskContext(ctx context.Context, actor Actor, taskID int64) (Task, error)
	// ListArchivedTasksContext returns one page of a board's archived tasks,
	// most recently archived first, whose names contain search (ignoring
	// case; an empty search matches every task), and their total number.
	ListArchivedTasksContext(ctx context.Context, actor Actor, boardID int64, search string, limit, offset int) ([]Task, int, error)
}

// NormalizeArchiveSearch trims the search text of the archive list and
// checks its length. Text that is not valid UTF-8 or holds a NUL byte,
// which PostgreSQL text cannot store, is rejected.
func NormalizeArchiveSearch(search string) (string, error) {
	if !utf8.ValidString(search) || strings.ContainsRune(search, 0) {
		return "", fmt.Errorf("search must be text without NUL characters: %w", ErrInvalidArchiveQuery)
	}
	search = strings.TrimSpace(search)
	if utf8.RuneCountInString(search) > MaxArchiveSearchLength {
		return "", fmt.Errorf("search must be at most %d characters: %w", MaxArchiveSearchLength, ErrInvalidArchiveQuery)
	}
	return search, nil
}

func (s *Service) archiveStorage(ctx context.Context, operation string, actor Actor) (ArchiveStorage, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if actor.ID == uuid.Nil {
		return nil, fmt.Errorf("%s: invalid actor", operation)
	}
	storage, ok := s.storage.(ArchiveStorage)
	if !ok {
		return nil, fmt.Errorf("%s: storage does not support the archive", operation)
	}
	return storage, nil
}

// ArchiveTask archives an active task of a board the actor may change.
func (s *Service) ArchiveTask(ctx context.Context, actor Actor, taskID int64) (Task, error) {
	const operation = "archive task"
	storage, err := s.archiveStorage(ctx, operation, actor)
	if err != nil {
		return Task{}, err
	}
	if taskID <= 0 {
		return Task{}, fmt.Errorf("%s: %w", operation, ErrNotFound)
	}
	archived, err := storage.ArchiveTaskContext(ctx, actor, taskID)
	if err != nil {
		return Task{}, fmt.Errorf("archive task %d: %w", taskID, err)
	}
	return archived, nil
}

// RestoreTask puts an archived task back on its board.
func (s *Service) RestoreTask(ctx context.Context, actor Actor, taskID int64) (Task, error) {
	const operation = "restore task"
	storage, err := s.archiveStorage(ctx, operation, actor)
	if err != nil {
		return Task{}, err
	}
	if taskID <= 0 {
		return Task{}, fmt.Errorf("%s: %w", operation, ErrNotFound)
	}
	restored, err := storage.RestoreTaskContext(ctx, actor, taskID)
	if err != nil {
		return Task{}, fmt.Errorf("restore task %d: %w", taskID, err)
	}
	return restored, nil
}

// ListArchivedTasks returns one page of a board's archived tasks matching
// search; see ArchiveStorage.ListArchivedTasksContext.
func (s *Service) ListArchivedTasks(
	ctx context.Context,
	actor Actor,
	boardID int64,
	search string,
	limit, offset int,
) ([]Task, int, error) {
	const operation = "list archived tasks"
	storage, err := s.archiveStorage(ctx, operation, actor)
	if err != nil {
		return nil, 0, err
	}
	if boardID <= 0 {
		return nil, 0, fmt.Errorf("%s: %w", operation, ErrBoardNotFound)
	}
	if !ValidPage(limit, offset) {
		return nil, 0, fmt.Errorf("%s: invalid page: %w", operation, ErrInvalidArchiveQuery)
	}
	if search, err = NormalizeArchiveSearch(search); err != nil {
		return nil, 0, fmt.Errorf("%s: %w", operation, err)
	}
	items, total, err := storage.ListArchivedTasksContext(ctx, actor, boardID, search, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list archived tasks of board %d: %w", boardID, err)
	}
	return items, total, nil
}
