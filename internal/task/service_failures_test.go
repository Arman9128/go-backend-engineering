package task

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

var errStorageDown = errors.New("storage down")

// failingStorage implements every board-scoped storage and fails each call.
type failingStorage struct {
	Storage
	calls int
}

func (s *failingStorage) fail() error { s.calls++; return errStorageDown }

func (s *failingStorage) ListBoardMembersContext(context.Context, Actor, int64) ([]BoardMember, error) {
	return nil, s.fail()
}
func (s *failingStorage) AddBoardMemberContext(context.Context, Actor, int64, string, string) (BoardMember, error) {
	return BoardMember{}, s.fail()
}
func (s *failingStorage) UpdateBoardMemberRoleContext(context.Context, Actor, int64, uuid.UUID, string) (BoardMember, error) {
	return BoardMember{}, s.fail()
}
func (s *failingStorage) RemoveBoardMemberContext(context.Context, Actor, int64, uuid.UUID) error {
	return s.fail()
}
func (s *failingStorage) UpsertBoardInvitationContext(context.Context, Actor, int64, string, string, []byte, time.Time) (BoardInvitation, error) {
	return BoardInvitation{}, s.fail()
}
func (s *failingStorage) ListBoardInvitationsContext(context.Context, Actor, int64) ([]BoardInvitation, error) {
	return nil, s.fail()
}
func (s *failingStorage) RenewBoardInvitationContext(context.Context, Actor, int64, int64, []byte, time.Time) (BoardInvitation, error) {
	return BoardInvitation{}, s.fail()
}
func (s *failingStorage) DeleteBoardInvitationContext(context.Context, Actor, int64, int64) error {
	return s.fail()
}
func (s *failingStorage) ListProjectsContext(context.Context, Actor) ([]Project, error) {
	return nil, s.fail()
}
func (s *failingStorage) GetProjectContext(context.Context, Actor, int64) (Project, []Board, error) {
	return Project{}, nil, s.fail()
}
func (s *failingStorage) CreateProjectContext(context.Context, Actor, ProjectDraft) (Project, error) {
	return Project{}, s.fail()
}
func (s *failingStorage) UpdateProjectContext(context.Context, Actor, int64, ProjectDraft) (Project, error) {
	return Project{}, s.fail()
}
func (s *failingStorage) DeleteProjectContext(context.Context, Actor, int64) error {
	return s.fail()
}
func (s *failingStorage) SetBoardProjectContext(context.Context, Actor, int64, *int64) (Board, error) {
	return Board{}, s.fail()
}
func (s *failingStorage) ProjectAnalyticsContext(context.Context, Actor, int64) (ProjectAnalytics, error) {
	return ProjectAnalytics{}, s.fail()
}
func (s *failingStorage) ListBoardLabelsContext(context.Context, Actor, int64) ([]Label, error) {
	return nil, s.fail()
}
func (s *failingStorage) CreateBoardLabelContext(context.Context, Actor, int64, LabelDraft) (Label, error) {
	return Label{}, s.fail()
}
func (s *failingStorage) UpdateBoardLabelContext(context.Context, Actor, int64, int64, LabelDraft) (Label, error) {
	return Label{}, s.fail()
}
func (s *failingStorage) DeleteBoardLabelContext(context.Context, Actor, int64, int64) error {
	return s.fail()
}
func (s *failingStorage) ListBoardStatusesContext(context.Context, Actor, int64) ([]BoardStatus, error) {
	return nil, s.fail()
}
func (s *failingStorage) CreateBoardStatusContext(context.Context, Actor, int64, StatusDraft) (BoardStatus, error) {
	return BoardStatus{}, s.fail()
}
func (s *failingStorage) UpdateBoardStatusContext(context.Context, Actor, int64, int64, StatusDraft) (BoardStatus, error) {
	return BoardStatus{}, s.fail()
}
func (s *failingStorage) ReorderBoardStatusesContext(context.Context, Actor, int64, []int64) ([]BoardStatus, error) {
	return nil, s.fail()
}
func (s *failingStorage) DeleteBoardStatusContext(context.Context, Actor, StatusDeletion) error {
	return s.fail()
}
func (s *failingStorage) ListTaskCommentsContext(context.Context, Actor, int64, int, int) ([]Comment, int, error) {
	return nil, 0, s.fail()
}
func (s *failingStorage) AddTaskCommentContext(context.Context, Actor, int64, string) (Comment, error) {
	return Comment{}, s.fail()
}
func (s *failingStorage) UpdateTaskCommentContext(context.Context, Actor, int64, int64, string) (Comment, error) {
	return Comment{}, s.fail()
}
func (s *failingStorage) DeleteTaskCommentContext(context.Context, Actor, int64, int64) error {
	return s.fail()
}
func (s *failingStorage) ListBoardsPageContext(context.Context, Actor, int, int) ([]Board, int, error) {
	return nil, 0, s.fail()
}
func (s *failingStorage) RenameBoardContext(context.Context, Actor, int64, string) (Board, error) {
	return Board{}, s.fail()
}
func (s *failingStorage) DeleteBoardContext(context.Context, Actor, int64) error {
	return s.fail()
}
func (s *failingStorage) ArchiveTaskContext(context.Context, Actor, int64) (Task, error) {
	return Task{}, s.fail()
}
func (s *failingStorage) RestoreTaskContext(context.Context, Actor, int64) (Task, error) {
	return Task{}, s.fail()
}
func (s *failingStorage) ListArchivedTasksContext(context.Context, Actor, int64, string, int, int) ([]Task, int, error) {
	return nil, 0, s.fail()
}

