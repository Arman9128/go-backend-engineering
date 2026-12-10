package task

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
)

type labelRecordingStorage struct {
	Storage
	calls int
	draft LabelDraft
}

func (s *labelRecordingStorage) ListBoardLabelsContext(context.Context, Actor, int64) ([]Label, error) {
	s.calls++
	return nil, nil
}

func (s *labelRecordingStorage) CreateBoardLabelContext(_ context.Context, _ Actor, _ int64, draft LabelDraft) (Label, error) {
	s.calls++
	s.draft = draft
	return Label{}, nil
}

func (s *labelRecordingStorage) UpdateBoardLabelContext(_ context.Context, _ Actor, _, _ int64, draft LabelDraft) (Label, error) {
	s.calls++
	s.draft = draft
	return Label{}, nil
}

func (s *labelRecordingStorage) DeleteBoardLabelContext(context.Context, Actor, int64, int64) error {
	s.calls++
	return nil
}

func TestLabelServiceNormalizesDrafts(t *testing.T) {
	storage := &labelRecordingStorage{}
	service := NewService("Test API", storage)
	actor := Actor{ID: uuid.New()}

	if _, err := service.CreateBoardLabel(context.Background(), actor, 1, LabelDraft{
		Name: ptr("  Bug  "), Color: ptr(" #D14343 "),
	}); err != nil {
		t.Fatalf("create label: %v", err)
	}
	if *storage.draft.Name != "Bug" || *storage.draft.Color != "#d14343" {
		t.Errorf("draft = %q %q, want trimmed name and lower-case color", *storage.draft.Name, *storage.draft.Color)
	}

	if _, err := service.UpdateBoardLabel(context.Background(), actor, 1, 2, LabelDraft{Color: ptr("#00ff00")}); err != nil {
		t.Fatalf("update label: %v", err)
	}
	if storage.draft.Name != nil || *storage.draft.Color != "#00ff00" {
		t.Errorf("update draft = %+v, want only the color", storage.draft)
	}
}

func TestLabelServiceRejectsInvalidInput(t *testing.T) {
	ctx := context.Background()
	actor := Actor{ID: uuid.New()}
	tests := []struct {
		name string
		call func(*Service) error
		want error
	}{
		{"missing color", func(s *Service) error {
			_, err := s.CreateBoardLabel(ctx, actor, 1, LabelDraft{Name: ptr("Bug")})
			return err
		}, ErrInvalidLabel},
		{"blank name", func(s *Service) error {
			_, err := s.CreateBoardLabel(ctx, actor, 1, LabelDraft{Name: ptr(" "), Color: ptr("#000000")})
			return err
		}, ErrInvalidLabel},
		{"long name", func(s *Service) error {
			_, err := s.CreateBoardLabel(ctx, actor, 1, LabelDraft{Name: ptr(strings.Repeat("é", MaxLabelNameLength+1)), Color: ptr("#000000")})
			return err
		}, ErrInvalidLabel},
		{"bad color", func(s *Service) error {
			_, err := s.UpdateBoardLabel(ctx, actor, 1, 2, LabelDraft{Color: ptr("red")})
			return err
		}, ErrInvalidLabel},
		{"empty update", func(s *Service) error {
			_, err := s.UpdateBoardLabel(ctx, actor, 1, 2, LabelDraft{})
			return err
		}, ErrInvalidLabel},
		{"bad label", func(s *Service) error { return s.DeleteBoardLabel(ctx, actor, 1, 0) }, ErrLabelNotFound},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			storage := &labelRecordingStorage{}
			err := test.call(NewService("Test API", storage))
			if !errors.Is(err, test.want) {
				t.Fatalf("error = %v, want %v", err, test.want)
			}
			if storage.calls != 0 {
				t.Errorf("storage calls = %d, want 0", storage.calls)
			}
		})
	}
}

func TestNormalizeLabelIDs(t *testing.T) {
	ids, err := NormalizeLabelIDs([]int64{5, 2, 5, 9})
	if err != nil || fmt.Sprint(ids) != "[2 5 9]" {
		t.Errorf("ids = %v, %v; want sorted and unique", ids, err)
	}
	if ids, err := NormalizeLabelIDs(nil); err != nil || ids == nil || len(ids) != 0 {
		t.Errorf("nil ids = %#v, %v; want an empty list", ids, err)
	}
	if _, err := NormalizeLabelIDs([]int64{0}); !errors.Is(err, ErrInvalidLabel) {
		t.Errorf("zero ID error = %v, want ErrInvalidLabel", err)
	}
	tooMany := make([]int64, MaxTaskLabels+1)
	for i := range tooMany {
		tooMany[i] = int64(i + 1)
	}
	if _, err := NormalizeLabelIDs(tooMany); !errors.Is(err, ErrInvalidLabel) {
		t.Errorf("too many error = %v, want ErrInvalidLabel", err)
	}
}

func TestCreateUserTaskLabelsNeedBoard(t *testing.T) {
	storage := newOwnedMockStorage()
	service := NewService("Test API", storage)
	_, err := service.CreateUserTask(context.Background(), uuid.New(), NewTask{Name: "x", LabelIDs: []int64{1}})
	if !errors.Is(err, ErrInvalidTask) || storage.saveForUserCalls != 0 {
		t.Fatalf("error = %v, save calls = %d; want ErrInvalidTask and no save", err, storage.saveForUserCalls)
	}

	boardID := int64(4)
	created, err := service.CreateUserTask(context.Background(), uuid.New(), NewTask{BoardID: &boardID, Name: "x", LabelIDs: []int64{3, 1, 3}})
	if err != nil || len(created.Labels) != 2 || created.Labels[0].ID != 1 {
		t.Fatalf("created labels = %+v, %v; want [1 3]", created, err)
	}
}
