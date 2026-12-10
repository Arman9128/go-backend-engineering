package task

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
)

type commentRecordingStorage struct {
	Storage
	calls int
	body  string
}

func (s *commentRecordingStorage) ListTaskCommentsContext(context.Context, Actor, int64, int, int) ([]Comment, int, error) {
	s.calls++
	return nil, 0, nil
}

func (s *commentRecordingStorage) AddTaskCommentContext(_ context.Context, _ Actor, _ int64, body string) (Comment, error) {
	s.calls++
	s.body = body
	return Comment{Body: body}, nil
}

func (s *commentRecordingStorage) UpdateTaskCommentContext(_ context.Context, _ Actor, _, _ int64, body string) (Comment, error) {
	s.calls++
	s.body = body
	return Comment{Body: body}, nil
}

func (s *commentRecordingStorage) DeleteTaskCommentContext(context.Context, Actor, int64, int64) error {
	s.calls++
	return nil
}

func TestCommentServiceSanitizesBody(t *testing.T) {
	storage := &commentRecordingStorage{}
	service := NewService("Test API", storage)
	actor := Actor{ID: uuid.New()}

	if _, err := service.AddTaskComment(context.Background(), actor, 1, `<p onclick="x()">hi<script>alert(1)</script></p>`); err != nil {
		t.Fatalf("add comment: %v", err)
	}
	if storage.body != "<p>hi</p>" {
		t.Errorf("stored body = %q, want sanitized <p>hi</p>", storage.body)
	}
	if _, err := service.UpdateTaskComment(context.Background(), actor, 1, 2, " <b>bold</b> "); err != nil || storage.body != "<b>bold</b>" {
		t.Errorf("updated body = %q, %v", storage.body, err)
	}
}

func TestCommentServiceRejectsInvalidInput(t *testing.T) {
	ctx := context.Background()
	actor := Actor{ID: uuid.New()}
	tests := []struct {
		name string
		call func(*Service) error
		want error
	}{
		{"empty body", func(s *Service) error { _, err := s.AddTaskComment(ctx, actor, 1, "<p> </p>"); return err }, ErrInvalidComment},
		{"script only", func(s *Service) error { _, err := s.AddTaskComment(ctx, actor, 1, "<script>x</script>"); return err }, ErrInvalidComment},
		{"too long", func(s *Service) error {
			_, err := s.AddTaskComment(ctx, actor, 1, strings.Repeat("a", MaxCommentLength+1))
			return err
		}, ErrInvalidComment},
		{"bad task", func(s *Service) error { _, err := s.AddTaskComment(ctx, actor, 0, "hi"); return err }, ErrNotFound},
		{"bad comment", func(s *Service) error { return s.DeleteTaskComment(ctx, actor, 1, 0) }, ErrCommentNotFound},
		{"nil actor", func(s *Service) error { _, _, err := s.ListTaskComments(ctx, Actor{}, 1, 10, 0); return err }, nil},
		{"bad limit", func(s *Service) error { _, _, err := s.ListTaskComments(ctx, actor, 1, 101, 0); return err }, nil},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			storage := &commentRecordingStorage{}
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
