package task

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
)

type boardRecordingStorage struct {
	Storage
	calls int
	name  string
}

func (s *boardRecordingStorage) ListBoardsPageContext(context.Context, Actor, int, int) ([]Board, int, error) {
	s.calls++
	return nil, 0, nil
}

func (s *boardRecordingStorage) RenameBoardContext(_ context.Context, _ Actor, _ int64, name string) (Board, error) {
	s.calls++
	s.name = name
	return Board{Name: name}, nil
}

func (s *boardRecordingStorage) DeleteBoardContext(context.Context, Actor, int64) error {
	s.calls++
	return nil
}

func TestRenameBoardTrimsName(t *testing.T) {
	storage := &boardRecordingStorage{}
	service := NewService("Test API", storage)
	if _, err := service.RenameBoard(context.Background(), Actor{ID: uuid.New()}, 1, "  Platform  "); err != nil {
		t.Fatalf("rename: %v", err)
	}
	if storage.name != "Platform" {
		t.Errorf("stored name = %q, want trimmed", storage.name)
	}
}

func TestBoardManagementRejectsInvalidInput(t *testing.T) {
	ctx := context.Background()
	actor := Actor{ID: uuid.New()}
	tests := []struct {
		name string
		call func(*Service) error
		want error
	}{
		{"blank name", func(s *Service) error { _, err := s.RenameBoard(ctx, actor, 1, "   "); return err }, ErrInvalidBoard},
		{"long name", func(s *Service) error {
			_, err := s.RenameBoard(ctx, actor, 1, strings.Repeat("a", MaxBoardNameLength+1))
			return err
		}, ErrInvalidBoard},
		{"bad board", func(s *Service) error { return s.DeleteBoard(ctx, actor, 0) }, ErrBoardNotFound},
		{"nil actor", func(s *Service) error { return s.DeleteBoard(ctx, Actor{}, 1) }, nil},
		{"bad limit", func(s *Service) error { _, _, err := s.ListBoardsPage(ctx, actor, 0, 0); return err }, nil},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			storage := &boardRecordingStorage{}
			err := test.call(NewService("Test API", storage))
			if err == nil || (test.want != nil && !errors.Is(err, test.want)) {
				t.Fatalf("error = %v, want %v", err, test.want)
			}
			if storage.calls != 0 {
				t.Errorf("storage calls = %d, want 0", storage.calls)
			}
		})
	}
}
