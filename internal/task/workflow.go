package task

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

// WorkflowStorage manages the statuses (workflow columns) of a board. Any
// member may list them; only the owner or an administrator changes them.
type WorkflowStorage interface {
	ListBoardStatusesContext(ctx context.Context, actor Actor, boardID int64) ([]BoardStatus, error)
	CreateBoardStatusContext(ctx context.Context, actor Actor, boardID int64, draft StatusDraft) (BoardStatus, error)
	UpdateBoardStatusContext(ctx context.Context, actor Actor, boardID, statusID int64, draft StatusDraft) (BoardStatus, error)
	ReorderBoardStatusesContext(ctx context.Context, actor Actor, boardID int64, statusIDs []int64) ([]BoardStatus, error)
	DeleteBoardStatusContext(ctx context.Context, actor Actor, deletion StatusDeletion) error
}

// BoardActivityStorage lists the history of a board's workflow, newest
// first. Members of any role read it while the board exists; administrators
// read it on any board, and after the board is deleted. Anyone else gets
// ErrBoardNotFound.
type BoardActivityStorage interface {
	ListBoardActivityContext(ctx context.Context, actor Actor, boardID int64, limit, offset int) ([]BoardActivity, int, error)
}

const maxStatusNameLength = 50

var statusColorPattern = regexp.MustCompile(`^#[0-9a-f]{6}$`)

// normalizeStatusDraft trims and validates the fields that are set. With
// complete, every field except IsInitial and IsFinal must be set.
func normalizeStatusDraft(draft StatusDraft, complete bool) (StatusDraft, error) {
	if complete && (draft.Name == nil || draft.Color == nil) {
		return StatusDraft{}, fmt.Errorf("name and color are required: %w", ErrInvalidStatus)
	}

	normalized := StatusDraft{IsInitial: draft.IsInitial, IsFinal: draft.IsFinal}
	if draft.Name != nil {
		name := strings.TrimSpace(*draft.Name)
		if name == "" || utf8.RuneCountInString(name) > maxStatusNameLength {
			return StatusDraft{}, fmt.Errorf("name must contain 1 to %d characters: %w", maxStatusNameLength, ErrInvalidStatus)
		}
		normalized.Name = &name
	}
	if draft.Color != nil {
		color := strings.ToLower(strings.TrimSpace(*draft.Color))
		if !statusColorPattern.MatchString(color) {
			return StatusDraft{}, fmt.Errorf("color must look like #1a2b3c: %w", ErrInvalidStatus)
		}
		normalized.Color = &color
	}
	if normalized.IsInitial != nil && !*normalized.IsInitial {
		// A board always has an initial status; it changes only by making
		// another status initial.
		return StatusDraft{}, fmt.Errorf("make another status initial instead: %w", ErrWorkflowConflict)
	}
	if normalized.IsFinal != nil && !*normalized.IsFinal {
		// Likewise a board always has a final status.
		return StatusDraft{}, fmt.Errorf("make another status final instead: %w", ErrWorkflowConflict)
	}
	return normalized, nil
}

func (s *Service) workflowStorage(ctx context.Context, operation string, actor Actor, boardID int64) (WorkflowStorage, error) {
	if err := validateMemberRequest(ctx, operation, actor, boardID); err != nil {
		return nil, err
	}
	storage, ok := s.storage.(WorkflowStorage)
	if !ok {
		return nil, fmt.Errorf("%s: storage does not support workflows", operation)
	}
	return storage, nil
}

func (s *Service) ListBoardStatuses(ctx context.Context, actor Actor, boardID int64) ([]BoardStatus, error) {
	storage, err := s.workflowStorage(ctx, "list board statuses", actor, boardID)
	if err != nil {
		return nil, err
	}
	statuses, err := storage.ListBoardStatusesContext(ctx, actor, boardID)
	if err != nil {
		return nil, fmt.Errorf("list statuses of board %d: %w", boardID, err)
	}
	return statuses, nil
}

