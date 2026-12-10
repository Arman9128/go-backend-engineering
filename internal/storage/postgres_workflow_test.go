package storage

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/Arman9128/go-backend-engineering/internal/task"
)

func strPtr(value string) *string { return &value }
func boolPtr(value bool) *bool    { return &value }

func (f *storageFixture) workflowEvents(boardID int64) []string {
	f.t.Helper()

	rows, err := f.db.QueryContext(f.ctx, `
		SELECT payload->>'change' FROM outbox_events
		WHERE aggregate_type = 'board' AND aggregate_id = $1 AND event_type = 'board.workflow_changed'
		ORDER BY id
	`, boardID)
	if err != nil {
		f.t.Fatalf("query workflow events: %v", err)
	}
	defer rows.Close()

	var changes []string
	for rows.Next() {
		var change string
		if err := rows.Scan(&change); err != nil {
			f.t.Fatalf("scan workflow event: %v", err)
		}
		changes = append(changes, change)
	}
	return changes
}

func TestPostgresStorageWorkflowCreateAndUpdate(t *testing.T) {
	f := newStorageFixture(t)
	ownerID := f.createUser("workflow-owner")
	owner := task.Actor{ID: ownerID}
	board := f.createBoard(ownerID, "Workflow board")

	review, err := f.storage.CreateBoardStatusContext(f.ctx, owner, board.ID, task.StatusDraft{
		Name: strPtr("Review"), Color: strPtr("#aa00ff"), Category: strPtr(task.CategoryInProgress),
	})
	if err != nil {
		t.Fatalf("create status: %v", err)
	}
	if review.Position != 3 || review.IsInitial || review.BoardID != board.ID || review.TaskCount != 0 {
		t.Errorf("created status = %+v, want the fourth, non-initial column", review)
	}

	// Names are unique per board, ignoring case.
	_, err = f.storage.CreateBoardStatusContext(f.ctx, owner, board.ID, task.StatusDraft{
		Name: strPtr("review"), Color: strPtr("#000000"), Category: strPtr(task.CategoryDone),
	})
	if !errors.Is(err, task.ErrStatusExists) {
		t.Errorf("duplicate name error = %v, want ErrStatusExists", err)
	}

	renamed, err := f.storage.UpdateBoardStatusContext(f.ctx, owner, board.ID, review.ID, task.StatusDraft{
		Name: strPtr("Code review"), Color: strPtr("#112233"),
	})
	if err != nil {
		t.Fatalf("rename status: %v", err)
	}
	if renamed.Name != "Code review" || renamed.Color != "#112233" || renamed.Category != task.CategoryInProgress {
		t.Errorf("renamed status = %+v, want name and color changed, category kept", renamed)
	}

	// Making a status initial moves the flag from the previous one.
	if _, err := f.storage.UpdateBoardStatusContext(f.ctx, owner, board.ID, review.ID, task.StatusDraft{IsInitial: boolPtr(true)}); err != nil {
		t.Fatalf("make status initial: %v", err)
	}
	initial := 0
	for _, status := range f.statuses(board.ID) {
		if status.IsInitial {
			initial++
			if status.ID != review.ID {
				t.Errorf("initial status = %d, want %d", status.ID, review.ID)
			}
		}
	}
	if initial != 1 {
		t.Errorf("initial statuses = %d, want 1", initial)
	}

	other := f.createBoard(ownerID, "Other board")
	if _, err := f.storage.UpdateBoardStatusContext(f.ctx, owner, other.ID, review.ID, task.StatusDraft{Name: strPtr("x")}); !errors.Is(err, task.ErrStatusNotFound) {
		t.Errorf("update via another board error = %v, want ErrStatusNotFound", err)
	}

	changes := f.workflowEvents(board.ID)
	want := []string{"status_created", "status_updated", "status_updated"}
	if len(changes) != len(want) {
		t.Fatalf("workflow events = %v, want %v", changes, want)
	}
	for i := range want {
		if changes[i] != want[i] {
			t.Errorf("workflow events = %v, want %v", changes, want)
		}
	}
}

