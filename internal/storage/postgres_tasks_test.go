package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/Arman9128/go-backend-engineering/internal/task"
)

// storageFixture is an isolated test schema with helpers for the tasks
// tests.
type storageFixture struct {
	t       *testing.T
	db      *sql.DB
	storage *PostgresStorage
	ctx     context.Context
}

func newStorageFixture(t *testing.T) *storageFixture {
	t.Helper()
	skipWithoutPostgres(t)

	db := newPostgresTestDB(t)
	return &storageFixture{t: t, db: db, storage: NewPostgresStorage(db), ctx: context.Background()}
}

func (f *storageFixture) createUser(label string) uuid.UUID {
	f.t.Helper()

	id := uuid.New()
	if _, err := f.db.ExecContext(f.ctx, `
		INSERT INTO users (id, email, name) VALUES ($1, $2, $3)
	`, id, fmt.Sprintf("%s-%s@example.com", label, id), label); err != nil {
		f.t.Fatalf("create user %s: %v", label, err)
	}
	return id
}

func (f *storageFixture) createBoard(userID uuid.UUID, name string) task.Board {
	f.t.Helper()

	board, err := f.storage.CreateBoardForUserContext(f.ctx, userID, name)
	if err != nil {
		f.t.Fatalf("create board %q: %v", name, err)
	}
	return board
}

// statuses returns the board's statuses in column order.
func (f *storageFixture) statuses(boardID int64) []task.BoardStatus {
	f.t.Helper()

	statuses, err := listBoardStatuses(f.ctx, f.db, boardID)
	if err != nil {
		f.t.Fatalf("list statuses of board %d: %v", boardID, err)
	}
	return statuses
}

// saveTask creates a task on the board; boardID 0 means the user's default
// board.
func (f *storageFixture) saveTask(userID uuid.UUID, boardID int64, name string) *task.Task {
	f.t.Helper()

	created := &task.Task{UserID: &userID, BoardID: boardID, Name: name, Description: name + " description"}
	if err := f.storage.SaveForUserContext(f.ctx, created); err != nil {
		f.t.Fatalf("save task %q: %v", name, err)
	}
	return created
}

// eventPayload returns the payload of the task's only event of eventType.
func (f *storageFixture) eventPayload(taskID int64, eventType string) map[string]any {
	f.t.Helper()

	var payload []byte
	if err := f.db.QueryRowContext(f.ctx, `
		SELECT payload FROM outbox_events
		WHERE aggregate_type = 'task' AND aggregate_id = $1 AND event_type = $2
	`, taskID, eventType).Scan(&payload); err != nil {
		f.t.Fatalf("read %s event of task %d: %v", eventType, taskID, err)
	}

	var decoded map[string]any
	if err := json.Unmarshal(payload, &decoded); err != nil {
		f.t.Fatalf("decode %s event: %v", eventType, err)
	}
	return decoded
}

func TestPostgresStorageNewBoardsGetTemplateWorkflow(t *testing.T) {
	f := newStorageFixture(t)
	userID := f.createUser("template")

	board := f.createBoard(userID, "Template board")
	statuses := f.statuses(board.ID)

	want := []struct {
		name, category string
		initial        bool
	}{
		{"To Do", task.CategoryTodo, true},
		{"In Progress", task.CategoryInProgress, false},
		{"Done", task.CategoryDone, false},
	}
	if len(statuses) != len(want) {
		t.Fatalf("statuses = %+v, want %d", statuses, len(want))
	}
	for i, status := range statuses {
		if status.Name != want[i].name || status.Category != want[i].category ||
			status.IsInitial != want[i].initial || status.Position != i {
			t.Errorf("status %d = %+v, want %+v at position %d", i, status, want[i], i)
		}
	}

	// The default board created on demand gets the same workflow.
	defaultTask := f.saveTask(userID, 0, "default board task")
	if got := len(f.statuses(defaultTask.BoardID)); got != len(want) {
		t.Errorf("default board statuses = %d, want %d", got, len(want))
	}
}

