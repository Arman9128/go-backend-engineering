package storage

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Arman9128/go-backend-engineering/internal/task"
)

func (b *assigneeBoard) project(name string) task.Project {
	b.t.Helper()
	project, err := b.storage.CreateProjectContext(b.ctx, task.Actor{ID: b.owner},
		task.ProjectDraft{Name: ptr(name), Description: ptr("")})
	if err != nil {
		b.t.Fatalf("create project %q: %v", name, err)
	}
	return project
}

func TestPostgresStorageProjects(t *testing.T) {
	b := newAssigneeBoard(t)
	owner := task.Actor{ID: b.owner}
	admin := task.Actor{ID: b.createUser("project-admin"), Admin: true}

	project := b.project("Platform")
	if project.OwnerID != b.owner || project.BoardCount != 0 {
		t.Fatalf("created project = %+v", project)
	}
	if _, err := b.storage.CreateProjectContext(b.ctx, owner, task.ProjectDraft{Name: ptr("platform"), Description: ptr("")}); !errors.Is(err, task.ErrProjectExists) {
		t.Fatalf("duplicate name error = %v, want ErrProjectExists", err)
	}

	// Before it has boards, only the owner and admins see the project.
	if _, _, err := b.storage.GetProjectContext(b.ctx, task.Actor{ID: b.editor}, project.ID); !errors.Is(err, task.ErrProjectNotFound) {
		t.Fatalf("editor get before boards error = %v, want ErrProjectNotFound", err)
	}

	// Only the board's owner moves it, into a project of the board's owner.
	if _, err := b.storage.SetBoardProjectContext(b.ctx, task.Actor{ID: b.editor}, b.board.ID, &project.ID); !errors.Is(err, task.ErrForbidden) {
		t.Fatalf("editor move error = %v, want ErrForbidden", err)
	}
	moved, err := b.storage.SetBoardProjectContext(b.ctx, owner, b.board.ID, &project.ID)
	if err != nil || moved.Project == nil || moved.Project.Name != "Platform" {
		t.Fatalf("owner move = %+v, %v", moved, err)
	}
	editorBoard := b.createBoard(b.editor, "Editor's board")
	if _, err := b.storage.SetBoardProjectContext(b.ctx, admin, editorBoard.ID, &project.ID); !errors.Is(err, task.ErrInvalidProject) {
		t.Fatalf("foreign board move error = %v, want ErrInvalidProject", err)
	}

	// Members of the project's boards now see it, with what they can see.
	if _, err := b.create("Visible", nil); err != nil {
		t.Fatalf("create task: %v", err)
	}
	privateBoard := b.createBoard(b.owner, "Private")
	if _, err := b.storage.SetBoardProjectContext(b.ctx, owner, privateBoard.ID, &project.ID); err != nil {
		t.Fatalf("move private board: %v", err)
	}
	got, boards, err := b.storage.GetProjectContext(b.ctx, task.Actor{ID: b.viewer}, project.ID)
	if err != nil || got.BoardCount != 1 || got.TaskCount != 1 || len(boards) != 1 || boards[0].Role != task.BoardRoleViewer {
		t.Fatalf("viewer get = %+v, %+v, %v", got, boards, err)
	}
	_, boards, err = b.storage.GetProjectContext(b.ctx, admin, project.ID)
	if err != nil || len(boards) != 2 {
		t.Fatalf("admin get = %d boards, %v; want 2", len(boards), err)
	}
	projects, err := b.storage.ListProjectsContext(b.ctx, task.Actor{ID: b.stranger})
	if err != nil || len(projects) != 0 {
		t.Fatalf("stranger list = %+v, %v", projects, err)
	}
	list, err := b.storage.ListBoardsForUserContext(b.ctx, b.viewer)
	if err != nil || len(list) == 0 || list[0].Project == nil || list[0].Project.ID != project.ID {
		t.Fatalf("viewer boards = %+v, %v; want the project on the board", list, err)
	}

	// Only the owner or an admin changes the project.
	if _, err := b.storage.UpdateProjectContext(b.ctx, task.Actor{ID: b.viewer}, project.ID, task.ProjectDraft{Name: ptr("X")}); !errors.Is(err, task.ErrForbidden) {
		t.Fatalf("viewer update error = %v, want ErrForbidden", err)
	}
	if err := b.storage.DeleteProjectContext(b.ctx, task.Actor{ID: b.stranger}, project.ID); !errors.Is(err, task.ErrProjectNotFound) {
		t.Fatalf("stranger delete error = %v, want ErrProjectNotFound", err)
	}
	updated, err := b.storage.UpdateProjectContext(b.ctx, admin, project.ID, task.ProjectDraft{Description: ptr("All services")})
	if err != nil || updated.Name != "Platform" || updated.Description != "All services" {
		t.Fatalf("admin update = %+v, %v", updated, err)
	}

	// Taking a board out, and deleting the project, keep the boards.
	out, err := b.storage.SetBoardProjectContext(b.ctx, owner, privateBoard.ID, nil)
	if err != nil || out.Project != nil {
		t.Fatalf("move out = %+v, %v", out, err)
	}
	if err := b.storage.DeleteProjectContext(b.ctx, owner, project.ID); err != nil {
		t.Fatalf("delete project: %v", err)
	}
	var projectID *int64
	if err := b.db.QueryRowContext(b.ctx, `SELECT project_id FROM boards WHERE id = $1`, b.board.ID).Scan(&projectID); err != nil || projectID != nil {
		t.Fatalf("board project after deletion = %v, %v; want the board kept without a project", projectID, err)
	}
}

