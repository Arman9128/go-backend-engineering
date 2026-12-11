package task

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

var (
	ErrProjectNotFound = errors.New("project not found")
	// ErrInvalidProject wraps an invalid project name or description, or a
	// board that cannot join the project.
	ErrInvalidProject = errors.New("invalid project")
	ErrProjectExists  = errors.New("you already have a project with this name")
)

const (
	MaxProjectNameLength        = 100
	MaxProjectDescriptionLength = 1000
)

// Project groups boards of its owner.
type Project struct {
	ID          int64
	OwnerID     uuid.UUID
	Name        string
	Description string
	// BoardCount and TaskCount count what the requesting user can see.
	BoardCount int
	TaskCount  int
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// ProjectRef names the project a board belongs to.
type ProjectRef struct {
	ID   int64
	Name string
}

// ProjectDraft holds the project fields to set; nil fields stay unchanged.
type ProjectDraft struct {
	Name        *string
	Description *string
}

// ProjectAnalytics summarizes the tasks of a project's boards that the
// requesting user can see. A task is done when it is in its board's final
// column, and overdue when its due date has passed and it is not done.
type ProjectAnalytics struct {
	TaskCount       int
	DoneCount       int
	OverdueCount    int
	DueSoonCount    int
	UnassignedCount int
	ByPriority      map[string]int
	ByBoard         []BoardAnalytics
	ByAssignee      []AssigneeAnalytics
	CreatedByWeek   []WeekCount
}

type BoardAnalytics struct {
	BoardID      int64
	Name         string
	TaskCount    int
	DoneCount    int
	OverdueCount int
}

// AssigneeAnalytics counts the open tasks of one assignee.
type AssigneeAnalytics struct {
	Assignee  UserRef
	OpenCount int
}

type WeekCount struct {
	// WeekStart is the Monday the week starts on.
	WeekStart time.Time
	Count     int
}

// ProjectStorage manages projects. Their owner or an administrator changes
// them; members of any of their boards see them. A board joins a project
// of its own owner, by that owner or an administrator.
type ProjectStorage interface {
	ListProjectsContext(ctx context.Context, actor Actor) ([]Project, error)
	GetProjectContext(ctx context.Context, actor Actor, projectID int64) (Project, []Board, error)
	CreateProjectContext(ctx context.Context, actor Actor, draft ProjectDraft) (Project, error)
	UpdateProjectContext(ctx context.Context, actor Actor, projectID int64, draft ProjectDraft) (Project, error)
	DeleteProjectContext(ctx context.Context, actor Actor, projectID int64) error
	// SetBoardProjectContext moves a board into a project, or out of its
	// project when projectID is nil.
	SetBoardProjectContext(ctx context.Context, actor Actor, boardID int64, projectID *int64) (Board, error)
	ProjectAnalyticsContext(ctx context.Context, actor Actor, projectID int64) (ProjectAnalytics, error)
}

func normalizeProjectDraft(draft ProjectDraft, complete bool) (ProjectDraft, error) {
	if complete && draft.Name == nil {
		return ProjectDraft{}, fmt.Errorf("name is required: %w", ErrInvalidProject)
	}
	if draft.Name == nil && draft.Description == nil {
		return ProjectDraft{}, fmt.Errorf("nothing to change: %w", ErrInvalidProject)
	}
	var normalized ProjectDraft
	if draft.Name != nil {
		name := strings.TrimSpace(*draft.Name)
		if name == "" || utf8.RuneCountInString(name) > MaxProjectNameLength {
			return ProjectDraft{}, fmt.Errorf("name must contain 1 to %d characters: %w", MaxProjectNameLength, ErrInvalidProject)
		}
		normalized.Name = &name
	}
	if draft.Description != nil {
		description := strings.TrimSpace(*draft.Description)
		if utf8.RuneCountInString(description) > MaxProjectDescriptionLength {
			return ProjectDraft{}, fmt.Errorf("description must be at most %d characters: %w", MaxProjectDescriptionLength, ErrInvalidProject)
		}
		normalized.Description = &description
	}
	if complete && normalized.Description == nil {
		empty := ""
		normalized.Description = &empty
	}
	return normalized, nil
}

func (s *Service) projectStorage(ctx context.Context, operation string, actor Actor) (ProjectStorage, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if actor.ID == uuid.Nil {
		return nil, fmt.Errorf("%s: invalid actor", operation)
	}
	storage, ok := s.storage.(ProjectStorage)
	if !ok {
		return nil, fmt.Errorf("%s: storage does not support projects", operation)
	}
	return storage, nil
}

func (s *Service) ListProjects(ctx context.Context, actor Actor) ([]Project, error) {
	storage, err := s.projectStorage(ctx, "list projects", actor)
	if err != nil {
		return nil, err
	}
	projects, err := storage.ListProjectsContext(ctx, actor)
	if err != nil {
		return nil, fmt.Errorf("list projects: %w", err)
	}
	return projects, nil
}

func (s *Service) GetProject(ctx context.Context, actor Actor, projectID int64) (Project, []Board, error) {
	storage, err := s.projectStorage(ctx, "get project", actor)
	if err != nil {
		return Project{}, nil, err
	}
	if projectID <= 0 {
		return Project{}, nil, fmt.Errorf("get project: %w", ErrProjectNotFound)
	}
	project, boards, err := storage.GetProjectContext(ctx, actor, projectID)
	if err != nil {
		return Project{}, nil, fmt.Errorf("get project %d: %w", projectID, err)
	}
	return project, boards, nil
}

func (s *Service) CreateProject(ctx context.Context, actor Actor, draft ProjectDraft) (Project, error) {
	storage, err := s.projectStorage(ctx, "create project", actor)
	if err != nil {
		return Project{}, err
	}
	if draft, err = normalizeProjectDraft(draft, true); err != nil {
		return Project{}, fmt.Errorf("create project: %w", err)
	}
	project, err := storage.CreateProjectContext(ctx, actor, draft)
	if err != nil {
		return Project{}, fmt.Errorf("create project: %w", err)
	}
	return project, nil
}

func (s *Service) UpdateProject(ctx context.Context, actor Actor, projectID int64, draft ProjectDraft) (Project, error) {
	storage, err := s.projectStorage(ctx, "update project", actor)
	if err != nil {
		return Project{}, err
	}
	if projectID <= 0 {
		return Project{}, fmt.Errorf("update project: %w", ErrProjectNotFound)
	}
	if draft, err = normalizeProjectDraft(draft, false); err != nil {
		return Project{}, fmt.Errorf("update project: %w", err)
	}
	project, err := storage.UpdateProjectContext(ctx, actor, projectID, draft)
	if err != nil {
		return Project{}, fmt.Errorf("update project %d: %w", projectID, err)
	}
	return project, nil
}

func (s *Service) DeleteProject(ctx context.Context, actor Actor, projectID int64) error {
	storage, err := s.projectStorage(ctx, "delete project", actor)
	if err != nil {
		return err
	}
	if projectID <= 0 {
		return fmt.Errorf("delete project: %w", ErrProjectNotFound)
	}
	if err := storage.DeleteProjectContext(ctx, actor, projectID); err != nil {
		return fmt.Errorf("delete project %d: %w", projectID, err)
	}
	return nil
}

func (s *Service) SetBoardProject(ctx context.Context, actor Actor, boardID int64, projectID *int64) (Board, error) {
	storage, err := s.projectStorage(ctx, "set board project", actor)
	if err != nil {
		return Board{}, err
	}
	if boardID <= 0 {
		return Board{}, fmt.Errorf("set board project: %w", ErrBoardNotFound)
	}
	if projectID != nil && *projectID <= 0 {
		return Board{}, fmt.Errorf("set board project: %w", ErrProjectNotFound)
	}
	board, err := storage.SetBoardProjectContext(ctx, actor, boardID, projectID)
	if err != nil {
		return Board{}, fmt.Errorf("set project of board %d: %w", boardID, err)
	}
	return board, nil
}

func (s *Service) ProjectAnalytics(ctx context.Context, actor Actor, projectID int64) (ProjectAnalytics, error) {
	storage, err := s.projectStorage(ctx, "project analytics", actor)
	if err != nil {
		return ProjectAnalytics{}, err
	}
	if projectID <= 0 {
		return ProjectAnalytics{}, fmt.Errorf("project analytics: %w", ErrProjectNotFound)
	}
	analytics, err := storage.ProjectAnalyticsContext(ctx, actor, projectID)
	if err != nil {
		return ProjectAnalytics{}, fmt.Errorf("analytics of project %d: %w", projectID, err)
	}
	return analytics, nil
}
