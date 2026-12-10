package task

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
)

var (
	// ErrInvalidBoard wraps an invalid board name.
	ErrInvalidBoard = errors.New("invalid board")
	// ErrDefaultBoard rejects deleting a user's default board, where the
	// dashboard opens.
	ErrDefaultBoard = errors.New("the default board cannot be deleted")
)

// MaxBoardNameLength is the most bytes a board name may hold.
const MaxBoardNameLength = 100

// BoardManagementStorage pages through boards and renames and deletes them.
// Only a board's owner or an administrator may rename or delete it.
// Deleting a board deletes its tasks, comments, columns and memberships.
type BoardManagementStorage interface {
	// ListBoardsPageContext lists the boards the actor is a member of, or
	// every board for an administrator, newest first, with their total.
	ListBoardsPageContext(ctx context.Context, actor Actor, limit, offset int) ([]Board, int, error)
	RenameBoardContext(ctx context.Context, actor Actor, boardID int64, name string) (Board, error)
	DeleteBoardContext(ctx context.Context, actor Actor, boardID int64) error
}

func (s *Service) boardManagement(ctx context.Context, operation string, actor Actor) (BoardManagementStorage, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if actor.ID == uuid.Nil {
		return nil, fmt.Errorf("%s: invalid actor", operation)
	}
	storage, ok := s.storage.(BoardManagementStorage)
	if !ok {
		return nil, fmt.Errorf("%s: storage does not support board management", operation)
	}
	return storage, nil
}

func (s *Service) ListBoardsPage(ctx context.Context, actor Actor, limit, offset int) ([]Board, int, error) {
	storage, err := s.boardManagement(ctx, "list boards", actor)
	if err != nil {
		return nil, 0, err
	}
	if limit <= 0 || limit > 100 || offset < 0 {
		return nil, 0, fmt.Errorf("list boards: invalid pagination")
	}
	boards, total, err := storage.ListBoardsPageContext(ctx, actor, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list boards: %w", err)
	}
	return boards, total, nil
}

func (s *Service) RenameBoard(ctx context.Context, actor Actor, boardID int64, name string) (Board, error) {
	storage, err := s.boardManagement(ctx, "rename board", actor)
	if err != nil {
		return Board{}, err
	}
	if boardID <= 0 {
		return Board{}, fmt.Errorf("rename board: %w", ErrBoardNotFound)
	}
	name = strings.TrimSpace(name)
	if name == "" || len(name) > MaxBoardNameLength {
		return Board{}, fmt.Errorf("board name must contain between 1 and %d characters: %w", MaxBoardNameLength, ErrInvalidBoard)
	}
	board, err := storage.RenameBoardContext(ctx, actor, boardID, name)
	if err != nil {
		return Board{}, fmt.Errorf("rename board %d: %w", boardID, err)
	}
	return board, nil
}

func (s *Service) DeleteBoard(ctx context.Context, actor Actor, boardID int64) error {
	storage, err := s.boardManagement(ctx, "delete board", actor)
	if err != nil {
		return err
	}
	if boardID <= 0 {
		return fmt.Errorf("delete board: %w", ErrBoardNotFound)
	}
	if err := storage.DeleteBoardContext(ctx, actor, boardID); err != nil {
		return fmt.Errorf("delete board %d: %w", boardID, err)
	}
	return nil
}
