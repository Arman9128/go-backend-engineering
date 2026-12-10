package storage

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Arman9128/go-backend-engineering/internal/task"
	"github.com/google/uuid"
)

// assigneeBoard is a board with an owner, an editor and a viewer.
type assigneeBoard struct {
	*storageFixture
	board                 task.Board
	owner, editor, viewer uuid.UUID
	stranger              uuid.UUID
}

func newAssigneeBoard(t *testing.T) *assigneeBoard {
	t.Helper()

	f := newStorageFixture(t)
	b := &assigneeBoard{
		storageFixture: f,
		owner:          f.createUser("assign-owner"),
		editor:         f.createUser("assign-editor"),
		viewer:         f.createUser("assign-viewer"),
		stranger:       f.createUser("assign-stranger"),
	}
	b.board = f.createBoard(b.owner, "Assignments")
	for id, role := range map[uuid.UUID]string{b.editor: task.BoardRoleEditor, b.viewer: task.BoardRoleViewer} {
		var email string
		if err := f.db.QueryRowContext(f.ctx, `SELECT email FROM users WHERE id = $1`, id).Scan(&email); err != nil {
			t.Fatalf("read email: %v", err)
		}
		if _, err := f.storage.AddBoardMemberContext(f.ctx, task.Actor{ID: b.owner}, b.board.ID, email, role); err != nil {
			t.Fatalf("add %s: %v", role, err)
		}
	}
	return b
}

func (b *assigneeBoard) create(name string, assignee *uuid.UUID) (*task.Task, error) {
	created := &task.Task{UserID: &b.owner, BoardID: b.board.ID, Name: name}
	if assignee != nil {
		created.Assignee = &task.Assignee{ID: *assignee}
	}
	return created, b.storage.SaveForUserContext(b.ctx, created)
}

func (b *assigneeBoard) assigneeOf(taskID int64) *task.Assignee {
	b.t.Helper()
	found, err := b.storage.GetByIDContext(b.ctx, taskID)
	if err != nil {
		b.t.Fatalf("get task %d: %v", taskID, err)
	}
	return found.Assignee
}

func TestPostgresStorageAssignOnCreate(t *testing.T) {
	b := newAssigneeBoard(t)

	created, err := b.create("assigned", &b.editor)
	if err != nil {
		t.Fatalf("create assigned task: %v", err)
	}
	if created.Assignee == nil || created.Assignee.ID != b.editor || created.Assignee.Name != "assign-editor" {
		t.Errorf("created assignee = %+v, want the editor", created.Assignee)
	}
	if got := b.assigneeOf(created.ID); got == nil || got.ID != b.editor || got.Email == "" {
		t.Errorf("stored assignee = %+v", got)
	}
	payload := b.eventPayload(created.ID, "task.created")
	if payload["assignee_id"] != b.editor.String() {
		t.Errorf("task.created assignee_id = %v", payload["assignee_id"])
	}

	unassigned, err := b.create("unassigned", nil)
	if err != nil || unassigned.Assignee != nil || b.assigneeOf(unassigned.ID) != nil {
		t.Errorf("unassigned task = %+v, %v", unassigned, err)
	}

	for name, id := range map[string]uuid.UUID{"viewer": b.viewer, "stranger": b.stranger} {
		if _, err := b.create("bad "+name, &id); !errors.Is(err, task.ErrInvalidAssignee) {
			t.Errorf("assigning a %s error = %v, want ErrInvalidAssignee", name, err)
		}
	}
}

