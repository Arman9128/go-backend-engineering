package task

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

var (
	// ErrLabelNotFound reports a label that is not on the board.
	ErrLabelNotFound = errors.New("label not found on this board")
	// ErrInvalidLabel wraps an invalid label name, color or label list.
	ErrInvalidLabel = errors.New("invalid label")
	// ErrLabelExists reports a label name already used on the board.
	ErrLabelExists = errors.New("a label with this name already exists on the board")
)

const (
	MaxLabelNameLength = 50
	// MaxBoardLabels is the most labels one board may define.
	MaxBoardLabels = 50
	// MaxTaskLabels is the most labels one task may carry.
	MaxTaskLabels = 10
)

// Label is a colored label defined on a board.
type Label struct {
	ID        int64
	BoardID   int64
	Name      string
	Color     string
	TaskCount int
	CreatedAt time.Time
	UpdatedAt time.Time
}

// LabelRef is a label as tasks and events carry it.
type LabelRef struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Color string `json:"color"`
}

// LabelDraft holds the label fields to set; nil fields stay unchanged.
type LabelDraft struct {
	Name  *string
	Color *string
}

// LabelStorage manages a board's labels. Members and administrators list
// them; owners, editors and administrators change them.
type LabelStorage interface {
	ListBoardLabelsContext(ctx context.Context, actor Actor, boardID int64) ([]Label, error)
	CreateBoardLabelContext(ctx context.Context, actor Actor, boardID int64, draft LabelDraft) (Label, error)
	UpdateBoardLabelContext(ctx context.Context, actor Actor, boardID, labelID int64, draft LabelDraft) (Label, error)
	DeleteBoardLabelContext(ctx context.Context, actor Actor, boardID, labelID int64) error
}

// normalizeLabelDraft trims and validates the fields that are set; with
// complete, both must be set.
func normalizeLabelDraft(draft LabelDraft, complete bool) (LabelDraft, error) {
	if complete && (draft.Name == nil || draft.Color == nil) {
		return LabelDraft{}, fmt.Errorf("name and color are required: %w", ErrInvalidLabel)
	}
	if draft.Name == nil && draft.Color == nil {
		return LabelDraft{}, fmt.Errorf("nothing to change: %w", ErrInvalidLabel)
	}

	var normalized LabelDraft
	if draft.Name != nil {
		name := strings.TrimSpace(*draft.Name)
		if name == "" || utf8.RuneCountInString(name) > MaxLabelNameLength {
			return LabelDraft{}, fmt.Errorf("name must contain 1 to %d characters: %w", MaxLabelNameLength, ErrInvalidLabel)
		}
		normalized.Name = &name
	}
	if draft.Color != nil {
		color := strings.ToLower(strings.TrimSpace(*draft.Color))
		if !statusColorPattern.MatchString(color) {
			return LabelDraft{}, fmt.Errorf("color must look like #1a2b3c: %w", ErrInvalidLabel)
		}
		normalized.Color = &color
	}
	return normalized, nil
}

// NormalizeLabelIDs sorts and deduplicates a task's label IDs and checks
// their number.
func NormalizeLabelIDs(ids []int64) ([]int64, error) {
	normalized := slices.Clone(ids)
	slices.Sort(normalized)
	normalized = slices.Compact(normalized)
	if len(normalized) > MaxTaskLabels {
		return nil, fmt.Errorf("a task may carry at most %d labels: %w", MaxTaskLabels, ErrInvalidLabel)
	}
	for _, id := range normalized {
		if id <= 0 {
			return nil, fmt.Errorf("label IDs must be positive: %w", ErrInvalidLabel)
		}
	}
	if normalized == nil {
		normalized = []int64{}
	}
	return normalized, nil
}

func (s *Service) labelStorage(ctx context.Context, operation string, actor Actor, boardID int64) (LabelStorage, error) {
	if err := validateMemberRequest(ctx, operation, actor, boardID); err != nil {
		return nil, err
	}
	storage, ok := s.storage.(LabelStorage)
	if !ok {
		return nil, fmt.Errorf("%s: storage does not support labels", operation)
	}
	return storage, nil
}

func (s *Service) ListBoardLabels(ctx context.Context, actor Actor, boardID int64) ([]Label, error) {
	storage, err := s.labelStorage(ctx, "list board labels", actor, boardID)
	if err != nil {
		return nil, err
	}
	labels, err := storage.ListBoardLabelsContext(ctx, actor, boardID)
	if err != nil {
		return nil, fmt.Errorf("list labels of board %d: %w", boardID, err)
	}
	return labels, nil
}

func (s *Service) CreateBoardLabel(ctx context.Context, actor Actor, boardID int64, draft LabelDraft) (Label, error) {
	storage, err := s.labelStorage(ctx, "create board label", actor, boardID)
	if err != nil {
		return Label{}, err
	}
	if draft, err = normalizeLabelDraft(draft, true); err != nil {
		return Label{}, fmt.Errorf("create board label: %w", err)
	}
	label, err := storage.CreateBoardLabelContext(ctx, actor, boardID, draft)
	if err != nil {
		return Label{}, fmt.Errorf("create label on board %d: %w", boardID, err)
	}
	return label, nil
}

func (s *Service) UpdateBoardLabel(ctx context.Context, actor Actor, boardID, labelID int64, draft LabelDraft) (Label, error) {
	storage, err := s.labelStorage(ctx, "update board label", actor, boardID)
	if err != nil {
		return Label{}, err
	}
	if labelID <= 0 {
		return Label{}, fmt.Errorf("update board label: %w", ErrLabelNotFound)
	}
	if draft, err = normalizeLabelDraft(draft, false); err != nil {
		return Label{}, fmt.Errorf("update board label: %w", err)
	}
	label, err := storage.UpdateBoardLabelContext(ctx, actor, boardID, labelID, draft)
	if err != nil {
		return Label{}, fmt.Errorf("update label %d on board %d: %w", labelID, boardID, err)
	}
	return label, nil
}

func (s *Service) DeleteBoardLabel(ctx context.Context, actor Actor, boardID, labelID int64) error {
	storage, err := s.labelStorage(ctx, "delete board label", actor, boardID)
	if err != nil {
		return err
	}
	if labelID <= 0 {
		return fmt.Errorf("delete board label: %w", ErrLabelNotFound)
	}
	if err := storage.DeleteBoardLabelContext(ctx, actor, boardID, labelID); err != nil {
		return fmt.Errorf("delete label %d on board %d: %w", labelID, boardID, err)
	}
	return nil
}