func TestPostgresStorageSaveTaskInInitialStatus(t *testing.T) {
	f := newStorageFixture(t)
	userID := f.createUser("save")

	first := f.saveTask(userID, 0, "first")
	if first.ID <= 0 || first.BoardID <= 0 || first.CreatedAt.IsZero() {
		t.Fatalf("saved task = %+v, want generated ID, board and creation time", first)
	}
	statuses := f.statuses(first.BoardID)
	initial := statuses[0]
	if first.Status.ID != initial.ID || first.Status.Name != "To Do" || first.Status.Category != task.CategoryTodo {
		t.Fatalf("task status = %+v, want the initial status %+v", first.Status, initial)
	}

	second := f.saveTask(userID, first.BoardID, "second")
	if second.Position != first.Position+1 {
		t.Errorf("second task position = %d, want %d", second.Position, first.Position+1)
	}

	// task.created carries the status for the worker and live clients.
	payload := f.eventPayload(first.ID, "task.created")
	status, _ := payload["status"].(map[string]any)
	if payload["status_id"] != float64(initial.ID) || status["name"] != "To Do" ||
		payload["board_id"] != float64(first.BoardID) || payload["user_id"] != userID.String() {
		t.Errorf("task.created payload = %v", payload)
	}

	// After another status becomes initial, new tasks start there.
	inProgress := statuses[1]
	makeInitial := true
	if _, err := f.storage.UpdateBoardStatusContext(f.ctx, task.Actor{ID: userID}, first.BoardID, inProgress.ID, task.StatusDraft{IsInitial: &makeInitial}); err != nil {
		t.Fatalf("make status initial: %v", err)
	}
	third := f.saveTask(userID, first.BoardID, "third")
	if third.Status.ID != inProgress.ID || third.Position != 0 {
		t.Errorf("third task status = %+v at %d, want %q at 0", third.Status, third.Position, inProgress.Name)
	}

	activities, _, err := f.storage.ListActivityForAdminContext(f.ctx, first.ID, 20, 0)
	if err != nil || len(activities) != 1 || activities[0].Action != task.ActivityCreated ||
		activities[0].Details["status"] != "To Do" {
		t.Errorf("creation activity = %+v, %v", activities, err)
	}
}

func TestPostgresStorageSaveTaskInSelectedBoard(t *testing.T) {
	f := newStorageFixture(t)
	userA, userB := f.createUser("owner"), f.createUser("stranger")
	board := f.createBoard(userA, "User A board")

	saved := f.saveTask(userA, board.ID, "task-in-selected-board")
	if saved.BoardID != board.ID {
		t.Errorf("task board = %d, want %d", saved.BoardID, board.ID)
	}

	foreign := &task.Task{UserID: &userB, BoardID: board.ID, Name: "task-in-foreign-board"}
	if err := f.storage.SaveForUserContext(f.ctx, foreign); !errors.Is(err, task.ErrBoardNotFound) {
		t.Fatalf("save in a foreign board error = %v, want ErrBoardNotFound", err)
	}

	var count int
	if err := f.db.QueryRowContext(f.ctx, `SELECT COUNT(*) FROM tasks WHERE name = $1`, foreign.Name).Scan(&count); err != nil {
		t.Fatalf("count rejected task: %v", err)
	}
	if count != 0 {
		t.Errorf("foreign-board task count = %d, want 0", count)
	}
}

func TestPostgresStorageMarkTaskProcessed(t *testing.T) {
	f := newStorageFixture(t)
	userID := f.createUser("processed")
	created := f.saveTask(userID, 0, "processed task")

	if err := f.storage.MarkTaskProcessedContext(f.ctx, created.ID); err != nil {
		t.Fatalf("mark processed: %v", err)
	}
	processed, err := f.storage.GetByIDContext(f.ctx, created.ID)
	if err != nil {
		t.Fatalf("get processed task: %v", err)
	}
	if processed.ProcessedAt == nil {
		t.Fatal("processed_at was not set")
	}
	if processed.Status != created.Status {
		t.Errorf("status after processing = %+v, want unchanged %+v", processed.Status, created.Status)
	}

	// Marking again is a no-op that keeps the first timestamp, also when
	// many workers race on the same task.
	var wg sync.WaitGroup
	errs := make(chan error, 20)
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- f.storage.MarkTaskProcessedContext(f.ctx, created.ID)
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("repeated mark processed: %v", err)
		}
	}
	again, err := f.storage.GetByIDContext(f.ctx, created.ID)
	if err != nil || again.ProcessedAt == nil || !again.ProcessedAt.Equal(*processed.ProcessedAt) {
		t.Errorf("processed_at after repeats = %v, want %v (%v)", again.ProcessedAt, processed.ProcessedAt, err)
	}

	var events int
	if err := f.db.QueryRowContext(f.ctx, `
		SELECT COUNT(*) FROM outbox_events WHERE aggregate_id = $1 AND event_type <> 'task.created'
	`, created.ID).Scan(&events); err != nil || events != 0 {
		t.Errorf("processing wrote %d events (%v), want none", events, err)
	}

	if err := f.storage.MarkTaskProcessedContext(f.ctx, 9223372036854775807); !errors.Is(err, task.ErrNotFound) {
		t.Errorf("mark missing task error = %v, want ErrNotFound", err)
	}
}