// validBoardCalls are board-scoped operations with valid arguments: each
// must reach storage exactly once.
func validBoardCalls(actor Actor) map[string]serviceCall {
	member := uuid.New()
	project := int64(4)
	name, color := "Name", "#aa00ff"
	return map[string]serviceCall{
		"list members": func(ctx context.Context, s *Service) error {
			_, err := s.ListBoardMembers(ctx, actor, 1)
			return err
		},
		"add member": func(ctx context.Context, s *Service) error {
			_, err := s.AddBoardMember(ctx, actor, 1, "bob@example.com", BoardRoleEditor)
			return err
		},
		"update member role": func(ctx context.Context, s *Service) error {
			_, err := s.UpdateBoardMemberRole(ctx, actor, 1, member, BoardRoleViewer)
			return err
		},
		"remove member": func(ctx context.Context, s *Service) error {
			return s.RemoveBoardMember(ctx, actor, 1, member)
		},
		"list invitations": func(ctx context.Context, s *Service) error {
			_, err := s.ListBoardInvitations(ctx, actor, 1)
			return err
		},
		"resend invitation": func(ctx context.Context, s *Service) error {
			s.SetInvitationSender(&recordingInvitationSender{}, "http://localhost:3000")
			_, err := s.ResendBoardInvitation(ctx, actor, 1, 7)
			return err
		},
		"revoke invitation": func(ctx context.Context, s *Service) error {
			return s.RevokeBoardInvitation(ctx, actor, 1, 7)
		},
		"list projects": func(ctx context.Context, s *Service) error {
			_, err := s.ListProjects(ctx, actor)
			return err
		},
		"get project": func(ctx context.Context, s *Service) error {
			_, _, err := s.GetProject(ctx, actor, project)
			return err
		},
		"create project": func(ctx context.Context, s *Service) error {
			_, err := s.CreateProject(ctx, actor, ProjectDraft{Name: &name})
			return err
		},
		"update project": func(ctx context.Context, s *Service) error {
			_, err := s.UpdateProject(ctx, actor, project, ProjectDraft{Name: &name})
			return err
		},
		"delete project": func(ctx context.Context, s *Service) error {
			return s.DeleteProject(ctx, actor, project)
		},
		"move board into project": func(ctx context.Context, s *Service) error {
			_, err := s.SetBoardProject(ctx, actor, 1, &project)
			return err
		},
		"move board out of project": func(ctx context.Context, s *Service) error {
			_, err := s.SetBoardProject(ctx, actor, 1, nil)
			return err
		},
		"project analytics": func(ctx context.Context, s *Service) error {
			_, err := s.ProjectAnalytics(ctx, actor, project)
			return err
		},
		"list labels": func(ctx context.Context, s *Service) error {
			_, err := s.ListBoardLabels(ctx, actor, 1)
			return err
		},
		"create label": func(ctx context.Context, s *Service) error {
			_, err := s.CreateBoardLabel(ctx, actor, 1, LabelDraft{Name: &name, Color: &color})
			return err
		},
		"update label": func(ctx context.Context, s *Service) error {
			_, err := s.UpdateBoardLabel(ctx, actor, 1, 2, LabelDraft{Color: &color})
			return err
		},
		"delete label": func(ctx context.Context, s *Service) error {
			return s.DeleteBoardLabel(ctx, actor, 1, 2)
		},
		"list statuses": func(ctx context.Context, s *Service) error {
			_, err := s.ListBoardStatuses(ctx, actor, 1)
			return err
		},
		"create status": func(ctx context.Context, s *Service) error {
			_, err := s.CreateBoardStatus(ctx, actor, 1, StatusDraft{Name: &name, Color: &color})
			return err
		},
		"update status": func(ctx context.Context, s *Service) error {
			_, err := s.UpdateBoardStatus(ctx, actor, 1, 2, StatusDraft{Name: &name})
			return err
		},
		"reorder statuses": func(ctx context.Context, s *Service) error {
			_, err := s.ReorderBoardStatuses(ctx, actor, 1, []int64{3, 2})
			return err
		},
		"delete status": func(ctx context.Context, s *Service) error {
			return s.DeleteBoardStatus(ctx, actor, StatusDeletion{BoardID: 1, StatusID: 2, TargetStatusID: 3})
		},
		"list comments": func(ctx context.Context, s *Service) error {
			_, _, err := s.ListTaskComments(ctx, actor, 5, 10, 0)
			return err
		},
		"add comment": func(ctx context.Context, s *Service) error {
			_, err := s.AddTaskComment(ctx, actor, 5, "<p>Looks good</p>")
			return err
		},
		"update comment": func(ctx context.Context, s *Service) error {
			_, err := s.UpdateTaskComment(ctx, actor, 5, 6, "<p>Edited</p>")
			return err
		},
		"delete comment": func(ctx context.Context, s *Service) error {
			return s.DeleteTaskComment(ctx, actor, 5, 6)
		},
		"list boards": func(ctx context.Context, s *Service) error {
			_, _, err := s.ListBoardsPage(ctx, actor, 10, 0)
			return err
		},
		"rename board": func(ctx context.Context, s *Service) error {
			_, err := s.RenameBoard(ctx, actor, 1, "Renamed")
			return err
		},
		"delete board": func(ctx context.Context, s *Service) error {
			return s.DeleteBoard(ctx, actor, 1)
		},
		"archive task": func(ctx context.Context, s *Service) error {
			_, err := s.ArchiveTask(ctx, actor, 5)
			return err
		},
		"restore task": func(ctx context.Context, s *Service) error {
			_, err := s.RestoreTask(ctx, actor, 5)
			return err
		},
		"list archived tasks": func(ctx context.Context, s *Service) error {
			_, _, err := s.ListArchivedTasks(ctx, actor, 1, "report", 20, 0)
			return err
		},
	}
}