func TestPostgresStorageWorkflowPermissions(t *testing.T) {
	f := newStorageFixture(t)
	ownerID := f.createUser("perm-owner")
	board := f.createBoard(ownerID, "Permissions board")
	editorID, viewerID, strangerID := f.createUser("perm-editor"), f.createUser("perm-viewer"), f.createUser("perm-stranger")
	for _, member := range []struct {
		id   uuid.UUID
		role string
	}{{editorID, task.BoardRoleEditor}, {viewerID, task.BoardRoleViewer}} {
		if _, err := f.db.ExecContext(f.ctx, `
			INSERT INTO board_members (board_id, user_id, role) VALUES ($1, $2, $3)
		`, board.ID, member.id, member.role); err != nil {
			t.Fatalf("add member: %v", err)
		}
	}
	draft := task.StatusDraft{Name: strPtr("Blocked"), Color: strPtr("#d14343"), Category: strPtr(task.CategoryTodo)}

	// Members read the workflow; only the owner and administrators change it.
	for _, id := range []uuid.UUID{editorID, viewerID} {
		if statuses, err := f.storage.ListBoardStatusesContext(f.ctx, task.Actor{ID: id}, board.ID); err != nil || len(statuses) != 3 {
			t.Errorf("member listing statuses = %d, %v", len(statuses), err)
		}
		if _, err := f.storage.CreateBoardStatusContext(f.ctx, task.Actor{ID: id}, board.ID, draft); !errors.Is(err, task.ErrForbidden) {
			t.Errorf("member creating a status error = %v, want ErrForbidden", err)
		}
	}
	if _, err := f.storage.ListBoardStatusesContext(f.ctx, task.Actor{ID: strangerID}, board.ID); !errors.Is(err, task.ErrBoardNotFound) {
		t.Errorf("stranger listing statuses error = %v, want ErrBoardNotFound", err)
	}
	if _, err := f.storage.CreateBoardStatusContext(f.ctx, task.Actor{ID: strangerID}, board.ID, draft); !errors.Is(err, task.ErrBoardNotFound) {
		t.Errorf("stranger creating a status error = %v, want ErrBoardNotFound", err)
	}
	if _, err := f.storage.CreateBoardStatusContext(f.ctx, task.Actor{ID: strangerID, Admin: true}, board.ID, draft); err != nil {
		t.Errorf("admin creating a status: %v", err)
	}
}

func TestPostgresStorageWorkflowReorder(t *testing.T) {
	f := newStorageFixture(t)
	ownerID := f.createUser("reorder-statuses")
	owner := task.Actor{ID: ownerID}
	board := f.createBoard(ownerID, "Reorder statuses")
	s := f.statuses(board.ID)

	reordered, err := f.storage.ReorderBoardStatusesContext(f.ctx, owner, board.ID, []int64{s[2].ID, s[0].ID, s[1].ID})
	if err != nil {
		t.Fatalf("reorder statuses: %v", err)
	}
	for i, wantID := range []int64{s[2].ID, s[0].ID, s[1].ID} {
		if reordered[i].ID != wantID || reordered[i].Position != i {
			t.Errorf("status at %d = %d (position %d), want %d", i, reordered[i].ID, reordered[i].Position, wantID)
		}
	}

	// A list that does not match the board's statuses is a stale view.
	for name, ids := range map[string][]int64{
		"missing status": {s[0].ID, s[1].ID},
		"foreign status": {s[0].ID, s[1].ID, 999999999},
	} {
		if _, err := f.storage.ReorderBoardStatusesContext(f.ctx, owner, board.ID, ids); !errors.Is(err, task.ErrWorkflowConflict) {
			t.Errorf("%s: error = %v, want ErrWorkflowConflict", name, err)
		}
	}
	if got := f.statuses(board.ID); got[0].ID != s[2].ID {
		t.Errorf("order changed by a rejected reorder: first = %d", got[0].ID)
	}
}

