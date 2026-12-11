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
		Name: strPtr("Review"), Color: strPtr("#aa00ff"),
	})
	if err != nil {
		t.Fatalf("create status: %v", err)
	}
	if review.Position != 7 || review.IsInitial || review.BoardID != board.ID || review.TaskCount != 0 {
		t.Errorf("created status = %+v, want a non-initial column after the seven template columns", review)
	}

	// Names are unique per board, ignoring case.
	_, err = f.storage.CreateBoardStatusContext(f.ctx, owner, board.ID, task.StatusDraft{
		Name: strPtr("review"), Color: strPtr("#000000"),
	})
	if !errors.Is(err, task.ErrStatusExists) {
		t.Errorf("duplicate name error = %v, want ErrStatusExists", err)
	}

	renamed, err := f.storage.UpdateBoardStatusContext(f.ctx, owner, board.ID, review.ID, task.StatusDraft{
		Name: strPtr("Design review"), Color: strPtr("#112233"),
	})
	if err != nil {
		t.Fatalf("rename status: %v", err)
	}
	if renamed.Name != "Design review" || renamed.Color != "#112233" {
		t.Errorf("renamed status = %+v, want name and color changed", renamed)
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
	draft := task.StatusDraft{Name: strPtr("Blocked"), Color: strPtr("#d14343")}

	// Members read the workflow; only the owner and administrators change it.
	for _, id := range []uuid.UUID{editorID, viewerID} {
		if statuses, err := f.storage.ListBoardStatusesContext(f.ctx, task.Actor{ID: id}, board.ID); err != nil || len(statuses) != 7 {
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
	board := f.threeColumnBoard(ownerID, "Reorder statuses")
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
	board := f.threeColumnBoard(ownerID, "Delete statuses")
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

	// Deleting "Assigned" moves its tasks, in order, after those of "In
	// Development".
	if err := f.storage.DeleteBoardStatusContext(f.ctx, owner, task.StatusDeletion{
		BoardID: board.ID, StatusID: progress, TargetStatusID: done,
	}); err != nil {
		t.Fatalf("delete status: %v", err)
	}

	remaining := f.statuses(board.ID)
	if len(remaining) != 2 || remaining[0].ID != todo || remaining[1].ID != done || remaining[1].Position != 1 {
		t.Fatalf("remaining statuses = %+v, want Pending and In Development at positions 0 and 1", remaining)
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
		latest.Details["old_status"] != "Assigned" || latest.Details["new_status"] != "In Development" {
		t.Errorf("activity after deletion = %+v", latest)
	}

	// The final status goes only after the flag moves elsewhere. An empty
	// status needs no target; the last status cannot go.
	if _, err := f.storage.UpdateBoardStatusContext(f.ctx, owner, board.ID, todo, task.StatusDraft{IsFinal: boolPtr(true)}); err != nil {
		t.Fatalf("make the first status final: %v", err)
	}
	if err := f.storage.DeleteBoardStatusContext(f.ctx, owner, task.StatusDeletion{
		BoardID: board.ID, StatusID: done, TargetStatusID: todo,
	}); err != nil {
		t.Fatalf("delete done status: %v", err)
	}
	if err := f.storage.DeleteBoardStatusContext(f.ctx, owner, task.StatusDeletion{BoardID: board.ID, StatusID: todo}); !errors.Is(err, task.ErrWorkflowConflict) {
		t.Errorf("deleting the last status error = %v, want ErrWorkflowConflict", err)
	}
}

func TestPostgresStorageWorkflowFinalStatus(t *testing.T) {
	f := newStorageFixture(t)
	ownerID := f.createUser("final-owner")
	owner := task.Actor{ID: ownerID}
	board := f.createBoard(ownerID, "Final board")

	finals := func() []int64 {
		t.Helper()
		var ids []int64
		for _, status := range f.statuses(board.ID) {
			if status.IsFinal {
				ids = append(ids, status.ID)
			}
		}
		return ids
	}
	template := f.statuses(board.ID)
	done := template[len(template)-1]
	if got := finals(); len(got) != 1 || got[0] != done.ID || done.Name != "Done" {
		t.Fatalf("final statuses of a new board = %v, want only Done (%d)", got, done.ID)
	}

	// A column added after Done is not final on its own.
	archive, err := f.storage.CreateBoardStatusContext(f.ctx, owner, board.ID, task.StatusDraft{
		Name: strPtr("Archive"), Color: strPtr("#777777"),
	})
	if err != nil {
		t.Fatalf("create status: %v", err)
	}
	if archive.IsFinal {
		t.Errorf("created status = %+v, want not final", archive)
	}
	if got := finals(); len(got) != 1 || got[0] != done.ID {
		t.Errorf("final statuses after adding a column = %v, want %d", got, done.ID)
	}

	// Making a status final moves the flag from the previous one.
	moved, err := f.storage.UpdateBoardStatusContext(f.ctx, owner, board.ID, archive.ID, task.StatusDraft{IsFinal: boolPtr(true)})
	if err != nil {
		t.Fatalf("make status final: %v", err)
	}
	if !moved.IsFinal {
		t.Errorf("updated status = %+v, want final", moved)
	}
	if got := finals(); len(got) != 1 || got[0] != archive.ID {
		t.Errorf("final statuses = %v, want only %d", got, archive.ID)
	}

	// A new status can be created final, taking the flag too.
	shipped, err := f.storage.CreateBoardStatusContext(f.ctx, owner, board.ID, task.StatusDraft{
		Name: strPtr("Shipped"), Color: strPtr("#00aa55"), IsFinal: boolPtr(true),
	})
	if err != nil {
		t.Fatalf("create final status: %v", err)
	}
	if got := finals(); len(got) != 1 || got[0] != shipped.ID {
		t.Errorf("final statuses = %v, want only %d", got, shipped.ID)
	}

	// The final status cannot be deleted; the former one can.
	if err := f.storage.DeleteBoardStatusContext(f.ctx, owner, task.StatusDeletion{BoardID: board.ID, StatusID: shipped.ID}); !errors.Is(err, task.ErrWorkflowConflict) {
		t.Errorf("deleting the final status error = %v, want ErrWorkflowConflict", err)
	}
	if err := f.storage.DeleteBoardStatusContext(f.ctx, owner, task.StatusDeletion{BoardID: board.ID, StatusID: archive.ID}); err != nil {
		t.Errorf("delete former final status: %v", err)
	}

	// The database itself refuses a second final status.
	if _, err := f.db.ExecContext(f.ctx, `UPDATE board_statuses SET is_final = TRUE WHERE id = $1`, done.ID); err == nil {
		t.Error("second final status was stored, want unique violation")
	}
}