func TestPostgresStorageTaskReadsAndLists(t *testing.T) {
	f := newStorageFixture(t)
	userA, userB := f.createUser("reader-a"), f.createUser("reader-b")
	a1 := f.saveTask(userA, 0, "a1")
	a2 := f.saveTask(userA, 0, "a2")
	b1 := f.saveTask(userB, 0, "b1")

	found, err := f.storage.GetByIDForUserContext(f.ctx, userA, a1.ID)
	if err != nil {
		t.Fatalf("owner reading own task: %v", err)
	}
	if found.UserID == nil || *found.UserID != userA || found.Description != a1.Description ||
		found.Status.Name != "To Do" || found.BoardID != a1.BoardID {
		t.Errorf("found task = %+v", found)
	}
	if _, err := f.storage.GetByIDForUserContext(f.ctx, userB, a1.ID); !errors.Is(err, task.ErrNotFound) {
		t.Errorf("foreign read error = %v, want ErrNotFound", err)
	}
	if _, err := f.storage.GetByIDForAdminContext(f.ctx, a1.ID); err != nil {
		t.Errorf("admin read: %v", err)
	}

	items, total, err := f.storage.ListForUserContext(f.ctx, userA, 100, 0)
	if err != nil {
		t.Fatalf("list user tasks: %v", err)
	}
	if total != 2 || len(items) != 2 || items[0].ID != a2.ID || items[1].ID != a1.ID {
		t.Fatalf("user list = %d items (total %d), want a2 then a1", len(items), total)
	}
	for _, item := range items {
		if item.Status.ID <= 0 || item.Status.Name == "" {
			t.Errorf("listed task %d has no status: %+v", item.ID, item.Status)
		}
	}

	page, pageTotal, err := f.storage.ListForUserContext(f.ctx, userA, 1, 1)
	if err != nil || pageTotal != 2 || len(page) != 1 || page[0].ID != a1.ID {
		t.Errorf("second page = %+v (total %d, %v), want a1", page, pageTotal, err)
	}

	adminItems, adminTotal, err := f.storage.ListForAdminContext(f.ctx, 100, 0)
	if err != nil || adminTotal != 3 || len(adminItems) != 3 {
		t.Fatalf("admin list = %d items (total %d, %v), want 3", len(adminItems), adminTotal, err)
	}

	boardItems, boardTotal, err := f.storage.ListTasksForUserBoardContext(f.ctx, userB, b1.BoardID, 20, 0)
	if err != nil || boardTotal != 1 || boardItems[0].ID != b1.ID {
		t.Errorf("board list = %+v (total %d, %v), want b1", boardItems, boardTotal, err)
	}
}

