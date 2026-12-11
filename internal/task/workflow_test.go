package task

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

type workflowRecordingStorage struct {
	Storage
	calls int
	draft StatusDraft
}

func (s *workflowRecordingStorage) ListBoardStatusesContext(context.Context, Actor, int64) ([]BoardStatus, error) {
	s.calls++
	return nil, nil
}

func (s *workflowRecordingStorage) CreateBoardStatusContext(_ context.Context, _ Actor, _ int64, draft StatusDraft) (BoardStatus, error) {
	s.calls++
	s.draft = draft
	return BoardStatus{}, nil
}

func (s *workflowRecordingStorage) UpdateBoardStatusContext(_ context.Context, _ Actor, _, _ int64, draft StatusDraft) (BoardStatus, error) {
	s.calls++
	s.draft = draft
	return BoardStatus{}, nil
}

func (s *workflowRecordingStorage) ReorderBoardStatusesContext(context.Context, Actor, int64, []int64) ([]BoardStatus, error) {
	s.calls++
	return nil, nil
}

func (s *workflowRecordingStorage) DeleteBoardStatusContext(context.Context, Actor, StatusDeletion) error {
	s.calls++
	return nil
}

func ptr[T any](value T) *T { return &value }

func TestWorkflowServiceNormalizesDrafts(t *testing.T) {
	storage := &workflowRecordingStorage{}
	service := NewService("Test API", storage)
	actor := Actor{ID: uuid.New()}

	_, err := service.CreateBoardStatus(context.Background(), actor, 1, StatusDraft{
		Name: ptr("  Review  "), Color: ptr(" #AA00FF "),
	})
	if err != nil {
		t.Fatalf("create status: %v", err)
	}
	if *storage.draft.Name != "Review" || *storage.draft.Color != "#aa00ff" {
		t.Errorf("normalized draft = %q %q, want trimmed name and lower-case color", *storage.draft.Name, *storage.draft.Color)
	}

	if _, err := service.UpdateBoardStatus(context.Background(), actor, 1, 2, StatusDraft{Color: ptr("#123456")}); err != nil {
		t.Fatalf("partial update: %v", err)
	}
	if storage.draft.Name != nil || *storage.draft.Color != "#123456" {
		t.Errorf("partial update draft = %+v, want only the color", storage.draft)
	}

	if _, err := service.UpdateBoardStatus(context.Background(), actor, 1, 2, StatusDraft{IsFinal: ptr(true)}); err != nil {
		t.Fatalf("make status final: %v", err)
	}
	if storage.draft.IsFinal == nil || !*storage.draft.IsFinal || storage.draft.Name != nil || storage.draft.IsInitial != nil {
		t.Errorf("final update draft = %+v, want only IsFinal", storage.draft)
	}
}

func TestWorkflowServiceValidatesBeforeStorage(t *testing.T) {
	ctx := context.Background()
	actor := Actor{ID: uuid.New()}
	valid := func() StatusDraft {
		return StatusDraft{Name: ptr("Review"), Color: ptr("#aa00ff")}
	}

	tests := []struct {
		name string
		call func(*Service) error
		want error
	}{
		{"missing fields", func(s *Service) error {
			_, err := s.CreateBoardStatus(ctx, actor, 1, StatusDraft{Name: ptr("Review")})
			return err
		}, ErrInvalidStatus},
		{"blank name", func(s *Service) error {
			draft := valid()
			draft.Name = ptr("   ")
			_, err := s.CreateBoardStatus(ctx, actor, 1, draft)
			return err
		}, ErrInvalidStatus},
		{"long name", func(s *Service) error {
			draft := valid()
			draft.Name = ptr(string(make([]rune, 51)))
			_, err := s.CreateBoardStatus(ctx, actor, 1, draft)
			return err
		}, ErrInvalidStatus},
		{"bad color", func(s *Service) error {
			draft := valid()
			draft.Color = ptr("red")
			_, err := s.CreateBoardStatus(ctx, actor, 1, draft)
			return err
		}, ErrInvalidStatus},
		{"unset initial", func(s *Service) error {
			_, err := s.UpdateBoardStatus(ctx, actor, 1, 2, StatusDraft{IsInitial: ptr(false)})
			return err
		}, ErrWorkflowConflict},
		{"unset final", func(s *Service) error {
			_, err := s.UpdateBoardStatus(ctx, actor, 1, 2, StatusDraft{IsFinal: ptr(false)})
			return err
		}, ErrWorkflowConflict},
		{"empty update", func(s *Service) error {
			_, err := s.UpdateBoardStatus(ctx, actor, 1, 2, StatusDraft{})
			return err
		}, ErrInvalidStatus},
		{"duplicate reorder", func(s *Service) error {
			_, err := s.ReorderBoardStatuses(ctx, actor, 1, []int64{3, 3})
			return err
		}, ErrWorkflowConflict},
		{"empty reorder", func(s *Service) error {
			_, err := s.ReorderBoardStatuses(ctx, actor, 1, nil)
			return err
		}, ErrWorkflowConflict},
		{"delete into itself", func(s *Service) error {
			return s.DeleteBoardStatus(ctx, actor, StatusDeletion{BoardID: 1, StatusID: 2, TargetStatusID: 2})
		}, ErrWorkflowConflict},
		{"no actor", func(s *Service) error {
			_, err := s.ListBoardStatuses(ctx, Actor{}, 1)
			return err
		}, nil},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			storage := &workflowRecordingStorage{}
			err := test.call(NewService("Test API", storage))
			if err == nil || (test.want != nil && !errors.Is(err, test.want)) {
				t.Fatalf("error = %v, want %v", err, test.want)
			}
			if storage.calls != 0 {
				t.Error("storage was called for an invalid request")
			}
		})
	}
}