func TestPostgresStorageWorkflowDeleteMovesTasks(t *testing.T) {
	f := newStorageFixture(t)
	ownerID := f.createUser("delete-statuses")
	owner := task.Actor{ID: ownerID}
	board := f.createBoard(ownerID, "Delete statuses")
	s := f.statuses(board.ID)
	todo, progress, done := s[0].ID, s[1].ID, s[2].ID

	// Two tasks in progress, one already done.
	tasks := make([]*task.Task, 3)
	for i := range tasks {
		tasks[i] = f.saveTask(ownerID, board.ID, "delete-"+string(rune('a'+i)))
	}
	move := func(taskID, statusID int64, column []int64) {
		t.Helper()
		if err := f.storage.MoveTaskForUserContext(f.ctx, ownerID, task.TaskMove{
			BoardID: board.ID, TaskID: taskID, StatusID: statusID, TaskIDs: column,
		}); err != nil {
			t.Fatalf("move task %d: %v", taskID, err)
		}
	}
	move(tasks[2].ID, done, []int64{tasks[2].ID})
	move(tasks[0].ID, progress, []int64{tasks[0].ID})
	move(tasks[1].ID, progress, []int64{tasks[0].ID, tasks[1].ID})

	// The initial status and a non-empty status without a target are
	// refused without changes.
	if err := f.storage.DeleteBoardStatusContext(f.ctx, owner, task.StatusDeletion{BoardID: board.ID, StatusID: todo}); !errors.Is(err, task.ErrWorkflowConflict) {
		t.Errorf("deleting the initial status error = %v, want ErrWorkflowConflict", err)
	}
	if err := f.storage.DeleteBoardStatusContext(f.ctx, owner, task.StatusDeletion{BoardID: board.ID, StatusID: progress}); !errors.Is(err, task.ErrWorkflowConflict) {
		t.Errorf("deleting a non-empty status without target error = %v, want ErrWorkflowConflict", err)
	}
	other := f.createBoard(ownerID, "Other")
	if err := f.storage.DeleteBoardStatusContext(f.ctx, owner, task.StatusDeletion{
		BoardID: board.ID, StatusID: progress, TargetStatusID: f.statuses(other.ID)[0].ID,
	}); !errors.Is(err, task.ErrStatusNotFound) {
		t.Errorf("moving tasks to another board's status error = %v, want ErrStatusNotFound", err)
	}
	if got := len(f.statuses(board.ID)); got != 3 {
		t.Fatalf("statuses after refused deletions = %d, want 3", got)
	}

	// Deleting "In Progress" moves its tasks, in order, after "Done"'s.
	if err := f.storage.DeleteBoardStatusContext(f.ctx, owner, task.StatusDeletion{
		BoardID: board.ID, StatusID: progress, TargetStatusID: done,
	}); err != nil {
		t.Fatalf("delete status: %v", err)
	}

	remaining := f.statuses(board.ID)
	if len(remaining) != 2 || remaining[0].ID != todo || remaining[1].ID != done || remaining[1].Position != 1 {
		t.Fatalf("remaining statuses = %+v, want To Do and Done at positions 0 and 1", remaining)
	}
	column, err := lockColumnTaskIDsForTest(f, done)
	if err != nil {
		t.Fatalf("read done column: %v", err)
	}
	assertIDs(t, "done column", column, []int64{tasks[2].ID, tasks[0].ID, tasks[1].ID})

	activities, _, err := f.storage.ListActivityForAdminContext(f.ctx, tasks[0].ID, 20, 0)
	if err != nil || len(activities) == 0 {
		t.Fatalf("list activity: %v", err)
	}
	latest := activities[0]
	if latest.Action != task.ActivityMoved || latest.Details["reason"] != "status_deleted" ||
		latest.Details["old_status"] != "In Progress" || latest.Details["new_status"] != "Done" {
		t.Errorf("activity after deletion = %+v", latest)
	}

	// An empty status needs no target; the last status cannot go.
	if err := f.storage.DeleteBoardStatusContext(f.ctx, owner, task.StatusDeletion{
		BoardID: board.ID, StatusID: done, TargetStatusID: todo,
	}); err != nil {
		t.Fatalf("delete done status: %v", err)
	}
	if err := f.storage.DeleteBoardStatusContext(f.ctx, owner, task.StatusDeletion{BoardID: board.ID, StatusID: todo}); !errors.Is(err, task.ErrWorkflowConflict) {
		t.Errorf("deleting the last status error = %v, want ErrWorkflowConflict", err)
	}
}