func TestPostgresStorageTaskCRUD(t *testing.T) {
	f := newStorageFixture(t)
	owner, stranger := f.createUser("crud-owner"), f.createUser("crud-stranger")
	admin := f.createUser("crud-admin")
	created := f.saveTask(owner, 0, "crud task")
	done := f.statuses(created.BoardID)[2]

	// Tasks can be edited in any status.
	if err := f.storage.MoveTaskForUserContext(f.ctx, owner, task.TaskMove{
		BoardID: created.BoardID, TaskID: created.ID, StatusID: done.ID, TaskIDs: []int64{created.ID},
	}); err != nil {
		t.Fatalf("move task to done: %v", err)
	}
	if err := f.storage.UpdateForUserContext(f.ctx, owner, created.ID, "renamed", "new description"); err != nil {
		t.Fatalf("update finished task: %v", err)
	}
	if err := f.storage.UpdateForUserContext(f.ctx, stranger, created.ID, "hijacked", ""); !errors.Is(err, task.ErrNotFound) {
		t.Errorf("foreign update error = %v, want ErrNotFound", err)
	}

	updated, err := f.storage.GetByIDContext(f.ctx, created.ID)
	if err != nil || updated.Name != "renamed" || updated.Description != "new description" {
		t.Fatalf("updated task = %+v, %v", updated, err)
	}
	payload := f.eventPayload(created.ID, "task.updated")
	if payload["board_id"] != float64(created.BoardID) || payload["name"] != "renamed" {
		t.Errorf("task.updated payload = %v", payload)
	}

	if err := f.storage.DeleteForUserContext(f.ctx, stranger, created.ID); !errors.Is(err, task.ErrNotFound) {
		t.Errorf("foreign delete error = %v, want ErrNotFound", err)
	}
	if err := f.storage.DeleteForAdminActorContext(f.ctx, admin, created.ID); err != nil {
		t.Fatalf("admin delete: %v", err)
	}
	if _, err := f.storage.GetByIDContext(f.ctx, created.ID); !errors.Is(err, task.ErrNotFound) {
		t.Errorf("get deleted task error = %v, want ErrNotFound", err)
	}

	activities, total, err := f.storage.ListActivityForAdminContext(f.ctx, created.ID, 20, 0)
	if err != nil || total != 4 {
		t.Fatalf("activity count = %d (%v), want created, moved, updated and deleted", total, err)
	}
	deleted := activities[0]
	if deleted.Action != task.ActivityDeleted || deleted.ActorID == nil || *deleted.ActorID != admin ||
		deleted.Details["status"] != "Done" {
		t.Errorf("deletion activity = %+v", deleted)
	}
	deletedPayload := f.eventPayload(created.ID, "task.deleted")
	if deletedPayload["board_id"] != float64(created.BoardID) || deletedPayload["user_id"] != owner.String() {
		t.Errorf("task.deleted payload = %v", deletedPayload)
	}
}

func TestPostgresStorageReorderTasks(t *testing.T) {
	f := newStorageFixture(t)
	userID := f.createUser("reorder")
	board := f.createBoard(userID, "Reorder board")
	statuses := f.statuses(board.ID)
	todo := statuses[0].ID

	tasks := make([]*task.Task, 3)
	for i := range tasks {
		tasks[i] = f.saveTask(userID, board.ID, fmt.Sprintf("reorder-%d", i))
	}

	column := func() []int64 {
		t.Helper()
		ids, err := lockColumnTaskIDsForTest(f, todo)
		if err != nil {
			t.Fatalf("read column: %v", err)
		}
		return ids
	}

	ordered := []int64{tasks[2].ID, tasks[0].ID, tasks[1].ID}
	if err := f.storage.ReorderTasksForUserContext(f.ctx, userID, board.ID, todo, ordered); err != nil {
		t.Fatalf("reorder: %v", err)
	}
	assertIDs(t, "column", column(), ordered)

	for name, ids := range map[string][]int64{
		"duplicate ID":    {tasks[2].ID, tasks[2].ID, tasks[1].ID},
		"incomplete list": {tasks[2].ID, tasks[0].ID},
		"unknown ID":      {tasks[2].ID, tasks[0].ID, 999999999},
	} {
		if err := f.storage.ReorderTasksForUserContext(f.ctx, userID, board.ID, todo, ids); err == nil {
			t.Errorf("%s: expected reorder to fail", name)
		}
		assertIDs(t, "column after "+name, column(), ordered)
	}

	// A status of another board is not a column of this one.
	other := f.createBoard(userID, "Other board")
	if err := f.storage.ReorderTasksForUserContext(f.ctx, userID, board.ID, f.statuses(other.ID)[0].ID, []int64{}); !errors.Is(err, task.ErrStatusNotFound) {
		t.Errorf("reorder with a foreign status error = %v, want ErrStatusNotFound", err)
	}

	stranger := f.createUser("reorder-stranger")
	if err := f.storage.ReorderTasksForUserContext(f.ctx, stranger, board.ID, todo, ordered); !errors.Is(err, task.ErrBoardNotFound) {
		t.Errorf("reorder by a stranger error = %v, want ErrBoardNotFound", err)
	}
}

// lockColumnTaskIDsForTest reads a column in display order outside a
// caller's transaction.
func lockColumnTaskIDsForTest(f *storageFixture, statusID int64) ([]int64, error) {
	tx, err := f.db.BeginTx(f.ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	return lockColumnTaskIDs(f.ctx, tx, statusID)
}
