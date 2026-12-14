package storage

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/Arman9128/go-backend-engineering/internal/task"
)

// activeColumn returns the active tasks of a status in display order and
// fails unless their positions are 0..n-1.
func (b *assigneeBoard) activeColumn(statusID int64) []int64 {
	b.t.Helper()
	rows, err := b.db.QueryContext(b.ctx, `
		SELECT id, position FROM tasks
		WHERE status_id = $1 AND archived_at IS NULL
		ORDER BY position, id
	`, statusID)
	if err != nil {
		b.t.Fatalf("query column %d: %v", statusID, err)
	}
	defer rows.Close()
	ids := []int64{}
	for rows.Next() {
		var id, position int64
		if err := rows.Scan(&id, &position); err != nil {
			b.t.Fatalf("scan column %d: %v", statusID, err)
		}
		if position != int64(len(ids)) {
			b.t.Errorf("column %d: task %d position = %d, want %d", statusID, id, position, len(ids))
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		b.t.Fatalf("iterate column %d: %v", statusID, err)
	}
	return ids
}

// newTask creates a task of the owner in a status (0: the initial one).
func (b *assigneeBoard) newTask(name string, statusID int64) *task.Task {
	b.t.Helper()
	created := &task.Task{UserID: &b.owner, BoardID: b.board.ID, Name: name, Status: task.StatusRef{ID: statusID}}
	if err := b.storage.SaveForUserContext(b.ctx, created); err != nil {
		b.t.Fatalf("create task %q: %v", name, err)
	}
	return created
}

func (b *assigneeBoard) archive(actor uuid.UUID, taskID int64) task.Task {
	b.t.Helper()
	archived, err := b.storage.ArchiveTaskContext(b.ctx, task.Actor{ID: actor}, taskID)
	if err != nil {
		b.t.Fatalf("archive task %d: %v", taskID, err)
	}
	return archived
}

// lastEvent returns the payload of a task's latest outbox event of a type.
func (b *assigneeBoard) lastEvent(taskID int64, eventType string) map[string]any {
	b.t.Helper()
	var raw []byte
	if err := b.db.QueryRowContext(b.ctx, `
		SELECT payload FROM outbox_events
		WHERE aggregate_type = 'task' AND aggregate_id = $1 AND event_type = $2
		ORDER BY id DESC LIMIT 1
	`, taskID, eventType).Scan(&raw); err != nil {
		b.t.Fatalf("read %s event of task %d: %v", eventType, taskID, err)
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		b.t.Fatalf("decode %s event: %v", eventType, err)
	}
	return payload
}

func (b *assigneeBoard) countRecords(taskID int64, eventType, action string) (events, activities int) {
	b.t.Helper()
	if err := b.db.QueryRowContext(b.ctx, `
		SELECT COUNT(*) FROM outbox_events WHERE aggregate_type = 'task' AND aggregate_id = $1 AND event_type = $2
	`, taskID, eventType).Scan(&events); err != nil {
		b.t.Fatalf("count %s events: %v", eventType, err)
	}
	if err := b.db.QueryRowContext(b.ctx, `
		SELECT COUNT(*) FROM task_activity WHERE task_id = $1 AND action = $2
	`, taskID, action).Scan(&activities); err != nil {
		b.t.Fatalf("count %s activity: %v", action, err)
	}
	return events, activities
}

// lastActivity returns a task's newest activity entry.
func (b *assigneeBoard) lastActivity(taskID int64) task.Activity {
	b.t.Helper()
	items, _, err := b.storage.ListActivityForAdminContext(b.ctx, taskID, 1, 0)
	if err != nil || len(items) != 1 {
		b.t.Fatalf("latest activity of task %d: %v (%d)", taskID, err, len(items))
	}
	return items[0]
}

func TestPostgresStorageArchiveAndRestore(t *testing.T) {
	b := newAssigneeBoard(t)
	editor := task.Actor{ID: b.editor}
	pending := b.statuses(b.board.ID)[0]
	if !pending.IsInitial {
		t.Fatalf("first template status %q is not initial", pending.Name)
	}
	first, second, third := b.newTask("first", 0), b.newTask("second", 0), b.newTask("third", 0)

	archived := b.archive(b.editor, second.ID)
	if archived.ID != second.ID || archived.ArchivedAt == nil || archived.Status.ID != pending.ID {
		t.Fatalf("archived task = %+v", archived)
	}
	if archived.ArchivedBy == nil || archived.ArchivedBy.ID != b.editor || archived.ArchivedBy.Name != "assign-editor" {
		t.Errorf("archived_by = %+v, want the editor", archived.ArchivedBy)
	}
	// The gap is closed.
	assertIDs(t, "pending column", b.activeColumn(pending.ID), []int64{first.ID, third.ID})

	event := b.lastEvent(second.ID, taskArchivedEvent)
	if event["id"] != float64(second.ID) || event["board_id"] != float64(b.board.ID) ||
		event["status_id"] != float64(pending.ID) || event["archived_by"] != b.editor.String() ||
		event["user_id"] != b.owner.String() || event["archived_at"] == nil {
		t.Errorf("task.archived payload = %v", event)
	}
	activity := b.lastActivity(second.ID)
	if activity.Action != task.ActivityArchived || activity.ActorID == nil || *activity.ActorID != b.editor ||
		activity.Details["status"] != pending.Name || activity.Details["status_id"] != float64(pending.ID) ||
		activity.Details["position"] != float64(1) {
		t.Errorf("archived activity = %+v", activity)
	}

	// A move built from the column as it was before the archive conflicts;
	// the current order works.
	stale := task.TaskMove{BoardID: b.board.ID, TaskID: third.ID, StatusID: pending.ID, TaskIDs: []int64{third.ID, first.ID, second.ID}}
	if err := b.storage.MoveTaskForUserContext(b.ctx, b.editor, stale); !errors.Is(err, task.ErrOrderConflict) {
		t.Fatalf("stale move error = %v, want ErrOrderConflict", err)
	}
	fresh := task.TaskMove{BoardID: b.board.ID, TaskID: third.ID, StatusID: pending.ID, TaskIDs: []int64{third.ID, first.ID}}
	if err := b.storage.MoveTaskForUserContext(b.ctx, b.editor, fresh); err != nil {
		t.Fatalf("fresh move: %v", err)
	}
	assertIDs(t, "pending column", b.activeColumn(pending.ID), []int64{third.ID, first.ID})

	// A new task goes after the active tasks only.
	fourth := b.newTask("fourth", 0)
	if fourth.Position != 2 {
		t.Errorf("new task position = %d, want 2", fourth.Position)
	}

	// The archived task stays readable, but not on the board.
	read, err := b.storage.GetByIDForUserContext(b.ctx, b.viewer, second.ID)
	if err != nil || read.ArchivedAt == nil || read.ArchivedBy == nil {
		t.Fatalf("viewer read of the archived task = %+v, %v", read, err)
	}
	items, total, err := b.storage.ListTasksForUserBoardContext(b.ctx, b.viewer, b.board.ID, 100, 0)
	if err != nil || total != 3 || len(items) != 3 {
		t.Fatalf("board tasks = %d of %d, %v; want 3", len(items), total, err)
	}
	for _, item := range items {
		if item.ID == second.ID || item.ArchivedAt != nil {
			t.Errorf("board list holds archived task %+v", item)
		}
	}

	// Archiving twice and restoring an active task fail without a trace.
	if _, err := b.storage.ArchiveTaskContext(b.ctx, editor, second.ID); !errors.Is(err, task.ErrTaskArchived) {
		t.Errorf("second archive error = %v, want ErrTaskArchived", err)
	}
	if events, activities := b.countRecords(second.ID, taskArchivedEvent, task.ActivityArchived); events != 1 || activities != 1 {
		t.Errorf("after a second archive: events=%d activities=%d, want 1 and 1", events, activities)
	}
	if _, err := b.storage.RestoreTaskContext(b.ctx, editor, first.ID); !errors.Is(err, task.ErrNotArchived) {
		t.Errorf("restore of an active task error = %v, want ErrNotArchived", err)
	}
	if events, activities := b.countRecords(first.ID, taskRestoredEvent, task.ActivityRestored); events != 0 || activities != 0 {
		t.Errorf("failed restore recorded events=%d activities=%d", events, activities)
	}

	// Restoring appends the task to the end of its column.
	restored, err := b.storage.RestoreTaskContext(b.ctx, task.Actor{ID: b.owner}, second.ID)
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	if restored.ArchivedAt != nil || restored.ArchivedBy != nil || restored.Position != 3 || restored.Status.ID != pending.ID {
		t.Errorf("restored task = %+v", restored)
	}
	assertIDs(t, "pending column", b.activeColumn(pending.ID), []int64{third.ID, first.ID, fourth.ID, second.ID})
	event = b.lastEvent(second.ID, taskRestoredEvent)
	if event["id"] != float64(second.ID) || event["board_id"] != float64(b.board.ID) ||
		event["status_id"] != float64(pending.ID) || event["position"] != float64(3) || event["user_id"] != b.owner.String() {
		t.Errorf("task.restored payload = %v", event)
	}
	activity = b.lastActivity(second.ID)
	if activity.Action != task.ActivityRestored || activity.ActorID == nil || *activity.ActorID != b.owner ||
		activity.Details["status"] != pending.Name || activity.Details["status_id"] != float64(pending.ID) ||
		activity.Details["position"] != float64(3) {
		t.Errorf("restored activity = %+v", activity)
	}
}

func TestPostgresStorageRestoreAfterDeletionInColumn(t *testing.T) {
	b := newAssigneeBoard(t)
	pending := b.statuses(b.board.ID)[0]
	first, second, archived, last := b.newTask("first", 0), b.newTask("second", 0), b.newTask("archived", 0), b.newTask("last", 0)

	b.archive(b.editor, archived.ID)
	// Deleting a task leaves a gap in the column: second keeps position 1
	// and last position 2, where a plain append would put the restored task.
	if err := b.storage.DeleteForUserContext(b.ctx, b.editor, first.ID); err != nil {
		t.Fatalf("delete task: %v", err)
	}

	restored, err := b.storage.RestoreTaskContext(b.ctx, task.Actor{ID: b.editor}, archived.ID)
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	if restored.Position != 2 {
		t.Errorf("restored position = %d, want 2", restored.Position)
	}
	// activeColumn also fails unless the positions are 0..n-1.
	assertIDs(t, "pending column", b.activeColumn(pending.ID), []int64{second.ID, last.ID, archived.ID})
	if event := b.lastEvent(archived.ID, taskRestoredEvent); event["position"] != float64(2) {
		t.Errorf("task.restored position = %v, want 2", event["position"])
	}
	if activity := b.lastActivity(archived.ID); activity.Action != task.ActivityRestored || activity.Details["position"] != float64(2) {
		t.Errorf("restored activity = %+v, want position 2", activity)
	}
}

func TestPostgresStorageArchivedTaskIsReadOnly(t *testing.T) {
	b := newAssigneeBoard(t)
	editor, viewer, stranger := task.Actor{ID: b.editor}, task.Actor{ID: b.viewer}, task.Actor{ID: b.stranger}
	admin := task.Actor{ID: b.createUser("archive-admin"), Admin: true}
	pending := b.statuses(b.board.ID)[0]

	// Who may archive and restore.
	victim := b.newTask("victim", 0)
	for name, test := range map[string]struct {
		actor task.Actor
		want  error
	}{
		"viewer":   {viewer, task.ErrForbidden},
		"stranger": {stranger, task.ErrNotFound},
	} {
		if _, err := b.storage.ArchiveTaskContext(b.ctx, test.actor, victim.ID); !errors.Is(err, test.want) {
			t.Errorf("%s archive error = %v, want %v", name, err, test.want)
		}
	}
	if _, err := b.storage.ArchiveTaskContext(b.ctx, editor, 999999999); !errors.Is(err, task.ErrNotFound) {
		t.Errorf("archive of a missing task error = %v, want ErrNotFound", err)
	}
	if events, _ := b.countRecords(victim.ID, taskArchivedEvent, task.ActivityArchived); events != 0 {
		t.Fatalf("refused archives recorded %d events", events)
	}
	// An administrator who is not a member archives and restores.
	if archived, err := b.storage.ArchiveTaskContext(b.ctx, admin, victim.ID); err != nil || archived.ArchivedBy == nil || archived.ArchivedBy.ID != admin.ID {
		t.Fatalf("admin archive = %+v, %v", archived, err)
	}
	for name, test := range map[string]struct {
		actor task.Actor
		want  error
	}{
		"viewer":   {viewer, task.ErrForbidden},
		"stranger": {stranger, task.ErrNotFound},
	} {
		if _, err := b.storage.RestoreTaskContext(b.ctx, test.actor, victim.ID); !errors.Is(err, test.want) {
			t.Errorf("%s restore error = %v, want %v", name, err, test.want)
		}
	}
	if _, err := b.storage.RestoreTaskContext(b.ctx, admin, victim.ID); err != nil {
		t.Fatalf("admin restore: %v", err)
	}

	// An archived task with a comment.
	archived := b.newTask("archived", 0)
	comment, err := b.storage.AddTaskCommentContext(b.ctx, editor, archived.ID, "<p>note</p>")
	if err != nil {
		t.Fatalf("add comment: %v", err)
	}
	b.archive(b.owner, archived.ID)

	edit := task.TaskEdit{Name: "renamed"}
	// Access checks come first: who may not see or change the task learns
	// nothing about the archive.
	if err := b.storage.UpdateForUserContext(b.ctx, b.stranger, archived.ID, edit); !errors.Is(err, task.ErrNotFound) {
		t.Errorf("stranger update error = %v, want ErrNotFound", err)
	}
	if err := b.storage.UpdateForUserContext(b.ctx, b.viewer, archived.ID, edit); !errors.Is(err, task.ErrForbidden) {
		t.Errorf("viewer update error = %v, want ErrForbidden", err)
	}
	if err := b.storage.UpdateForUserContext(b.ctx, b.editor, archived.ID, edit); !errors.Is(err, task.ErrTaskArchived) {
		t.Errorf("editor update error = %v, want ErrTaskArchived", err)
	}
	if err := b.storage.UpdateForAdminActorContext(b.ctx, admin.ID, archived.ID, edit); !errors.Is(err, task.ErrTaskArchived) {
		t.Errorf("admin update error = %v, want ErrTaskArchived", err)
	}

	move := task.TaskMove{BoardID: b.board.ID, TaskID: archived.ID, StatusID: pending.ID, TaskIDs: []int64{victim.ID, archived.ID}}
	if err := b.storage.MoveTaskForUserContext(b.ctx, b.stranger, move); !errors.Is(err, task.ErrBoardNotFound) {
		t.Errorf("stranger move error = %v, want ErrBoardNotFound", err)
	}
	if err := b.storage.MoveTaskForUserContext(b.ctx, b.editor, move); !errors.Is(err, task.ErrTaskArchived) {
		t.Errorf("editor move error = %v, want ErrTaskArchived", err)
	}
	if err := b.storage.MoveTaskForAdminContext(b.ctx, admin.ID, move); !errors.Is(err, task.ErrTaskArchived) {
		t.Errorf("admin move error = %v, want ErrTaskArchived", err)
	}

	if _, err := b.storage.AddTaskCommentContext(b.ctx, stranger, archived.ID, "<p>x</p>"); !errors.Is(err, task.ErrNotFound) {
		t.Errorf("stranger comment error = %v, want ErrNotFound", err)
	}
	if _, err := b.storage.AddTaskCommentContext(b.ctx, viewer, archived.ID, "<p>x</p>"); !errors.Is(err, task.ErrForbidden) {
		t.Errorf("viewer comment error = %v, want ErrForbidden", err)
	}
	if _, err := b.storage.AddTaskCommentContext(b.ctx, editor, archived.ID, "<p>x</p>"); !errors.Is(err, task.ErrTaskArchived) {
		t.Errorf("editor comment error = %v, want ErrTaskArchived", err)
	}
	if _, err := b.storage.UpdateTaskCommentContext(b.ctx, task.Actor{ID: b.owner}, archived.ID, comment.ID, "<p>x</p>"); !errors.Is(err, task.ErrForbidden) {
		t.Errorf("non-author comment edit error = %v, want ErrForbidden", err)
	}
	if _, err := b.storage.UpdateTaskCommentContext(b.ctx, editor, archived.ID, comment.ID, "<p>x</p>"); !errors.Is(err, task.ErrTaskArchived) {
		t.Errorf("author comment edit error = %v, want ErrTaskArchived", err)
	}
	if err := b.storage.DeleteTaskCommentContext(b.ctx, stranger, archived.ID, comment.ID); !errors.Is(err, task.ErrNotFound) {
		t.Errorf("stranger comment deletion error = %v, want ErrNotFound", err)
	}
	if err := b.storage.DeleteTaskCommentContext(b.ctx, editor, archived.ID, comment.ID); !errors.Is(err, task.ErrTaskArchived) {
		t.Errorf("author comment deletion error = %v, want ErrTaskArchived", err)
	}

	// Nothing changed.
	found, err := b.storage.GetByIDContext(b.ctx, archived.ID)
	if err != nil || found.Name != "archived" || found.CommentCount != 1 || found.ArchivedAt == nil {
		t.Fatalf("archived task after refused changes = %+v, %v", found, err)
	}
	if events, activities := b.countRecords(archived.ID, "task.updated", task.ActivityUpdated); events != 0 || activities != 0 {
		t.Errorf("refused edits recorded events=%d activities=%d", events, activities)
	}

	// Reads keep working for members.
	if comments, total, err := b.storage.ListTaskCommentsContext(b.ctx, viewer, archived.ID, 10, 0); err != nil || total != 1 || len(comments) != 1 {
		t.Errorf("viewer comments = %d of %d, %v", len(comments), total, err)
	}
	if items, _, err := b.storage.ListActivityForUserContext(b.ctx, b.viewer, archived.ID, 10, 0); err != nil || len(items) == 0 || items[0].Action != task.ActivityArchived {
		t.Errorf("viewer activity = %+v, %v", items, err)
	}

	// Deleting an archived task is allowed.
	if err := b.storage.DeleteForUserContext(b.ctx, b.editor, archived.ID); err != nil {
		t.Fatalf("delete archived task: %v", err)
	}
	if _, err := b.storage.GetByIDContext(b.ctx, archived.ID); !errors.Is(err, task.ErrNotFound) {
		t.Errorf("deleted archived task read error = %v, want ErrNotFound", err)
	}
}

func TestPostgresStorageDeleteStatusWithArchivedTasks(t *testing.T) {
	b := newAssigneeBoard(t)
	owner := task.Actor{ID: b.owner}
	statuses := b.statuses(b.board.ID)
	pending, assigned := statuses[0], statuses[1]

	// A column holding only archived tasks counts as empty and is deleted
	// without a target; its archived tasks move to the initial column.
	review, err := b.storage.CreateBoardStatusContext(b.ctx, owner, b.board.ID, task.StatusDraft{Name: strPtr("Review"), Color: strPtr("#aa00ff")})
	if err != nil {
		t.Fatalf("create status: %v", err)
	}
	reviewed := b.newTask("reviewed", review.ID)
	b.archive(b.owner, reviewed.ID)
	for _, status := range b.statuses(b.board.ID) {
		if status.ID == review.ID && status.TaskCount != 0 {
			t.Fatalf("review task count = %d, want 0", status.TaskCount)
		}
	}
	if err := b.storage.DeleteBoardStatusContext(b.ctx, owner, task.StatusDeletion{BoardID: b.board.ID, StatusID: review.ID}); err != nil {
		t.Fatalf("delete status holding only archived tasks: %v", err)
	}
	found, err := b.storage.GetByIDContext(b.ctx, reviewed.ID)
	if err != nil || found.Status.ID != pending.ID || found.ArchivedAt == nil {
		t.Fatalf("archived task after its status was deleted = %+v, %v", found, err)
	}
	activity := b.lastActivity(reviewed.ID)
	if activity.Action != task.ActivityMoved || activity.Details["reason"] != "status_deleted" ||
		activity.Details["old_status_id"] != float64(review.ID) || activity.Details["new_status_id"] != float64(pending.ID) ||
		activity.Details["old_status"] != "Review" || activity.Details["new_status"] != pending.Name {
		t.Errorf("remap activity = %+v", activity)
	}
	history := b.boardActivity(b.board.ID)
	if last := history[len(history)-1]; last.action != task.BoardActivityStatusDeleted || last.details["moved_tasks"] != nil {
		t.Errorf("status_deleted entry = %+v, want no moved tasks", last)
	}

	// A later restore lands at the end of the initial column.
	active := b.newTask("active", 0)
	restored, err := b.storage.RestoreTaskContext(b.ctx, owner, reviewed.ID)
	if err != nil || restored.Status.ID != pending.ID || restored.Position != 1 {
		t.Fatalf("restore after the status deletion = %+v, %v", restored, err)
	}
	assertIDs(t, "pending column", b.activeColumn(pending.ID), []int64{active.ID, reviewed.ID})

	// With active tasks too, the active ones go to the target and the
	// archived ones to the initial column; only active ones are counted.
	qa, err := b.storage.CreateBoardStatusContext(b.ctx, owner, b.board.ID, task.StatusDraft{Name: strPtr("QA"), Color: strPtr("#00aaff")})
	if err != nil {
		t.Fatalf("create status: %v", err)
	}
	moving := b.newTask("moving", qa.ID)
	parked := b.newTask("parked", qa.ID)
	b.archive(b.owner, parked.ID)
	if err := b.storage.DeleteBoardStatusContext(b.ctx, owner, task.StatusDeletion{BoardID: b.board.ID, StatusID: qa.ID}); !errors.Is(err, task.ErrWorkflowConflict) {
		t.Fatalf("delete without a target error = %v, want ErrWorkflowConflict", err)
	}
	if err := b.storage.DeleteBoardStatusContext(b.ctx, owner, task.StatusDeletion{BoardID: b.board.ID, StatusID: qa.ID, TargetStatusID: assigned.ID}); err != nil {
		t.Fatalf("delete with a target: %v", err)
	}
	assertIDs(t, "assigned column", b.activeColumn(assigned.ID), []int64{moving.ID})
	if found, err := b.storage.GetByIDContext(b.ctx, parked.ID); err != nil || found.Status.ID != pending.ID || found.ArchivedAt == nil {
		t.Fatalf("parked task = %+v, %v; want archived in the initial column", found, err)
	}
	history = b.boardActivity(b.board.ID)
	if last := history[len(history)-1]; last.details["moved_tasks"] != float64(1) || last.details["target_status_id"] != float64(assigned.ID) {
		t.Errorf("status_deleted entry = %+v, want 1 moved task", last)
	}
	assertIDs(t, "pending column", b.activeColumn(pending.ID), []int64{active.ID, reviewed.ID})
}

func TestPostgresStorageDeleteBoardWithArchivedTasks(t *testing.T) {
	b := newAssigneeBoard(t)
	board := b.createBoard(b.owner, "Disposable")
	created := &task.Task{UserID: &b.owner, BoardID: board.ID, Name: "gone"}
	if err := b.storage.SaveForUserContext(b.ctx, created); err != nil {
		t.Fatalf("create task: %v", err)
	}
	b.archive(b.owner, created.ID)

	if err := b.storage.DeleteBoardContext(b.ctx, task.Actor{ID: b.owner}, board.ID); err != nil {
		t.Fatalf("delete board with an archived task: %v", err)
	}
	if _, err := b.storage.GetByIDContext(b.ctx, created.ID); !errors.Is(err, task.ErrNotFound) {
		t.Errorf("archived task after board deletion error = %v, want ErrNotFound", err)
	}
}

// archiveCounts are every count that must leave archived tasks out.
type archiveCounts struct {
	userBoards, adminBoards, userBoardsPage, adminBoardsPage int
	boardTasks, adminBoardTasks, userTasks, adminTasks       int
	pendingStatus, label                                     int
	project, listedProject, projectBoard                     int
	analytics, analyticsBoard, analyticsWeek                 int
}

func (b *assigneeBoard) archiveCounts(admin task.Actor, projectID, labelID, statusID int64) archiveCounts {
	b.t.Helper()
	owner := task.Actor{ID: b.owner}
	var c archiveCounts
	fail := func(what string, err error) {
		b.t.Helper()
		if err != nil {
			b.t.Fatalf("%s: %v", what, err)
		}
	}
	boardCount := func(boards []task.Board) int {
		for _, board := range boards {
			if board.ID == b.board.ID {
				return board.TaskCount
			}
		}
		b.t.Fatalf("board %d not listed", b.board.ID)
		return 0
	}

	boards, err := b.storage.ListBoardsForUserContext(b.ctx, b.owner)
	fail("list user boards", err)
	c.userBoards = boardCount(boards)
	boards, err = b.storage.ListBoardsForAdminContext(b.ctx)
	fail("list admin boards", err)
	c.adminBoards = boardCount(boards)
	boards, _, err = b.storage.ListBoardsPageContext(b.ctx, owner, 100, 0)
	fail("list user board page", err)
	c.userBoardsPage = boardCount(boards)
	boards, _, err = b.storage.ListBoardsPageContext(b.ctx, admin, 100, 0)
	fail("list admin board page", err)
	c.adminBoardsPage = boardCount(boards)

	_, c.boardTasks, err = b.storage.ListTasksForUserBoardContext(b.ctx, b.owner, b.board.ID, 1, 0)
	fail("list board tasks", err)
	_, c.adminBoardTasks, err = b.storage.ListTasksForAdminBoardContext(b.ctx, b.board.ID, 1, 0)
	fail("list admin board tasks", err)
	_, c.userTasks, err = b.storage.ListForUserContext(b.ctx, b.owner, 1, 0)
	fail("list user tasks", err)
	_, c.adminTasks, err = b.storage.ListForAdminContext(b.ctx, 1, 0)
	fail("list admin tasks", err)

	statuses, err := b.storage.ListBoardStatusesContext(b.ctx, owner, b.board.ID)
	fail("list statuses", err)
	for _, status := range statuses {
		if status.ID == statusID {
			c.pendingStatus = status.TaskCount
		}
	}
	labels, err := b.storage.ListBoardLabelsContext(b.ctx, owner, b.board.ID)
	fail("list labels", err)
	for _, label := range labels {
		if label.ID == labelID {
			c.label = label.TaskCount
		}
	}

	project, projectBoards, err := b.storage.GetProjectContext(b.ctx, owner, projectID)
	fail("get project", err)
	c.project = project.TaskCount
	c.projectBoard = boardCount(projectBoards)
	projects, err := b.storage.ListProjectsContext(b.ctx, owner)
	fail("list projects", err)
	for _, listed := range projects {
		if listed.ID == projectID {
			c.listedProject = listed.TaskCount
		}
	}

	analytics, err := b.storage.ProjectAnalyticsContext(b.ctx, owner, projectID)
	fail("project analytics", err)
	c.analytics = analytics.TaskCount
	if len(analytics.ByBoard) != 1 || len(analytics.CreatedByWeek) != 8 {
		b.t.Fatalf("analytics = %+v", analytics)
	}
	c.analyticsBoard = analytics.ByBoard[0].TaskCount
	c.analyticsWeek = analytics.CreatedByWeek[7].Count
	return c
}

func TestPostgresStorageCountsExcludeArchivedTasks(t *testing.T) {
	b := newAssigneeBoard(t)
	owner := task.Actor{ID: b.owner}
	admin := task.Actor{ID: b.createUser("counts-admin"), Admin: true}
	pending := b.statuses(b.board.ID)[0]

	label, err := b.storage.CreateBoardLabelContext(b.ctx, owner, b.board.ID, task.LabelDraft{Name: ptr("urgent"), Color: ptr("#ff0000")})
	if err != nil {
		t.Fatalf("create label: %v", err)
	}
	project := b.project("Counts")
	if _, err := b.storage.SetBoardProjectContext(b.ctx, owner, b.board.ID, &project.ID); err != nil {
		t.Fatalf("move board into the project: %v", err)
	}
	var tasks []*task.Task
	for _, name := range []string{"one", "two", "three"} {
		created := &task.Task{UserID: &b.owner, BoardID: b.board.ID, Name: name, Labels: []task.LabelRef{{ID: label.ID}}}
		if err := b.storage.SaveForUserContext(b.ctx, created); err != nil {
			t.Fatalf("create task: %v", err)
		}
		tasks = append(tasks, created)
	}

	before := b.archiveCounts(admin, project.ID, label.ID, pending.ID)
	if before.boardTasks != 3 || before.label != 3 || before.analytics != 3 {
		t.Fatalf("counts before archiving = %+v", before)
	}
	b.archive(b.owner, tasks[1].ID)
	after := b.archiveCounts(admin, project.ID, label.ID, pending.ID)

	want := before
	for _, count := range []*int{
		&want.userBoards, &want.adminBoards, &want.userBoardsPage, &want.adminBoardsPage,
		&want.boardTasks, &want.adminBoardTasks, &want.userTasks, &want.adminTasks,
		&want.pendingStatus, &want.label, &want.project, &want.listedProject, &want.projectBoard,
		&want.analytics, &want.analyticsBoard, &want.analyticsWeek,
	} {
		*count--
	}
	if after != want {
		t.Errorf("counts after archiving = %+v, want %+v", after, want)
	}

	// Renaming and moving the board report the active count too.
	renamed, err := b.storage.RenameBoardContext(b.ctx, owner, b.board.ID, "Renamed")
	if err != nil || renamed.TaskCount != 2 {
		t.Errorf("renamed board = %+v, %v; want 2 tasks", renamed, err)
	}
	moved, err := b.storage.SetBoardProjectContext(b.ctx, owner, b.board.ID, &project.ID)
	if err != nil || moved.TaskCount != 2 {
		t.Errorf("moved board = %+v, %v; want 2 tasks", moved, err)
	}

	if _, err := b.storage.RestoreTaskContext(b.ctx, owner, tasks[1].ID); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if restored := b.archiveCounts(admin, project.ID, label.ID, pending.ID); restored != before {
		t.Errorf("counts after restoring = %+v, want %+v", restored, before)
	}
}

func TestPostgresStorageListArchivedTasks(t *testing.T) {
	b := newAssigneeBoard(t)
	owner := task.Actor{ID: b.owner}

	names := []string{"50% done", "50 percent", "snake_case", "snakeXcase", `back\slash`, "Plain Task"}
	var archivedIDs []int64
	for _, name := range names {
		created := b.newTask(name, 0)
		b.archive(b.editor, created.ID)
		archivedIDs = append(archivedIDs, created.ID)
	}
	b.newTask("50% active", 0)

	search := func(actor task.Actor, q string, limit, offset int) ([]task.Task, int) {
		t.Helper()
		items, total, err := b.storage.ListArchivedTasksContext(b.ctx, actor, b.board.ID, q, limit, offset)
		if err != nil {
			t.Fatalf("search %q: %v", q, err)
		}
		return items, total
	}
	only := func(q, want string) {
		t.Helper()
		items, total := search(owner, q, 20, 0)
		if total != 1 || len(items) != 1 || items[0].Name != want {
			t.Errorf("search %q = %d items of %d (%+v), want only %q", q, len(items), total, items, want)
		}
	}
	// Wildcards match only themselves; the search ignores case.
	only("50%", "50% done")
	only("_", "snake_case")
	only(`\`, `back\slash`)
	only("PLAIN", "Plain Task")
	if items, total := search(owner, "nothing like it", 20, 0); total != 0 || len(items) != 0 {
		t.Errorf("unmatched search = %d of %d", len(items), total)
	}

	// Pages: newest archive first, consistent with the total.
	var walked []int64
	for offset := 0; offset < len(names); offset += 4 {
		items, total := search(owner, "", 4, offset)
		if total != len(names) {
			t.Fatalf("total = %d, want %d", total, len(names))
		}
		for _, item := range items {
			if item.ArchivedAt == nil || item.ArchivedBy == nil || item.ArchivedBy.ID != b.editor {
				t.Errorf("listed task = %+v", item)
			}
			walked = append(walked, item.ID)
		}
	}
	want := make([]int64, 0, len(archivedIDs))
	for i := len(archivedIDs) - 1; i >= 0; i-- {
		want = append(want, archivedIDs[i])
	}
	assertIDs(t, "archive pages", walked, want)

	// Members of any role and administrators read it; nobody else.
	if _, total := search(task.Actor{ID: b.viewer}, "", 20, 0); total != len(names) {
		t.Errorf("viewer total = %d", total)
	}
	if _, total := search(task.Actor{ID: b.createUser("archive-reader"), Admin: true}, "", 20, 0); total != len(names) {
		t.Errorf("admin total = %d", total)
	}
	if _, _, err := b.storage.ListArchivedTasksContext(b.ctx, task.Actor{ID: b.stranger}, b.board.ID, "", 20, 0); !errors.Is(err, task.ErrBoardNotFound) {
		t.Errorf("stranger list error = %v, want ErrBoardNotFound", err)
	}
	if _, _, err := b.storage.ListArchivedTasksContext(b.ctx, owner, b.board.ID, "", 0, 0); !errors.Is(err, task.ErrInvalidArchiveQuery) {
		t.Errorf("invalid page error = %v, want ErrInvalidArchiveQuery", err)
	}
}

func TestEscapeLike(t *testing.T) {
	tests := map[string]string{
		"plain":     "plain",
		"50%":       `50\%`,
		"a_b":       `a\_b`,
		`back\path`: `back\\path`,
		`%_\`:       `\%\_\\`,
	}
	for input, want := range tests {
		if got := escapeLike(input); got != want {
			t.Errorf("escapeLike(%q) = %q, want %q", input, got, want)
		}
	}
}