func TestPostgresStorageUpdateAssignee(t *testing.T) {
	b := newAssigneeBoard(t)
	created, err := b.create("task", nil)
	if err != nil {
		t.Fatalf("create task: %v", err)
	}
	update := func(edit task.TaskEdit) error {
		edit.Name = "task"
		return b.storage.UpdateForUserContext(b.ctx, b.editor, created.ID, edit)
	}

	if err := update(task.TaskEdit{SetAssignee: true, AssigneeID: &b.owner}); err != nil {
		t.Fatalf("assign owner: %v", err)
	}
	// Without SetAssignee the assignee is kept.
	if err := update(task.TaskEdit{Priority: task.PriorityHigh}); err != nil {
		t.Fatalf("edit priority: %v", err)
	}
	if got := b.assigneeOf(created.ID); got == nil || got.ID != b.owner {
		t.Fatalf("assignee after unrelated edit = %+v, want the owner", got)
	}
	payload := b.eventPayload(created.ID, "task.updated")
	assignee, _ := payload["assignee"].(map[string]any)
	if payload["assignee_id"] != b.owner.String() || assignee["name"] != "assign-owner" {
		t.Errorf("task.updated payload = %v", payload)
	}

	if err := update(task.TaskEdit{SetAssignee: true, AssigneeID: &b.viewer}); !errors.Is(err, task.ErrInvalidAssignee) {
		t.Errorf("assigning a viewer error = %v, want ErrInvalidAssignee", err)
	}
	if err := update(task.TaskEdit{SetAssignee: true}); err != nil {
		t.Fatalf("unassign: %v", err)
	}
	if got := b.assigneeOf(created.ID); got != nil {
		t.Errorf("assignee after unassign = %+v, want nil", got)
	}

	activities, _, err := b.storage.ListActivityForAdminContext(b.ctx, created.ID, 20, 0)
	if err != nil || len(activities) == 0 {
		t.Fatalf("list activity: %v", err)
	}
	change, _ := activities[0].Details["assignee"].(map[string]any)
	if change["old"] != "assign-owner" || change["new"] != "" {
		t.Errorf("unassign activity = %v", activities[0].Details)
	}
}

func TestPostgresStorageMemberChangesUnassignTasks(t *testing.T) {
	b := newAssigneeBoard(t)
	owner := task.Actor{ID: b.owner}

	editorTask, err := b.create("editor task", &b.editor)
	if err != nil {
		t.Fatalf("create editor task: %v", err)
	}
	ownerTask, err := b.create("owner task", &b.owner)
	if err != nil {
		t.Fatalf("create owner task: %v", err)
	}

	// Becoming a viewer unassigns the member, with an event and activity.
	if _, err := b.storage.UpdateBoardMemberRoleContext(b.ctx, owner, b.board.ID, b.editor, task.BoardRoleViewer); err != nil {
		t.Fatalf("make editor a viewer: %v", err)
	}
	if got := b.assigneeOf(editorTask.ID); got != nil {
		t.Errorf("viewer still assigned: %+v", got)
	}
	if payload := b.eventPayload(editorTask.ID, "task.updated"); payload["assignee"] != nil {
		t.Errorf("unassign event = %v", payload)
	}
	activities, _, err := b.storage.ListActivityForAdminContext(b.ctx, editorTask.ID, 20, 0)
	if err != nil || len(activities) == 0 || activities[0].Details["reason"] != unassignReasonBecameViewer {
		t.Errorf("unassign activity = %+v, %v", activities, err)
	}
	if got := b.assigneeOf(ownerTask.ID); got == nil || got.ID != b.owner {
		t.Errorf("other assignee changed: %+v", got)
	}

	// Removing a member unassigns their tasks too.
	if _, err := b.storage.UpdateBoardMemberRoleContext(b.ctx, owner, b.board.ID, b.editor, task.BoardRoleEditor); err != nil {
		t.Fatalf("make viewer an editor again: %v", err)
	}
	reassigned := task.TaskEdit{Name: "editor task", SetAssignee: true, AssigneeID: &b.editor}
	if err := b.storage.UpdateForUserContext(b.ctx, b.owner, editorTask.ID, reassigned); err != nil {
		t.Fatalf("reassign editor: %v", err)
	}
	if err := b.storage.RemoveBoardMemberContext(b.ctx, owner, b.board.ID, b.editor); err != nil {
		t.Fatalf("remove editor: %v", err)
	}
	if got := b.assigneeOf(editorTask.ID); got != nil {
		t.Errorf("removed member still assigned: %+v", got)
	}
	activities, _, err = b.storage.ListActivityForAdminContext(b.ctx, editorTask.ID, 20, 0)
	if err != nil || len(activities) == 0 || activities[0].Details["reason"] != unassignReasonMemberRemoved {
		t.Errorf("removal activity = %+v, %v", activities, err)
	}

	// A failed removal changes nothing: the owner cannot be removed.
	if err := b.storage.RemoveBoardMemberContext(b.ctx, owner, b.board.ID, b.owner); !errors.Is(err, task.ErrForbidden) {
		t.Errorf("removing the owner error = %v, want ErrForbidden", err)
	}
	if got := b.assigneeOf(ownerTask.ID); got == nil || got.ID != b.owner {
		t.Errorf("owner unassigned by a refused removal: %+v", got)
	}
}