func TestPostgresStorageProjectAnalytics(t *testing.T) {
	b := newAssigneeBoard(t)
	owner := task.Actor{ID: b.owner}
	project := b.project("Analytics")
	if _, err := b.storage.SetBoardProjectContext(b.ctx, owner, b.board.ID, &project.ID); err != nil {
		t.Fatalf("move board: %v", err)
	}
	statuses := b.statuses(b.board.ID)
	last := statuses[len(statuses)-1]
	if !last.IsFinal {
		t.Fatalf("last template status %q is not final", last.Name)
	}

	yesterday := time.Now().UTC().AddDate(0, 0, -2)
	soon := time.Now().UTC().AddDate(0, 0, 3)
	newTask := func(name, priority string, assignee *uuid.UUID, due *time.Time) *task.Task {
		t.Helper()
		created := &task.Task{UserID: &b.owner, BoardID: b.board.ID, Name: name, Priority: priority, DueDate: due}
		if assignee != nil {
			created.Assignee = &task.Assignee{ID: *assignee}
		}
		if err := b.storage.SaveForUserContext(b.ctx, created); err != nil {
			t.Fatalf("create %q: %v", name, err)
		}
		return created
	}
	newTask("overdue", task.PriorityHigh, &b.editor, &yesterday)
	newTask("soon", task.PriorityHigh, &b.editor, &soon)
	newTask("unassigned", task.PriorityLow, nil, nil)
	done := newTask("done overdue", task.PriorityHighest, &b.owner, &yesterday)
	if _, err := b.db.ExecContext(b.ctx, `UPDATE tasks SET status_id = $1 WHERE id = $2`, last.ID, done.ID); err != nil {
		t.Fatalf("finish task: %v", err)
	}

	analytics, err := b.storage.ProjectAnalyticsContext(b.ctx, task.Actor{ID: b.viewer}, project.ID)
	if err != nil {
		t.Fatalf("analytics: %v", err)
	}
	if analytics.TaskCount != 4 || analytics.DoneCount != 1 || analytics.OverdueCount != 1 ||
		analytics.DueSoonCount != 1 || analytics.UnassignedCount != 1 {
		t.Errorf("totals = %+v", analytics)
	}
	if analytics.ByPriority[task.PriorityHigh] != 2 || analytics.ByPriority[task.PriorityLow] != 1 ||
		analytics.ByPriority[task.PriorityHighest] != 0 {
		t.Errorf("open by priority = %v", analytics.ByPriority)
	}
	if len(analytics.ByBoard) != 1 || analytics.ByBoard[0].TaskCount != 4 || analytics.ByBoard[0].DoneCount != 1 {
		t.Errorf("by board = %+v", analytics.ByBoard)
	}
	if len(analytics.ByAssignee) != 1 || analytics.ByAssignee[0].Assignee.ID != b.editor || analytics.ByAssignee[0].OpenCount != 2 {
		t.Errorf("by assignee = %+v", analytics.ByAssignee)
	}
	if len(analytics.CreatedByWeek) != 8 || analytics.CreatedByWeek[7].Count != 4 ||
		analytics.CreatedByWeek[7].WeekStart.Weekday() != time.Monday {
		t.Errorf("created by week = %+v", analytics.CreatedByWeek)
	}

	// Done is decided by the final flag, not by column order: a column
	// added after the final one changes nothing, and moving the flag moves
	// the done count with it.
	if _, err := b.storage.CreateBoardStatusContext(b.ctx, owner, b.board.ID, task.StatusDraft{
		Name: strPtr("Archive"), Color: strPtr("#777777"),
	}); err != nil {
		t.Fatalf("add column after the final one: %v", err)
	}
	if analytics, err := b.storage.ProjectAnalyticsContext(b.ctx, owner, project.ID); err != nil || analytics.DoneCount != 1 || analytics.OverdueCount != 1 {
		t.Errorf("after adding a column: analytics = %+v, err = %v; want 1 done, 1 overdue", analytics, err)
	}
	first := statuses[0]
	if _, err := b.storage.UpdateBoardStatusContext(b.ctx, owner, b.board.ID, first.ID, task.StatusDraft{IsFinal: boolPtr(true)}); err != nil {
		t.Fatalf("make the first column final: %v", err)
	}
	if analytics, err := b.storage.ProjectAnalyticsContext(b.ctx, owner, project.ID); err != nil || analytics.DoneCount != 3 || analytics.OverdueCount != 1 {
		// The three open tasks are now done; the formerly done one is open
		// again and overdue.
		t.Errorf("after moving the final flag: analytics = %+v, err = %v; want 3 done, 1 overdue", analytics, err)
	}

	if _, err := b.storage.ProjectAnalyticsContext(b.ctx, task.Actor{ID: b.stranger}, project.ID); !errors.Is(err, task.ErrProjectNotFound) {
		t.Errorf("stranger analytics error = %v, want ErrProjectNotFound", err)
	}
}