// ListBoardActivity returns one page of the board's workflow history and the
// total number of entries.
func (s *Service) ListBoardActivity(
	ctx context.Context,
	actor Actor,
	boardID int64,
	limit, offset int,
) ([]BoardActivity, int, error) {
	const operation = "list board activity"
	if err := validateMemberRequest(ctx, operation, actor, boardID); err != nil {
		return nil, 0, err
	}
	if !ValidPage(limit, offset) {
		return nil, 0, fmt.Errorf("%s: invalid pagination", operation)
	}
	storage, ok := s.storage.(BoardActivityStorage)
	if !ok {
		return nil, 0, fmt.Errorf("%s: storage does not support board activity", operation)
	}

	items, total, err := storage.ListBoardActivityContext(ctx, actor, boardID, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list activity of board %d: %w", boardID, err)
	}
	return items, total, nil
}

func (s *Service) CreateBoardStatus(ctx context.Context, actor Actor, boardID int64, draft StatusDraft) (BoardStatus, error) {
	storage, err := s.workflowStorage(ctx, "create board status", actor, boardID)
	if err != nil {
		return BoardStatus{}, err
	}
	draft, err = normalizeStatusDraft(draft, true)
	if err != nil {
		return BoardStatus{}, fmt.Errorf("create board status: %w", err)
	}

	status, err := storage.CreateBoardStatusContext(ctx, actor, boardID, draft)
	if err != nil {
		return BoardStatus{}, fmt.Errorf("create status on board %d: %w", boardID, err)
	}
	return status, nil
}

func (s *Service) UpdateBoardStatus(
	ctx context.Context,
	actor Actor,
	boardID, statusID int64,
	draft StatusDraft,
) (BoardStatus, error) {
	storage, err := s.workflowStorage(ctx, "update board status", actor, boardID)
	if err != nil {
		return BoardStatus{}, err
	}
	if statusID <= 0 {
		return BoardStatus{}, fmt.Errorf("update board status: %w", ErrStatusNotFound)
	}
	draft, err = normalizeStatusDraft(draft, false)
	if err != nil {
		return BoardStatus{}, fmt.Errorf("update board status: %w", err)
	}
	if draft == (StatusDraft{}) {
		return BoardStatus{}, fmt.Errorf("update board status: nothing to change: %w", ErrInvalidStatus)
	}

	status, err := storage.UpdateBoardStatusContext(ctx, actor, boardID, statusID, draft)
	if err != nil {
		return BoardStatus{}, fmt.Errorf("update status %d on board %d: %w", statusID, boardID, err)
	}
	return status, nil
}

func (s *Service) ReorderBoardStatuses(
	ctx context.Context,
	actor Actor,
	boardID int64,
	statusIDs []int64,
) ([]BoardStatus, error) {
	storage, err := s.workflowStorage(ctx, "reorder board statuses", actor, boardID)
	if err != nil {
		return nil, err
	}
	if len(statusIDs) == 0 || len(statusIDs) > MaxBoardStatuses {
		return nil, fmt.Errorf("reorder board statuses: invalid status list: %w", ErrWorkflowConflict)
	}
	seen := make(map[int64]struct{}, len(statusIDs))
	for _, id := range statusIDs {
		if _, duplicate := seen[id]; id <= 0 || duplicate {
			return nil, fmt.Errorf("reorder board statuses: invalid status list: %w", ErrWorkflowConflict)
		}
		seen[id] = struct{}{}
	}

	statuses, err := storage.ReorderBoardStatusesContext(ctx, actor, boardID, statusIDs)
	if err != nil {
		return nil, fmt.Errorf("reorder statuses of board %d: %w", boardID, err)
	}
	return statuses, nil
}

func (s *Service) DeleteBoardStatus(ctx context.Context, actor Actor, deletion StatusDeletion) error {
	storage, err := s.workflowStorage(ctx, "delete board status", actor, deletion.BoardID)
	if err != nil {
		return err
	}
	if deletion.StatusID <= 0 {
		return fmt.Errorf("delete board status: %w", ErrStatusNotFound)
	}
	if deletion.TargetStatusID < 0 || deletion.TargetStatusID == deletion.StatusID {
		return fmt.Errorf("delete board status: invalid target status: %w", ErrWorkflowConflict)
	}

	if err := storage.DeleteBoardStatusContext(ctx, actor, deletion); err != nil {
		return fmt.Errorf("delete status %d on board %d: %w", deletion.StatusID, deletion.BoardID, err)
	}
	return nil
}