func TestBoardOperationsWrapStorageErrors(t *testing.T) {
	for name, call := range validBoardCalls(Actor{ID: uuid.New()}) {
		t.Run(name, func(t *testing.T) {
			storage := &failingStorage{}
			err := call(context.Background(), NewService("Test API", storage))
			if !errors.Is(err, errStorageDown) {
				t.Errorf("error = %v, want the wrapped storage error", err)
			}
			if storage.calls != 1 {
				t.Errorf("storage calls = %d, want 1", storage.calls)
			}
		})
	}
}

func TestBoardOperationsCheckRequestFirst(t *testing.T) {
	canceled, cancel := context.WithCancel(context.Background())
	cancel()

	for name, call := range validBoardCalls(Actor{ID: uuid.New()}) {
		t.Run(name+"/canceled", func(t *testing.T) {
			storage := &failingStorage{}
			if err := call(canceled, NewService("Test API", storage)); !errors.Is(err, context.Canceled) {
				t.Errorf("error = %v, want context.Canceled", err)
			}
			if storage.calls != 0 {
				t.Errorf("storage calls = %d, want none", storage.calls)
			}
		})
		t.Run(name+"/unsupported storage", func(t *testing.T) {
			if err := call(context.Background(), NewService("Test API", &mockStorage{})); err == nil || errors.Is(err, errStorageDown) {
				t.Errorf("error = %v, want a missing-support error", err)
			}
		})
	}

	// Without an actor nothing reaches storage.
	for name, call := range validBoardCalls(Actor{}) {
		t.Run(name+"/no actor", func(t *testing.T) {
			storage := &failingStorage{}
			if err := call(context.Background(), NewService("Test API", storage)); err == nil {
				t.Error("call without an actor succeeded")
			}
			if storage.calls != 0 {
				t.Errorf("storage calls = %d, want none", storage.calls)
			}
		})
	}
}

