package storage

import (
	"encoding/json"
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

type boardActivityRow struct {
	actorID *uuid.UUID
	action  string
	details map[string]any
}

// boardActivity returns the board's workflow history, oldest first.
func (f *storageFixture) boardActivity(boardID int64) []boardActivityRow {
	f.t.Helper()

	rows, err := f.db.QueryContext(f.ctx, `
		SELECT actor_id, action, details FROM board_activity WHERE board_id = $1 ORDER BY id
	`, boardID)
	if err != nil {
		f.t.Fatalf("query board activity: %v", err)
	}
	defer rows.Close()

	var entries []boardActivityRow
	for rows.Next() {
		var (
			entry   boardActivityRow
			actor   uuid.NullUUID
			details []byte
		)
		if err := rows.Scan(&actor, &entry.action, &details); err != nil {
			f.t.Fatalf("scan board activity: %v", err)
		}
		if actor.Valid {
			entry.actorID = &actor.UUID
		}
		if err := json.Unmarshal(details, &entry.details); err != nil {
			f.t.Fatalf("decode board activity details: %v", err)
		}
		entries = append(entries, entry)
	}
	if err := rows.Err(); err != nil {
		f.t.Fatalf("iterate board activity: %v", err)
	}
	return entries
}

// jsonIDs converts a JSON array of numbers to IDs.
func jsonIDs(t *testing.T, value any) []int64 {
	t.Helper()
	list, ok := value.([]any)
	if !ok {
		t.Fatalf("value %v is not a list", value)
	}
	ids := make([]int64, len(list))
	for i, item := range list {
		number, ok := item.(float64)
		if !ok {
			t.Fatalf("list item %v is not a number", item)
		}
		ids[i] = int64(number)
	}
	return ids
}

func TestPostgresStorageWorkflowRecordsBoardActivity(t *testing.T) {
	f := newStorageFixture(t)
	ownerID := f.createUser("history-owner")
	owner := task.Actor{ID: ownerID}
	board := f.threeColumnBoard(ownerID, "History board")
	s := f.statuses(board.ID)

	count := func() int {
		t.Helper()
		return len(f.boardActivity(board.ID))
	}

	// Created.
	review, err := f.storage.CreateBoardStatusContext(f.ctx, owner, board.ID, task.StatusDraft{
		Name: strPtr("Review"), Color: strPtr("#aa00ff"),
	})
	if err != nil {
		t.Fatalf("create status: %v", err)
	}
	entries := f.boardActivity(board.ID)
	if len(entries) != 1 {
		t.Fatalf("activity after creation = %+v, want one entry", entries)
	}
	created := entries[0]
	if created.action != task.BoardActivityStatusCreated || created.actorID == nil || *created.actorID != ownerID ||
		created.details["status_id"] != float64(review.ID) || created.details["name"] != "Review" ||
		created.details["color"] != "#aa00ff" || created.details["is_initial"] != false || created.details["is_final"] != false {
		t.Errorf("creation entry = %+v", created)
	}

	// Failed changes record nothing: a duplicate name, a stale reorder, a
	// refused deletion, and a forbidden change.
	if _, err := f.storage.CreateBoardStatusContext(f.ctx, owner, board.ID, task.StatusDraft{
		Name: strPtr("review"), Color: strPtr("#000000"),
	}); !errors.Is(err, task.ErrStatusExists) {
		t.Fatalf("duplicate name error = %v, want ErrStatusExists", err)
	}
	if _, err := f.storage.UpdateBoardStatusContext(f.ctx, owner, board.ID, review.ID, task.StatusDraft{
		Name: strPtr(s[0].Name),
	}); !errors.Is(err, task.ErrStatusExists) {
		t.Fatalf("rename to an existing name error = %v, want ErrStatusExists", err)
	}
	if _, err := f.storage.ReorderBoardStatusesContext(f.ctx, owner, board.ID, []int64{s[0].ID, s[1].ID}); !errors.Is(err, task.ErrWorkflowConflict) {
		t.Fatalf("stale reorder error = %v, want ErrWorkflowConflict", err)
	}
	if err := f.storage.DeleteBoardStatusContext(f.ctx, owner, task.StatusDeletion{BoardID: board.ID, StatusID: s[0].ID}); !errors.Is(err, task.ErrWorkflowConflict) {
		t.Fatalf("deleting the initial status error = %v, want ErrWorkflowConflict", err)
	}
	strangerID := f.createUser("history-stranger")
	if _, err := f.storage.CreateBoardStatusContext(f.ctx, task.Actor{ID: strangerID}, board.ID, task.StatusDraft{
		Name: strPtr("Hidden"), Color: strPtr("#000000"),
	}); !errors.Is(err, task.ErrBoardNotFound) {
		t.Fatalf("stranger creating a status error = %v, want ErrBoardNotFound", err)
	}
	if got := count(); got != 1 {
		t.Fatalf("activity entries after failed changes = %d, want 1", got)
	}

	// Updated: only the changed fields, with old and new values.
	if _, err := f.storage.UpdateBoardStatusContext(f.ctx, owner, board.ID, review.ID, task.StatusDraft{
		Name: strPtr("Design review"), Color: strPtr("#aa00ff"), IsInitial: boolPtr(true),
	}); err != nil {
		t.Fatalf("update status: %v", err)
	}
	entries = f.boardActivity(board.ID)
	if len(entries) != 2 {
		t.Fatalf("activity after update = %d entries, want 2", len(entries))
	}
	updated := entries[1]
	oldValues, _ := updated.details["old"].(map[string]any)
	newValues, _ := updated.details["new"].(map[string]any)
	if updated.action != task.BoardActivityStatusUpdated || updated.details["status_id"] != float64(review.ID) ||
		updated.details["name"] != "Design review" ||
		len(oldValues) != 2 || oldValues["name"] != "Review" || oldValues["is_initial"] != false ||
		len(newValues) != 2 || newValues["name"] != "Design review" || newValues["is_initial"] != true {
		t.Errorf("update entry = %+v, want name and is_initial changes only", updated)
	}

	// An update that changes nothing still writes one entry, with no fields.
	if _, err := f.storage.UpdateBoardStatusContext(f.ctx, owner, board.ID, review.ID, task.StatusDraft{
		Color: strPtr("#aa00ff"),
	}); err != nil {
		t.Fatalf("no-op update: %v", err)
	}
	entries = f.boardActivity(board.ID)
	if len(entries) != 3 {
		t.Fatalf("activity after no-op update = %d entries, want 3", len(entries))
	}
	if oldValues, _ := entries[2].details["old"].(map[string]any); entries[2].action != task.BoardActivityStatusUpdated || len(oldValues) != 0 {
		t.Errorf("no-op update entry = %+v, want empty old values", entries[2])
	}

	// Reordered: the old and new column order.
	before := []int64{s[0].ID, s[1].ID, s[2].ID, review.ID}
	after := []int64{review.ID, s[2].ID, s[1].ID, s[0].ID}
	if _, err := f.storage.ReorderBoardStatusesContext(f.ctx, owner, board.ID, after); err != nil {
		t.Fatalf("reorder statuses: %v", err)
	}
	entries = f.boardActivity(board.ID)
	if len(entries) != 4 || entries[3].action != task.BoardActivityStatusesReordered {
		t.Fatalf("activity after reorder = %+v", entries)
	}
	assertIDs(t, "old order", jsonIDs(t, entries[3].details["old_order"]), before)
	assertIDs(t, "new order", jsonIDs(t, entries[3].details["new_order"]), after)

	// Deleted, with the target and the number of moved tasks.
	moving := f.saveTask(ownerID, board.ID, "history-move")
	if err := f.storage.MoveTaskForUserContext(f.ctx, ownerID, task.TaskMove{
		BoardID: board.ID, TaskID: moving.ID, StatusID: s[1].ID, TaskIDs: []int64{moving.ID},
	}); err != nil {
		t.Fatalf("move task: %v", err)
	}
	if err := f.storage.DeleteBoardStatusContext(f.ctx, owner, task.StatusDeletion{
		BoardID: board.ID, StatusID: s[1].ID, TargetStatusID: review.ID,
	}); err != nil {
		t.Fatalf("delete status with tasks: %v", err)
	}
	entries = f.boardActivity(board.ID)
	if len(entries) != 5 {
		t.Fatalf("activity after deletion = %d entries, want 5", len(entries))
	}
	deleted := entries[4]
	if deleted.action != task.BoardActivityStatusDeleted || deleted.details["status_id"] != float64(s[1].ID) ||
		deleted.details["name"] != s[1].Name || deleted.details["target_status_id"] != float64(review.ID) ||
		deleted.details["moved_tasks"] != float64(1) {
		t.Errorf("deletion entry = %+v", deleted)
	}

	// Deleting an empty status records no target.
	extra, err := f.storage.CreateBoardStatusContext(f.ctx, owner, board.ID, task.StatusDraft{
		Name: strPtr("Extra"), Color: strPtr("#123456"),
	})
	if err != nil {
		t.Fatalf("create extra status: %v", err)
	}
	if err := f.storage.DeleteBoardStatusContext(f.ctx, owner, task.StatusDeletion{BoardID: board.ID, StatusID: extra.ID}); err != nil {
		t.Fatalf("delete empty status: %v", err)
	}
	entries = f.boardActivity(board.ID)
	last := entries[len(entries)-1]
	if len(entries) != 7 || last.action != task.BoardActivityStatusDeleted {
		t.Fatalf("activity after deleting an empty status = %+v", entries)
	}
	if _, ok := last.details["target_status_id"]; ok {
		t.Errorf("empty status deletion entry = %+v, want no target", last)
	}
	if _, ok := last.details["moved_tasks"]; ok {
		t.Errorf("empty status deletion entry = %+v, want no moved tasks", last)
	}

	// Every change also queued exactly one event.
	if events := f.workflowEvents(board.ID); len(events) != len(entries) {
		t.Errorf("workflow events = %d, activity entries = %d; want one each per change", len(events), len(entries))
	}
}

func TestPostgresStorageBoardActivityColorFinalAndSameOrder(t *testing.T) {
	f := newStorageFixture(t)
	ownerID := f.createUser("history-details")
	owner := task.Actor{ID: ownerID}
	board := f.threeColumnBoard(ownerID, "History details")
	s := f.statuses(board.ID)

	// Color and the final flag: only those fields, with old and new values.
	if _, err := f.storage.UpdateBoardStatusContext(f.ctx, owner, board.ID, s[1].ID, task.StatusDraft{
		Color: strPtr("#0a0b0c"), IsFinal: boolPtr(true),
	}); err != nil {
		t.Fatalf("update color and final flag: %v", err)
	}
	entries := f.boardActivity(board.ID)
	if len(entries) != 1 || entries[0].action != task.BoardActivityStatusUpdated {
		t.Fatalf("activity after update = %+v, want one update", entries)
	}
	oldValues, _ := entries[0].details["old"].(map[string]any)
	newValues, _ := entries[0].details["new"].(map[string]any)
	if entries[0].details["status_id"] != float64(s[1].ID) || entries[0].details["name"] != s[1].Name ||
		len(oldValues) != 2 || oldValues["color"] != s[1].Color || oldValues["is_final"] != false ||
		len(newValues) != 2 || newValues["color"] != "#0a0b0c" || newValues["is_final"] != true {
		t.Errorf("update entry = %+v, want color and is_final changes only", entries[0])
	}

	// A reorder to the current order is still recorded, once, with equal
	// old and new orders.
	same := []int64{s[0].ID, s[1].ID, s[2].ID}
	if _, err := f.storage.ReorderBoardStatusesContext(f.ctx, owner, board.ID, same); err != nil {
		t.Fatalf("reorder to the same order: %v", err)
	}
	entries = f.boardActivity(board.ID)
	if len(entries) != 2 || entries[1].action != task.BoardActivityStatusesReordered {
		t.Fatalf("activity after same-order reorder = %+v, want two entries", entries)
	}
	assertIDs(t, "old order", jsonIDs(t, entries[1].details["old_order"]), same)
	assertIDs(t, "new order", jsonIDs(t, entries[1].details["new_order"]), same)
	if events := f.workflowEvents(board.ID); len(events) != 2 {
		t.Errorf("workflow events = %v, want two", events)
	}
}

func TestPostgresStorageListBoardActivity(t *testing.T) {
	f := newStorageFixture(t)
	ownerID := f.createUser("activity-owner")
	owner := task.Actor{ID: ownerID}
	board := f.createBoard(ownerID, "Activity board")
	editorID, viewerID, strangerID, adminID := f.createUser("activity-editor"), f.createUser("activity-viewer"),
		f.createUser("activity-stranger"), f.createUser("activity-admin")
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

	var created []int64
	for _, name := range []string{"First", "Second", "Third"} {
		status, err := f.storage.CreateBoardStatusContext(f.ctx, owner, board.ID, task.StatusDraft{
			Name: strPtr(name), Color: strPtr("#336699"),
		})
		if err != nil {
			t.Fatalf("create status %s: %v", name, err)
		}
		created = append(created, status.ID)
	}

	// Every member and an administrator read the history, newest first.
	admin := task.Actor{ID: adminID, Admin: true}
	for name, actor := range map[string]task.Actor{
		"owner":  owner,
		"editor": {ID: editorID},
		"viewer": {ID: viewerID},
		"admin":  admin,
	} {
		items, total, err := f.storage.ListBoardActivityContext(f.ctx, actor, board.ID, 2, 0)
		if err != nil {
			t.Fatalf("%s listing activity: %v", name, err)
		}
		if total != 3 || len(items) != 2 {
			t.Fatalf("%s: %d items of %d, want 2 of 3", name, len(items), total)
		}
		if items[0].Details["name"] != "Third" || items[1].Details["name"] != "Second" {
			t.Errorf("%s: page = %+v, want newest first", name, items)
		}
		first := items[0]
		if first.BoardID != board.ID || first.Action != task.BoardActivityStatusCreated ||
			first.ActorID == nil || *first.ActorID != ownerID || first.ActorName != "activity-owner" || first.CreatedAt.IsZero() {
			t.Errorf("%s: entry = %+v", name, first)
		}
	}
	items, total, err := f.storage.ListBoardActivityContext(f.ctx, owner, board.ID, 2, 2)
	if err != nil || total != 3 || len(items) != 1 || items[0].Details["status_id"] != float64(created[0]) {
		t.Fatalf("second page = %+v, %d, %v; want the oldest entry", items, total, err)
	}

	// A non-member does not learn that the board exists.
	if _, _, err := f.storage.ListBoardActivityContext(f.ctx, task.Actor{ID: strangerID}, board.ID, 20, 0); !errors.Is(err, task.ErrBoardNotFound) {
		t.Errorf("stranger listing activity error = %v, want ErrBoardNotFound", err)
	}
	if _, _, err := f.storage.ListBoardActivityContext(f.ctx, owner, board.ID, 0, 0); err == nil {
		t.Error("invalid page error = nil, want an error")
	}

	// After the board is deleted the history stays, for administrators only.
	if _, err := f.db.ExecContext(f.ctx, `DELETE FROM boards WHERE id = $1`, board.ID); err != nil {
		t.Fatalf("delete board: %v", err)
	}
	for name, actor := range map[string]task.Actor{"owner": owner, "viewer": {ID: viewerID}} {
		if _, _, err := f.storage.ListBoardActivityContext(f.ctx, actor, board.ID, 20, 0); !errors.Is(err, task.ErrBoardNotFound) {
			t.Errorf("%s listing activity of a deleted board error = %v, want ErrBoardNotFound", name, err)
		}
	}
	items, total, err = f.storage.ListBoardActivityContext(f.ctx, admin, board.ID, 20, 0)
	if err != nil || total != 3 || len(items) != 3 {
		t.Fatalf("admin listing activity of a deleted board = %d of %d, %v; want 3 of 3", len(items), total, err)
	}

	// A board that never existed is not found, for administrators too.
	if _, _, err := f.storage.ListBoardActivityContext(f.ctx, admin, 999999999, 20, 0); !errors.Is(err, task.ErrBoardNotFound) {
		t.Errorf("admin listing activity of an unknown board error = %v, want ErrBoardNotFound", err)
	}

	// A deleted actor stays in the history without a name.
	other := f.createBoard(ownerID, "Activity board 2")
	formerAdminID := f.createUser("activity-former-admin")
	if _, err := f.storage.CreateBoardStatusContext(f.ctx, task.Actor{ID: formerAdminID, Admin: true}, other.ID, task.StatusDraft{
		Name: strPtr("Audit"), Color: strPtr("#336699"),
	}); err != nil {
		t.Fatalf("admin creating a status: %v", err)
	}
	if _, err := f.db.ExecContext(f.ctx, `DELETE FROM users WHERE id = $1`, formerAdminID); err != nil {
		t.Fatalf("delete admin: %v", err)
	}
	items, _, err = f.storage.ListBoardActivityContext(f.ctx, owner, other.ID, 20, 0)
	if err != nil || len(items) != 1 || items[0].ActorID != nil || items[0].ActorName != "" {
		t.Fatalf("activity after the actor was deleted = %+v, %v; want an entry without an actor", items, err)
	}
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
