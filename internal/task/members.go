package task

import (
	"context"
	"fmt"
	"net/mail"
	"strings"

	"github.com/google/uuid"
)

// BoardMemberStorage manages who can work on a board. Only the owner (or a
// global administrator) manages members; any member may list them and
// remove themselves.
type BoardMemberStorage interface {
	ListBoardMembersContext(ctx context.Context, actor Actor, boardID int64) ([]BoardMember, error)
	AddBoardMemberContext(ctx context.Context, actor Actor, boardID int64, email, role string) (BoardMember, error)
	UpdateBoardMemberRoleContext(ctx context.Context, actor Actor, boardID int64, userID uuid.UUID, role string) (BoardMember, error)
	RemoveBoardMemberContext(ctx context.Context, actor Actor, boardID int64, userID uuid.UUID) error
}

func (s *Service) memberStorage(operation string) (BoardMemberStorage, error) {
	storage, ok := s.storage.(BoardMemberStorage)
	if !ok {
		return nil, fmt.Errorf("%s: storage does not support board members", operation)
	}
	return storage, nil
}

func validateMemberRequest(ctx context.Context, operation string, actor Actor, boardID int64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if actor.ID == uuid.Nil || boardID <= 0 {
		return fmt.Errorf("%s: invalid actor or board ID", operation)
	}
	return nil
}

func (s *Service) ListBoardMembers(ctx context.Context, actor Actor, boardID int64) ([]BoardMember, error) {
	const operation = "list board members"
	if err := validateMemberRequest(ctx, operation, actor, boardID); err != nil {
		return nil, err
	}
	storage, err := s.memberStorage(operation)
	if err != nil {
		return nil, err
	}

	members, err := storage.ListBoardMembersContext(ctx, actor, boardID)
	if err != nil {
		return nil, fmt.Errorf("list members of board %d: %w", boardID, err)
	}
	return members, nil
}

func (s *Service) AddBoardMember(
	ctx context.Context,
	actor Actor,
	boardID int64,
	email, role string,
) (BoardMember, error) {
	const operation = "add board member"
	if err := validateMemberRequest(ctx, operation, actor, boardID); err != nil {
		return BoardMember{}, err
	}
	email = strings.TrimSpace(email)
	if !isValidEmail(email) {
		return BoardMember{}, fmt.Errorf("%s: invalid email: %w", operation, ErrUserNotFound)
	}
	if !IsAssignableBoardRole(role) {
		return BoardMember{}, fmt.Errorf("%s: role %q: %w", operation, role, ErrInvalidBoardRole)
	}
	storage, err := s.memberStorage(operation)
	if err != nil {
		return BoardMember{}, err
	}

	member, err := storage.AddBoardMemberContext(ctx, actor, boardID, email, role)
	if err != nil {
		return BoardMember{}, fmt.Errorf("add member to board %d: %w", boardID, err)
	}
	return member, nil
}

func (s *Service) UpdateBoardMemberRole(
	ctx context.Context,
	actor Actor,
	boardID int64,
	userID uuid.UUID,
	role string,
) (BoardMember, error) {
	const operation = "update board member"
	if err := validateMemberRequest(ctx, operation, actor, boardID); err != nil {
		return BoardMember{}, err
	}
	if userID == uuid.Nil {
		return BoardMember{}, fmt.Errorf("%s: %w", operation, ErrMemberNotFound)
	}
	if !IsAssignableBoardRole(role) {
		return BoardMember{}, fmt.Errorf("%s: role %q: %w", operation, role, ErrInvalidBoardRole)
	}
	storage, err := s.memberStorage(operation)
	if err != nil {
		return BoardMember{}, err
	}

	member, err := storage.UpdateBoardMemberRoleContext(ctx, actor, boardID, userID, role)
	if err != nil {
		return BoardMember{}, fmt.Errorf("update member of board %d: %w", boardID, err)
	}
	return member, nil
}

func (s *Service) RemoveBoardMember(ctx context.Context, actor Actor, boardID int64, userID uuid.UUID) error {
	const operation = "remove board member"
	if err := validateMemberRequest(ctx, operation, actor, boardID); err != nil {
		return err
	}
	if userID == uuid.Nil {
		return fmt.Errorf("%s: %w", operation, ErrMemberNotFound)
	}
	storage, err := s.memberStorage(operation)
	if err != nil {
		return err
	}

	if err := storage.RemoveBoardMemberContext(ctx, actor, boardID, userID); err != nil {
		return fmt.Errorf("remove member of board %d: %w", boardID, err)
	}
	return nil
}

// isValidEmail accepts a bare address, such as name@example.com.
func isValidEmail(email string) bool {
	parsed, err := mail.ParseAddress(email)
	return err == nil && parsed.Address == email && len(email) <= 254
}
