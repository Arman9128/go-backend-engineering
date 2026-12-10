package task

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
)

type projectRecordingStorage struct {
	Storage
	calls int
	draft ProjectDraft
}

func (s *projectRecordingStorage) ListProjectsContext(context.Context, Actor) ([]Project, error) {
	s.calls++
	return nil, nil
}

func (s *projectRecordingStorage) GetProjectContext(context.Context, Actor, int64) (Project, []Board, error) {
	s.calls++
	return Project{}, nil, nil
}

func (s *projectRecordingStorage) CreateProjectContext(_ context.Context, _ Actor, draft ProjectDraft) (Project, error) {
	s.calls++
	s.draft = draft
	return Project{}, nil
}

func (s *projectRecordingStorage) UpdateProjectContext(_ context.Context, _ Actor, _ int64, draft ProjectDraft) (Project, error) {
	s.calls++
	s.draft = draft
	return Project{}, nil
}

func (s *projectRecordingStorage) DeleteProjectContext(context.Context, Actor, int64) error {
	s.calls++
	return nil
}

func (s *projectRecordingStorage) SetBoardProjectContext(context.Context, Actor, int64, *int64) (Board, error) {
	s.calls++
	return Board{}, nil
}

func (s *projectRecordingStorage) ProjectAnalyticsContext(context.Context, Actor, int64) (ProjectAnalytics, error) {
	s.calls++
	return ProjectAnalytics{}, nil
}

func TestCreateProjectNormalizesDraft(t *testing.T) {
	storage := &projectRecordingStorage{}
	service := NewService("Test API", storage)
	if _, err := service.CreateProject(context.Background(), Actor{ID: uuid.New()}, ProjectDraft{Name: ptr("  Platform ")}); err != nil {
		t.Fatalf("create project: %v", err)
	}
	if *storage.draft.Name != "Platform" || storage.draft.Description == nil || *storage.draft.Description != "" {
		t.Errorf("draft = %+v, want a trimmed name and an empty description", storage.draft)
	}
}

func TestProjectServiceRejectsInvalidInput(t *testing.T) {
	ctx := context.Background()
	actor := Actor{ID: uuid.New()}
	tests := []struct {
		name string
		call func(*Service) error
		want error
	}{
		{"missing name", func(s *Service) error {
			_, err := s.CreateProject(ctx, actor, ProjectDraft{Description: ptr("x")})
			return err
		}, ErrInvalidProject},
		{"long description", func(s *Service) error {
			_, err := s.UpdateProject(ctx, actor, 1, ProjectDraft{Description: ptr(strings.Repeat("a", MaxProjectDescriptionLength+1))})
			return err
		}, ErrInvalidProject},
		{"empty update", func(s *Service) error { _, err := s.UpdateProject(ctx, actor, 1, ProjectDraft{}); return err }, ErrInvalidProject},
		{"bad project", func(s *Service) error { return s.DeleteProject(ctx, actor, 0) }, ErrProjectNotFound},
		{"bad target project", func(s *Service) error { _, err := s.SetBoardProject(ctx, actor, 1, ptr(int64(-1))); return err }, ErrProjectNotFound},
		{"bad board", func(s *Service) error { _, err := s.SetBoardProject(ctx, actor, 0, nil); return err }, ErrBoardNotFound},
		{"nil actor", func(s *Service) error { _, err := s.ListProjects(ctx, Actor{}); return err }, nil},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			storage := &projectRecordingStorage{}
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