func TestBoardOperationsRejectInvalidIDs(t *testing.T) {
	actor := Actor{ID: uuid.New()}
	tests := map[string]serviceCall{
		"update role of nobody": func(ctx context.Context, s *Service) error {
			_, err := s.UpdateBoardMemberRole(ctx, actor, 1, uuid.Nil, BoardRoleViewer)
			return err
		},
		"make someone owner": func(ctx context.Context, s *Service) error {
			_, err := s.UpdateBoardMemberRole(ctx, actor, 1, uuid.New(), BoardRoleOwner)
			return err
		},
		"remove nobody": func(ctx context.Context, s *Service) error {
			return s.RemoveBoardMember(ctx, actor, 1, uuid.Nil)
		},
		"revoke invitation zero": func(ctx context.Context, s *Service) error {
			return s.RevokeBoardInvitation(ctx, actor, 1, 0)
		},
		"get project zero": func(ctx context.Context, s *Service) error {
			_, _, err := s.GetProject(ctx, actor, 0)
			return err
		},
		"update project zero": func(ctx context.Context, s *Service) error {
			name := "Name"
			_, err := s.UpdateProject(ctx, actor, 0, ProjectDraft{Name: &name})
			return err
		},
		"delete project zero": func(ctx context.Context, s *Service) error {
			return s.DeleteProject(ctx, actor, 0)
		},
		"move board into project zero": func(ctx context.Context, s *Service) error {
			zero := int64(0)
			_, err := s.SetBoardProject(ctx, actor, 1, &zero)
			return err
		},
		"move board zero": func(ctx context.Context, s *Service) error {
			_, err := s.SetBoardProject(ctx, actor, 0, nil)
			return err
		},
		"analytics of project zero": func(ctx context.Context, s *Service) error {
			_, err := s.ProjectAnalytics(ctx, actor, 0)
			return err
		},
		"delete label zero": func(ctx context.Context, s *Service) error {
			return s.DeleteBoardLabel(ctx, actor, 1, 0)
		},
		"delete status zero": func(ctx context.Context, s *Service) error {
			return s.DeleteBoardStatus(ctx, actor, StatusDeletion{BoardID: 1, StatusID: 0})
		},
		"delete comment zero": func(ctx context.Context, s *Service) error {
			return s.DeleteTaskComment(ctx, actor, 5, 0)
		},
		"comments over the limit": func(ctx context.Context, s *Service) error {
			_, _, err := s.ListTaskComments(ctx, actor, 5, MaxTaskListLimit+1, 0)
			return err
		},
		"boards with negative offset": func(ctx context.Context, s *Service) error {
			_, _, err := s.ListBoardsPage(ctx, actor, 10, -1)
			return err
		},
		"archive task zero": func(ctx context.Context, s *Service) error {
			_, err := s.ArchiveTask(ctx, actor, 0)
			return err
		},
		"restore task zero": func(ctx context.Context, s *Service) error {
			_, err := s.RestoreTask(ctx, actor, -1)
			return err
		},
		"archive of board zero": func(ctx context.Context, s *Service) error {
			_, _, err := s.ListArchivedTasks(ctx, actor, 0, "", 20, 0)
			return err
		},
		"archive over the limit": func(ctx context.Context, s *Service) error {
			_, _, err := s.ListArchivedTasks(ctx, actor, 1, "", MaxTaskListLimit+1, 0)
			return err
		},
	}
	for name, call := range tests {
		t.Run(name, func(t *testing.T) {
			storage := &failingStorage{}
			if err := call(context.Background(), NewService("Test API", storage)); err == nil || errors.Is(err, errStorageDown) {
				t.Errorf("error = %v, want a validation error", err)
			}
			if storage.calls != 0 {
				t.Errorf("storage calls = %d, want none", storage.calls)
			}
		})
	}
}