// TestTaskAssigneeForeignKey checks the database rule behind the service:
// an assignee must be a member of the task's board.
func TestTaskAssigneeForeignKey(t *testing.T) {
	b := newAssigneeBoard(t)
	created, err := b.create("fk", nil)
	if err != nil {
		t.Fatalf("create task: %v", err)
	}
	_, err = b.db.ExecContext(b.ctx, `UPDATE tasks SET assignee_id = $1 WHERE id = $2`, b.stranger, created.ID)
	if err == nil {
		t.Fatal("assigning a non-member succeeded in the database")
	}
	if want := "tasks_assignee_member_fkey"; !strings.Contains(err.Error(), want) {
		t.Errorf("error = %v, want %s", err, want)
	}
}

func TestPostgresStorageDueDate(t *testing.T) {
	b := newAssigneeBoard(t)
	due := time.Date(2027, time.March, 5, 18, 30, 0, 0, time.FixedZone("x", 3*3600))

	created := &task.Task{UserID: &b.owner, BoardID: b.board.ID, Name: "due", DueDate: task.NormalizeDueDate(&due)}
	if err := b.storage.SaveForUserContext(b.ctx, created); err != nil {
		t.Fatalf("create task with due date: %v", err)
	}
	found, err := b.storage.GetByIDContext(b.ctx, created.ID)
	if err != nil || found.DueDate == nil || found.DueDate.Format(task.DueDateLayout) != "2027-03-05" {
		t.Fatalf("stored due date = %v, %v", found.DueDate, err)
	}
	if payload := b.eventPayload(created.ID, "task.created"); payload["due_date"] != "2027-03-05" {
		t.Errorf("task.created due_date = %v", payload["due_date"])
	}

	update := func(edit task.TaskEdit) {
		t.Helper()
		edit.Name = "due"
		if err := b.storage.UpdateForUserContext(b.ctx, b.owner, created.ID, edit); err != nil {
			t.Fatalf("update: %v", err)
		}
	}
	// An edit without SetDueDate keeps the date.
	update(task.TaskEdit{Priority: task.PriorityLow})
	if found, _ := b.storage.GetByIDContext(b.ctx, created.ID); found.DueDate == nil {
		t.Fatal("due date lost by an unrelated edit")
	}
	later := time.Date(2027, time.April, 1, 0, 0, 0, 0, time.UTC)
	update(task.TaskEdit{SetDueDate: true, DueDate: &later})
	if payload := b.eventPayload(created.ID, "task.updated"); payload["due_date"] != "2027-04-01" {
		t.Errorf("task.updated due_date = %v", payload["due_date"])
	}
	update(task.TaskEdit{SetDueDate: true})
	if found, _ := b.storage.GetByIDContext(b.ctx, created.ID); found.DueDate != nil {
		t.Errorf("due date after clearing = %v", found.DueDate)
	}

	activities, _, err := b.storage.ListActivityForAdminContext(b.ctx, created.ID, 20, 0)
	if err != nil || len(activities) == 0 {
		t.Fatalf("list activity: %v", err)
	}
	change, _ := activities[0].Details["due_date"].(map[string]any)
	if change["old"] != "2027-04-01" || change["new"] != nil {
		t.Errorf("due date activity = %v", activities[0].Details)
	}
}
