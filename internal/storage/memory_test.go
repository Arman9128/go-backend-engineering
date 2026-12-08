package storage

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Arman9128/go-backend-engineering/internal/task"
)

func TestSaveAndGetByID(t *testing.T) {
	storage := NewMemoryStorage()

	newTask := &task.Task{
		Name:   "send-email",
		Status: task.StatusPending,
	}

	if err := storage.Save(newTask); err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	savedTask, err := storage.GetByID(newTask.ID)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	if savedTask.Name != "send-email" {
		t.Errorf("expected send-email, got %s", savedTask.Name)
	}
}

func TestGetByIDNotFound(t *testing.T) {
	storage := NewMemoryStorage()

	foundTask, err := storage.GetByID(999)

	if err == nil {
		t.Fatal("expected error for missing task")
	}

	if foundTask.ID != 0 || foundTask.Name != "" || foundTask.Status != "" || !foundTask.CreatedAt.IsZero() || foundTask.Tags != nil {
		t.Error("expected zero-value task")
	}
}

func TestConcurrentSave(t *testing.T) {
	storage := NewMemoryStorage()

	const count = 100

	var wg sync.WaitGroup

	for i := 0; i < count; i++ {
		wg.Add(1)

		go func() {
			defer wg.Done()

			newTask := &task.Task{
				Name:   "background-task",
				Status: task.StatusPending,
			}

			if err := storage.Save(newTask); err != nil {
				t.Errorf("unexpected save error: %v", err)
			}
		}()
	}

	wg.Wait()

	storage.mu.RLock()
	defer storage.mu.RUnlock()

	if len(storage.tasks) != count {
		t.Errorf("expected %d tasks, got %d", count, len(storage.tasks))
	}
}

func TestConcurrentSaveAndGetByID(t *testing.T) {
	storage := NewMemoryStorage()

	// Create a task that readers will access.
	initialTask := &task.Task{
		Name:   "initial-task",
		Status: task.StatusPending,
	}

	if err := storage.Save(initialTask); err != nil {
		t.Fatalf("failed to save initial task: %v", err)
	}

	const (
		readerCount    = 10
		writerCount    = 100
		readsPerWorker = 1000
	)

	var wg sync.WaitGroup
	start := make(chan struct{})

	// Start concurrent readers.
	for i := 0; i < readerCount; i++ {
		wg.Add(1)

		go func() {
			defer wg.Done()
			<-start

			for j := 0; j < readsPerWorker; j++ {
				foundTask, err := storage.GetByID(initialTask.ID)
				if err != nil {
					t.Errorf("unexpected read error: %v", err)
					return
				}

				if foundTask.Name != "initial-task" {
					t.Errorf("expected initial-task, got %s", foundTask.Name)
					return
				}
			}
		}()
	}

	// Start concurrent writers.
	for i := 0; i < writerCount; i++ {
		wg.Add(1)

		go func() {
			defer wg.Done()
			<-start

			newTask := &task.Task{
				Name:   "background-task",
				Status: task.StatusPending,
			}

			if err := storage.Save(newTask); err != nil {
				t.Errorf("unexpected save error: %v", err)
			}
		}()
	}

	// Release all goroutines simultaneously.
	close(start)

	wg.Wait()
}

func TestSaveStoresIndependentCopy(t *testing.T) {
	storage := NewMemoryStorage()

	newTask := &task.Task{
		Name:   "send-email",
		Status: task.StatusPending,
	}

	if err := storage.Save(newTask); err != nil {
		t.Fatalf("unexpected save error: %v", err)
	}

	newTask.Name = "modified-task"

	savedTask, err := storage.GetByID(newTask.ID)
	if err != nil {
		t.Fatalf("unexpected get error: %v", err)
	}

	if savedTask.Name != "send-email" {
		t.Errorf("expected send-email, got %s", savedTask.Name)
	}
}

func TestSaveStoresIndependentTags(t *testing.T) {
	storage := NewMemoryStorage()

	newTask := &task.Task{
		Name:   "send-email",
		Status: task.StatusPending,
		Tags:   []string{"email", "notification"},
	}

	if err := storage.Save(newTask); err != nil {
		t.Fatalf("unexpected save error: %v", err)
	}

	newTask.Tags[0] = "modified"

	savedTask, err := storage.GetByID(newTask.ID)
	if err != nil {
		t.Fatalf("unexpected get error: %v", err)
	}

	if savedTask.Tags[0] != "email" {
		t.Errorf("expected email, got %s", savedTask.Tags[0])
	}
}

func TestGetByIDReturnsIndependentTags(t *testing.T) {
	storage := NewMemoryStorage()

	newTask := &task.Task{
		Name:   "send-email",
		Status: task.StatusPending,
		Tags:   []string{"email", "notification"},
	}

	if err := storage.Save(newTask); err != nil {
		t.Fatalf("unexpected save error: %v", err)
	}

	foundTask, err := storage.GetByID(newTask.ID)
	if err != nil {
		t.Fatalf("unexpected get error: %v", err)
	}

	foundTask.Tags[0] = "modified"

	storedTask, err := storage.GetByID(newTask.ID)
	if err != nil {
		t.Fatalf("unexpected second get error: %v", err)
	}

	if storedTask.Tags[0] != "email" {
		t.Errorf("expected email, got %s", storedTask.Tags[0])
	}
}

func TestUpdateStatus(t *testing.T) {
	storage := NewMemoryStorage()

	newTask := &task.Task{
		Name:   "send-email",
		Status: task.StatusPending,
	}

	if err := storage.Save(newTask); err != nil {
		t.Fatalf("unexpected save error: %v", err)
	}

	if err := storage.UpdateStatus(newTask.ID, task.StatusProcessing); err != nil {
		t.Fatalf("unexpected update error: %v", err)
	}

	updatedTask, err := storage.GetByID(newTask.ID)
	if err != nil {
		t.Fatalf("unexpected get error: %v", err)
	}

	if updatedTask.Status != task.StatusProcessing {
		t.Errorf("expected status %s, got %s",
			task.StatusProcessing, updatedTask.Status)
	}
}

func TestUpdateStatusNotFound(t *testing.T) {
	storage := NewMemoryStorage()

	err := storage.UpdateStatus(999, task.StatusProcessing)

	if err == nil {
		t.Fatal("expected error for missing task")
	}
}

func TestUpdateStatusInvalidStatus(t *testing.T) {
	storage := NewMemoryStorage()

	newTask := &task.Task{
		Name:   "send-email",
		Status: task.StatusPending,
	}

	if err := storage.Save(newTask); err != nil {
		t.Fatalf("unexpected save error: %v", err)
	}

	err := storage.UpdateStatus(newTask.ID, "unknown")

	if err == nil {
		t.Fatal("expected error for invalid status")
	}

	storedTask, err := storage.GetByID(newTask.ID)
	if err != nil {
		t.Fatalf("unexpected get error: %v", err)
	}

	if storedTask.Status != task.StatusPending {
		t.Errorf("expected status to remain pending, got %s", storedTask.Status)
	}
}

func TestMemoryStorageCompleteTaskContext(t *testing.T) {
	storage := NewMemoryStorage()

	newTask := &task.Task{
		Name:   "send-email",
		Status: task.StatusPending,
	}

	if err := storage.Save(newTask); err != nil {
		t.Fatalf("unexpected save error: %v", err)
	}

	ctx := context.Background()

	if err := storage.CompleteTaskContext(ctx, newTask.ID); err != nil {
		t.Fatalf("unexpected completion error: %v", err)
	}

	completedTask, err := storage.GetByID(newTask.ID)
	if err != nil {
		t.Fatalf("unexpected get error: %v", err)
	}

	if completedTask.Status != task.StatusCompleted {
		t.Fatalf("status = %q, want %q", completedTask.Status, task.StatusCompleted)
	}

	if err := storage.CompleteTaskContext(ctx, newTask.ID); err != nil {
		t.Fatalf("repeated completion should succeed, got: %v", err)
	}
}

func TestMemoryStorageCompleteTaskContextInvalidTransition(t *testing.T) {
	storage := NewMemoryStorage()

	newTask := &task.Task{
		Name:   "send-email",
		Status: task.StatusProcessing,
	}

	if err := storage.Save(newTask); err != nil {
		t.Fatalf("unexpected save error: %v", err)
	}

	err := storage.CompleteTaskContext(context.Background(), newTask.ID)
	if !errors.Is(err, task.ErrInvalidTransition) {
		t.Fatalf("error = %v, want %v", err, task.ErrInvalidTransition)
	}
}

func TestMemoryStorageCompleteTaskContextNotFound(t *testing.T) {
	storage := NewMemoryStorage()

	err := storage.CompleteTaskContext(context.Background(), 999)
	if !errors.Is(err, task.ErrNotFound) {
		t.Fatalf("error = %v, want %v", err, task.ErrNotFound)
	}
}

func TestMemoryStorageCompleteTaskContextCanceled(t *testing.T) {
	storage := NewMemoryStorage()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := storage.CompleteTaskContext(ctx, 1)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want %v", err, context.Canceled)
	}
}

func TestMemoryStorageTaskOwnership(t *testing.T) {
	storage := NewMemoryStorage()
	ctx := context.Background()

	userA := uuid.New()
	userB := uuid.New()

	userTask := &task.Task{
		UserID: &userA,
		Name:   "user-a-task",
		Status: task.StatusPending,
	}

	if err := storage.SaveForUserContext(ctx, userTask); err != nil {
		t.Fatalf("save user task: %v", err)
	}

	internalTask := &task.Task{
		Name:   "internal-task",
		Status: task.StatusPending,
	}

	if err := storage.Save(internalTask); err != nil {
		t.Fatalf("save internal task: %v", err)
	}

	// The owner can read their task.
	foundTask, err := storage.GetByIDForUserContext(ctx, userA, userTask.ID)
	if err != nil {
		t.Fatalf("owner should read their task: %v", err)
	}
	if foundTask.UserID == nil || *foundTask.UserID != userA {
		t.Fatal("returned task has an incorrect owner")
	}

	// Another user cannot read the task.
	_, err = storage.GetByIDForUserContext(ctx, userB, userTask.ID)
	if !errors.Is(err, task.ErrNotFound) {
		t.Fatalf("other user read error = %v, want %v", err, task.ErrNotFound)
	}

	// A user cannot read an internal task without an owner.
	_, err = storage.GetByIDForUserContext(ctx, userA, internalTask.ID)
	if !errors.Is(err, task.ErrNotFound) {
		t.Fatalf("internal task read error = %v, want %v", err, task.ErrNotFound)
	}

	// An administrator can read both user and internal tasks.
	if _, err := storage.GetByIDForAdminContext(ctx, userTask.ID); err != nil {
		t.Fatalf("admin should read user task: %v", err)
	}
	if _, err := storage.GetByIDForAdminContext(ctx, internalTask.ID); err != nil {
		t.Fatalf("admin should read internal task: %v", err)
	}

	// The owner can update their task.
	if err := storage.UpdateStatusForUserContext(
		ctx, userA, userTask.ID, task.StatusProcessing,
	); err != nil {
		t.Fatalf("owner should update their task: %v", err)
	}

	// Another user cannot update the task.
	err = storage.UpdateStatusForUserContext(
		ctx, userB, userTask.ID, task.StatusCompleted,
	)
	if !errors.Is(err, task.ErrNotFound) {
		t.Fatalf("other user update error = %v, want %v", err, task.ErrNotFound)
	}

	foundTask, err = storage.GetByIDForAdminContext(ctx, userTask.ID)
	if err != nil {
		t.Fatalf("admin read after update: %v", err)
	}
	if foundTask.Status != task.StatusProcessing {
		t.Fatalf("status = %q, want %q", foundTask.Status, task.StatusProcessing)
	}

	// An administrator can update an internal task.
	if err := storage.UpdateStatusForAdminContext(
		ctx, internalTask.ID, task.StatusCompleted,
	); err != nil {
		t.Fatalf("admin should update internal task: %v", err)
	}

	foundTask, err = storage.GetByIDForAdminContext(ctx, internalTask.ID)
	if err != nil {
		t.Fatalf("admin read internal task after update: %v", err)
	}
	if foundTask.Status != task.StatusCompleted {
		t.Fatalf("internal task status = %q, want %q",
			foundTask.Status, task.StatusCompleted)
	}
}

func TestMemoryStorageSaveTaskInSelectedBoard(t *testing.T) {
	storage := NewMemoryStorage()
	ctx := context.Background()

	userA := uuid.New()
	userB := uuid.New()

	boardA, err := storage.CreateBoardForUserContext(ctx, userA, "User A board")
	if err != nil {
		t.Fatalf("create user A board: %v", err)
	}
	_, err = storage.CreateBoardForUserContext(ctx, userB, "User B board")
	if err != nil {
		t.Fatalf("create user B board: %v", err)
	}

	selectedTask := &task.Task{
		UserID:  &userA,
		BoardID: &boardA.ID,
		Name:    "task-in-selected-board",
		Status:  task.StatusPending,
	}
	if err := storage.SaveForUserContext(ctx, selectedTask); err != nil {
		t.Fatalf("save task in selected board: %v", err)
	}

	foundTask, err := storage.GetByIDForUserContext(ctx, userA, selectedTask.ID)
	if err != nil {
		t.Fatalf("get task from selected board: %v", err)
	}
	if foundTask.BoardID == nil || *foundTask.BoardID != boardA.ID {
		t.Errorf("task BoardID = %v, want %d", foundTask.BoardID, boardA.ID)
	}

	foreignTask := &task.Task{
		UserID:  &userB,
		BoardID: &boardA.ID,
		Name:    "task-in-foreign-board",
		Status:  task.StatusPending,
	}
	if err := storage.SaveForUserContext(ctx, foreignTask); !errors.Is(err, task.ErrBoardNotFound) {
		t.Fatalf("save task in another user's board error = %v, want %v", err, task.ErrBoardNotFound)
	}

	if _, err := storage.GetByIDForAdminContext(ctx, foreignTask.ID); !errors.Is(err, task.ErrNotFound) {
		t.Errorf("get rejected task error = %v, want %v", err, task.ErrNotFound)
	}
}

func TestMemoryStorageSaveForUserContextRejectsInvalidOwner(t *testing.T) {
	storage := NewMemoryStorage()
	ctx := context.Background()

	if err := storage.SaveForUserContext(ctx, nil); err == nil {
		t.Fatal("expected error for nil task")
	}

	newTask := &task.Task{
		Name:   "task-without-owner",
		Status: task.StatusPending,
	}

	if err := storage.SaveForUserContext(ctx, newTask); err == nil {
		t.Fatal("expected error for task without owner")
	}

	zeroUserID := uuid.Nil
	newTask.UserID = &zeroUserID

	if err := storage.SaveForUserContext(ctx, newTask); err == nil {
		t.Fatal("expected error for zero user ID")
	}
}

func TestMemoryStorageListTasks(t *testing.T) {
	storage := NewMemoryStorage()
	ctx := context.Background()

	userA := uuid.New()
	userB := uuid.New()
	baseTime := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

	tasks := []*task.Task{
		{
			UserID:    &userA,
			Name:      "user-a-old",
			Status:    task.StatusPending,
			CreatedAt: baseTime,
			Tags:      []string{"old"},
		},
		{
			UserID:    &userB,
			Name:      "user-b-task",
			Status:    task.StatusPending,
			CreatedAt: baseTime.Add(time.Hour),
		},
		{
			Name:      "internal-task",
			Status:    task.StatusPending,
			CreatedAt: baseTime.Add(2 * time.Hour),
		},
		{
			UserID:    &userA,
			Name:      "user-a-newer",
			Status:    task.StatusPending,
			CreatedAt: baseTime.Add(2 * time.Hour),
			Tags:      []string{"newer"},
		},
		{
			UserID:    &userA,
			Name:      "user-a-newest",
			Status:    task.StatusPending,
			CreatedAt: baseTime.Add(2 * time.Hour),
			Tags:      []string{"newest"},
		},
	}

	for _, newTask := range tasks {
		if err := storage.Save(newTask); err != nil {
			t.Fatalf("save task: %v", err)
		}
	}

	t.Run("user listing filters ownership and paginates", func(t *testing.T) {
		items, total, err := storage.ListForUserContext(ctx, userA, 2, 1)
		if err != nil {
			t.Fatalf("list user tasks: %v", err)
		}

		if total != 3 {
			t.Fatalf("total = %d, want 3", total)
		}
		if len(items) != 2 {
			t.Fatalf("items length = %d, want 2", len(items))
		}
		if items[0].ID != tasks[3].ID || items[1].ID != tasks[0].ID {
			t.Fatalf("unexpected page IDs: got [%d, %d], want [%d, %d]",
				items[0].ID, items[1].ID, tasks[3].ID, tasks[0].ID)
		}
		for _, item := range items {
			if item.UserID == nil || *item.UserID != userA {
				t.Fatalf("returned task %d has incorrect owner", item.ID)
			}
		}
	})

	t.Run("user listing returns empty page beyond total", func(t *testing.T) {
		items, total, err := storage.ListForUserContext(ctx, userA, 2, 10)
		if err != nil {
			t.Fatalf("list user tasks: %v", err)
		}
		if total != 3 {
			t.Fatalf("total = %d, want 3", total)
		}
		if len(items) != 0 {
			t.Fatalf("items length = %d, want 0", len(items))
		}
	})

	t.Run("admin listing includes all tasks", func(t *testing.T) {
		items, total, err := storage.ListForAdminContext(ctx, 10, 0)
		if err != nil {
			t.Fatalf("list admin tasks: %v", err)
		}

		if total != 5 {
			t.Fatalf("total = %d, want 5", total)
		}
		if len(items) != 5 {
			t.Fatalf("items length = %d, want 5", len(items))
		}

		expectedIDs := []int64{
			tasks[4].ID,
			tasks[3].ID,
			tasks[2].ID,
			tasks[1].ID,
			tasks[0].ID,
		}
		for i, item := range items {
			if item.ID != expectedIDs[i] {
				t.Errorf("items[%d].ID = %d, want %d", i, item.ID, expectedIDs[i])
			}
		}
	})

	t.Run("returned tasks do not expose internal data", func(t *testing.T) {
		items, _, err := storage.ListForUserContext(ctx, userA, 10, 0)
		if err != nil {
			t.Fatalf("list user tasks: %v", err)
		}

		items[0].Tags[0] = "modified"
		*items[0].UserID = userB

		found, err := storage.GetByIDContext(ctx, items[0].ID)
		if err != nil {
			t.Fatalf("get original task: %v", err)
		}
		if found.Tags[0] == "modified" {
			t.Fatal("modifying returned tags changed stored task")
		}
		if found.UserID == nil || *found.UserID != userA {
			t.Fatal("modifying returned owner changed stored task")
		}
	})
}

func TestMemoryStorageListTasksRejectsInvalidArguments(t *testing.T) {
	storage := NewMemoryStorage()
	ctx := context.Background()
	userID := uuid.New()

	tests := []struct {
		name   string
		userID uuid.UUID
		limit  int
		offset int
	}{
		{name: "zero user ID", userID: uuid.Nil, limit: 10},
		{name: "zero limit", userID: userID, limit: 0},
		{name: "negative limit", userID: userID, limit: -1},
		{name: "limit above maximum", userID: userID, limit: task.MaxTaskListLimit + 1},
		{name: "negative offset", userID: userID, limit: 10, offset: -1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, err := storage.ListForUserContext(ctx, tt.userID, tt.limit, tt.offset)
			if err == nil {
				t.Fatal("expected error for invalid arguments")
			}
		})
	}
}

func TestMemoryStorageListTasksCanceledContext(t *testing.T) {
	storage := NewMemoryStorage()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	userID := uuid.New()

	if _, _, err := storage.ListForUserContext(ctx, userID, 10, 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("user list error = %v, want %v", err, context.Canceled)
	}
	if _, _, err := storage.ListForAdminContext(ctx, 10, 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("admin list error = %v, want %v", err, context.Canceled)
	}
}

func TestMemoryStorageTaskCRUD(t *testing.T) {
	storage := NewMemoryStorage()
	ctx := context.Background()
	userA := uuid.New()
	userB := uuid.New()

	ownedTask := &task.Task{
		UserID:      &userA,
		Name:        "original",
		Description: "original description",
		Status:      task.StatusPending,
	}
	if err := storage.SaveForUserContext(ctx, ownedTask); err != nil {
		t.Fatalf("save owned task: %v", err)
	}

	internalTask := &task.Task{
		Name:   "internal",
		Status: task.StatusPending,
	}
	if err := storage.Save(internalTask); err != nil {
		t.Fatalf("save internal task: %v", err)
	}

	if err := storage.UpdateForUserContext(
		ctx, userA, ownedTask.ID, "updated", "updated description",
	); err != nil {
		t.Fatalf("owner update: %v", err)
	}

	found, err := storage.GetByID(ownedTask.ID)
	if err != nil {
		t.Fatalf("get updated task: %v", err)
	}
	if found.Name != "updated" || found.Description != "updated description" {
		t.Fatalf("updated task = %+v", found)
	}

	if err := storage.UpdateForUserContext(
		ctx, userB, ownedTask.ID, "unauthorized", "",
	); !errors.Is(err, task.ErrNotFound) {
		t.Fatalf("other user update error = %v, want %v", err, task.ErrNotFound)
	}

	if err := storage.UpdateForUserContext(
		ctx, userA, internalTask.ID, "unauthorized", "",
	); !errors.Is(err, task.ErrNotFound) {
		t.Fatalf("internal task update error = %v, want %v", err, task.ErrNotFound)
	}

	if err := storage.UpdateForAdminContext(
		ctx, internalTask.ID, "admin updated", "admin description",
	); err != nil {
		t.Fatalf("admin update internal task: %v", err)
	}

	if err := storage.UpdateForAdminContext(
		ctx, 999999, "missing", "",
	); !errors.Is(err, task.ErrNotFound) {
		t.Fatalf("missing update error = %v, want %v", err, task.ErrNotFound)
	}

	if err := storage.UpdateStatus(internalTask.ID, task.StatusProcessing); err != nil {
		t.Fatalf("change task status: %v", err)
	}
	if err := storage.UpdateForAdminContext(
		ctx, internalTask.ID, "invalid", "",
	); !errors.Is(err, task.ErrInvalidTransition) {
		t.Fatalf("non-pending update error = %v, want %v",
			err, task.ErrInvalidTransition)
	}

	if err := storage.DeleteForUserContext(ctx, userB, ownedTask.ID); !errors.Is(err, task.ErrNotFound) {
		t.Fatalf("other user delete error = %v, want %v", err, task.ErrNotFound)
	}

	if err := storage.DeleteForUserContext(ctx, userA, ownedTask.ID); err != nil {
		t.Fatalf("owner delete: %v", err)
	}
	if _, err := storage.GetByID(ownedTask.ID); !errors.Is(err, task.ErrNotFound) {
		t.Fatalf("get deleted task error = %v, want %v", err, task.ErrNotFound)
	}

	if err := storage.DeleteForAdminContext(ctx, internalTask.ID); err != nil {
		t.Fatalf("admin delete processing task: %v", err)
	}
	if _, err := storage.GetByID(internalTask.ID); !errors.Is(err, task.ErrNotFound) {
		t.Fatalf("get deleted processing task error = %v, want %v", err, task.ErrNotFound)
	}

	pendingTask := &task.Task{Name: "admin-delete", Status: task.StatusPending}
	if err := storage.Save(pendingTask); err != nil {
		t.Fatalf("save admin task: %v", err)
	}
	if err := storage.DeleteForAdminContext(ctx, pendingTask.ID); err != nil {
		t.Fatalf("admin delete: %v", err)
	}
	if _, err := storage.GetByID(pendingTask.ID); !errors.Is(err, task.ErrNotFound) {
		t.Fatalf("get admin-deleted task error = %v, want %v", err, task.ErrNotFound)
	}

	for _, status := range []string{
		task.StatusCompleted,
		task.StatusFailed,
		task.StatusRejected,
	} {
		t.Run("owner deletes "+string(status), func(t *testing.T) {
			owned := &task.Task{UserID: &userA, Name: "owner delete", Status: status}
			if err := storage.SaveForUserContext(ctx, owned); err != nil {
				t.Fatalf("save owner task: %v", err)
			}
			if err := storage.DeleteForUserContext(ctx, userA, owned.ID); err != nil {
				t.Fatalf("owner delete task with status %s: %v", status, err)
			}
			if _, err := storage.GetByID(owned.ID); !errors.Is(err, task.ErrNotFound) {
				t.Fatalf("get deleted owner task error = %v, want %v", err, task.ErrNotFound)
			}
		})

		t.Run("admin deletes "+string(status), func(t *testing.T) {
			internal := &task.Task{Name: "admin delete", Status: status}
			if err := storage.Save(internal); err != nil {
				t.Fatalf("save internal task: %v", err)
			}
			if err := storage.DeleteForAdminContext(ctx, internal.ID); err != nil {
				t.Fatalf("admin delete task with status %s: %v", status, err)
			}
			if _, err := storage.GetByID(internal.ID); !errors.Is(err, task.ErrNotFound) {
				t.Fatalf("get deleted internal task error = %v, want %v", err, task.ErrNotFound)
			}
		})
	}

	if err := storage.DeleteForAdminContext(ctx, 999999); !errors.Is(err, task.ErrNotFound) {
		t.Fatalf("missing delete error = %v, want %v", err, task.ErrNotFound)
	}

	canceledCtx, cancel := context.WithCancel(ctx)
	cancel()
	if err := storage.UpdateForAdminContext(canceledCtx, pendingTask.ID, "cancelled", ""); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled update error = %v, want %v", err, context.Canceled)
	}
	if err := storage.DeleteForAdminContext(canceledCtx, pendingTask.ID); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled delete error = %v, want %v", err, context.Canceled)
	}
}

func TestMemoryStorageTaskActivityLifecycle(t *testing.T) {
	storage := NewMemoryStorage()
	ctx := context.Background()
	ownerID := uuid.New()
	adminID := uuid.New()

	newTask := &task.Task{
		UserID:      &ownerID,
		Name:        "original",
		Description: "original description",
		Status:      task.StatusPending,
		Tags:        []string{"backend"},
	}
	if err := storage.SaveForUserContext(ctx, newTask); err != nil {
		t.Fatalf("save task: %v", err)
	}

	if err := storage.UpdateForAdminActorContext(
		ctx, adminID, newTask.ID, "updated", "updated description",
	); err != nil {
		t.Fatalf("admin update: %v", err)
	}

	if err := storage.UpdateStatusForAdminActorContext(
		ctx, adminID, newTask.ID, task.StatusProcessing,
	); err != nil {
		t.Fatalf("admin status update: %v", err)
	}

	if err := storage.DeleteForAdminActorContext(ctx, adminID, newTask.ID); err != nil {
		t.Fatalf("admin delete: %v", err)
	}

	userActivities, userTotal, err := storage.ListActivityForUserContext(
		ctx, ownerID, newTask.ID, 10, 0,
	)
	if err != nil {
		t.Fatalf("list user activity after deletion: %v", err)
	}
	if userTotal != 0 || len(userActivities) != 0 {
		t.Fatalf("user activity after deletion = %d items, total %d; want empty", len(userActivities), userTotal)
	}

	activities, total, err := storage.ListActivityForAdminContext(ctx, newTask.ID, 10, 0)
	if err != nil {
		t.Fatalf("list admin activity: %v", err)
	}
	if total != 4 || len(activities) != 4 {
		t.Fatalf("activity count = %d, len = %d, want 4", total, len(activities))
	}

	expectedActions := []string{
		task.ActivityDeleted,
		task.ActivityStatusChanged,
		task.ActivityUpdated,
		task.ActivityCreated,
	}
	for i, expected := range expectedActions {
		if activities[i].Action != expected {
			t.Errorf("activities[%d].Action = %q, want %q", i, activities[i].Action, expected)
		}
	}

	if activities[0].ActorID == nil || *activities[0].ActorID != adminID {
		t.Fatal("delete activity has incorrect actor")
	}
	if activities[1].ActorID == nil || *activities[1].ActorID != adminID {
		t.Fatal("status activity has incorrect actor")
	}
	if activities[2].ActorID == nil || *activities[2].ActorID != adminID {
		t.Fatal("update activity has incorrect actor")
	}
	if activities[3].ActorID == nil || *activities[3].ActorID != ownerID {
		t.Fatal("create activity has incorrect actor")
	}

	nameDetails, ok := activities[2].Details["name"].(map[string]any)
	if !ok {
		t.Fatalf("update name details have type %T, want map[string]any", activities[2].Details["name"])
	}
	if nameDetails["old"] != "original" || nameDetails["new"] != "updated" {
		t.Errorf("update name details = %v, want old=original and new=updated", nameDetails)
	}

	if activities[1].Details["old_status"] != task.StatusPending ||
		activities[1].Details["new_status"] != task.StatusProcessing {
		t.Errorf("status details = %v", activities[1].Details)
	}

	if activities[0].Details["name"] != "updated" ||
		activities[0].Details["description"] != "updated description" {
		t.Errorf("delete details = %v", activities[0].Details)
	}

	page, pageTotal, err := storage.ListActivityForAdminContext(ctx, newTask.ID, 2, 1)
	if err != nil {
		t.Fatalf("list activity page: %v", err)
	}
	if pageTotal != 4 || len(page) != 2 {
		t.Fatalf("page total = %d, len = %d, want 4 and 2", pageTotal, len(page))
	}
	if page[0].Action != task.ActivityStatusChanged || page[1].Action != task.ActivityUpdated {
		t.Fatalf("unexpected activity page: %q, %q", page[0].Action, page[1].Action)
	}

	nameDetails["old"] = "tampered"
	tags, ok := activities[3].Details["tags"].([]string)
	if !ok || len(tags) == 0 {
		t.Fatalf("created activity tags have unexpected type or are empty: %T", activities[3].Details["tags"])
	}
	tags[0] = "tampered"

	freshActivities, _, err := storage.ListActivityForAdminContext(ctx, newTask.ID, 10, 0)
	if err != nil {
		t.Fatalf("re-read activity after mutation: %v", err)
	}
	freshNameDetails := freshActivities[2].Details["name"].(map[string]any)
	if freshNameDetails["old"] != "original" {
		t.Errorf("stored nested name detail changed after mutation: %v", freshNameDetails["old"])
	}
	freshTags := freshActivities[3].Details["tags"].([]string)
	if freshTags[0] != "backend" {
		t.Errorf("stored activity tags changed after mutation: %v", freshTags)
	}
}

func TestMemoryStorageCompleteTaskActivityHasNoActor(t *testing.T) {
	storage := NewMemoryStorage()
	newTask := &task.Task{
		Name:   "worker-task",
		Status: task.StatusPending,
	}
	if err := storage.Save(newTask); err != nil {
		t.Fatalf("save task: %v", err)
	}

	if err := storage.CompleteTaskContext(context.Background(), newTask.ID); err != nil {
		t.Fatalf("complete task: %v", err)
	}

	activities, total, err := storage.ListActivityForAdminContext(
		context.Background(), newTask.ID, 10, 0,
	)
	if err != nil {
		t.Fatalf("list activity: %v", err)
	}
	if total != 2 || len(activities) != 2 {
		t.Fatalf("activity count = %d, len = %d, want 2", total, len(activities))
	}
	if activities[0].Action != task.ActivityStatusChanged {
		t.Fatalf("latest action = %q, want %q", activities[0].Action, task.ActivityStatusChanged)
	}
	if activities[0].ActorID != nil {
		t.Fatalf("worker activity actor = %v, want nil", activities[0].ActorID)
	}
	if activities[0].Details["old_status"] != task.StatusPending ||
		activities[0].Details["new_status"] != task.StatusCompleted {
		t.Errorf("worker activity details = %v", activities[0].Details)
	}
}

func TestMemoryStorageReorderTasksForUser(t *testing.T) {
	storage := NewMemoryStorage()
	ctx := context.Background()
	userID := uuid.New()

	board, err := storage.CreateBoardForUserContext(ctx, userID, "Test board")
	if err != nil {
		t.Fatalf("create board: %v", err)
	}

	var tasks []*task.Task
	for _, name := range []string{"first", "second", "third"} {
		newTask := &task.Task{
			UserID:  &userID,
			BoardID: &board.ID,
			Name:    name,
			Status:  task.StatusPending,
		}
		if err := storage.SaveForUserContext(ctx, newTask); err != nil {
			t.Fatalf("save task %q: %v", name, err)
		}
		tasks = append(tasks, newTask)
	}

	taskIDs := []int64{tasks[2].ID, tasks[0].ID, tasks[1].ID}
	if err := storage.ReorderTasksForUserContext(
		ctx, userID, board.ID, task.StatusPending, taskIDs,
	); err != nil {
		t.Fatalf("reorder tasks: %v", err)
	}

	for position, id := range taskIDs {
		foundTask, err := storage.GetByIDForUserContext(ctx, userID, id)
		if err != nil {
			t.Fatalf("get task %d: %v", id, err)
		}
		if foundTask.Position != int64(position) {
			t.Errorf("task %d position = %d, want %d",
				id, foundTask.Position, position)
		}
	}
}

func TestMemoryStorageReorderTasksForUserRejectsInvalidOrderWithoutChanges(t *testing.T) {
	storage := NewMemoryStorage()
	ctx := context.Background()
	userID := uuid.New()

	board, err := storage.CreateBoardForUserContext(ctx, userID, "Test board")
	if err != nil {
		t.Fatalf("create board: %v", err)
	}

	var tasks []*task.Task
	for _, name := range []string{"first", "second", "third"} {
		newTask := &task.Task{
			UserID:  &userID,
			BoardID: &board.ID,
			Name:    name,
			Status:  task.StatusPending,
		}
		if err := storage.SaveForUserContext(ctx, newTask); err != nil {
			t.Fatalf("save task %q: %v", name, err)
		}
		tasks = append(tasks, newTask)
	}

	invalidOrders := []struct {
		name string
		ids  []int64
	}{
		{
			name: "duplicate task ID",
			ids:  []int64{tasks[0].ID, tasks[0].ID, tasks[2].ID},
		},
		{
			name: "missing task ID",
			ids:  []int64{tasks[0].ID, tasks[1].ID},
		},
		{
			name: "foreign task ID",
			ids:  []int64{tasks[0].ID, tasks[1].ID, 999999},
		},
	}

	for _, testCase := range invalidOrders {
		t.Run(testCase.name, func(t *testing.T) {
			err := storage.ReorderTasksForUserContext(
				ctx, userID, board.ID, task.StatusPending, testCase.ids,
			)
			if err == nil {
				t.Fatal("expected reorder to fail")
			}

			for position, originalTask := range tasks {
				foundTask, err := storage.GetByIDForUserContext(
					ctx, userID, originalTask.ID,
				)
				if err != nil {
					t.Fatalf("get task %d: %v", originalTask.ID, err)
				}
				if foundTask.Position != int64(position) {
					t.Errorf("task %d position = %d, want unchanged position %d",
						originalTask.ID, foundTask.Position, position)
				}
			}
		})
	}
}

func TestMemoryStorageReorderTasksForUserRejectsForeignBoard(t *testing.T) {
	storage := NewMemoryStorage()
	ctx := context.Background()
	userA := uuid.New()
	userB := uuid.New()

	boardB, err := storage.CreateBoardForUserContext(ctx, userB, "User B board")
	if err != nil {
		t.Fatalf("create user B board: %v", err)
	}

	newTask := &task.Task{
		UserID:  &userB,
		BoardID: &boardB.ID,
		Name:    "user B task",
		Status:  task.StatusPending,
	}
	if err := storage.SaveForUserContext(ctx, newTask); err != nil {
		t.Fatalf("save user B task: %v", err)
	}

	err = storage.ReorderTasksForUserContext(
		ctx, userA, boardB.ID, task.StatusPending, []int64{newTask.ID},
	)
	if !errors.Is(err, task.ErrBoardNotFound) {
		t.Fatalf("reorder foreign board error = %v, want %v",
			err, task.ErrBoardNotFound)
	}

	foundTask, err := storage.GetByIDForUserContext(ctx, userB, newTask.ID)
	if err != nil {
		t.Fatalf("get user B task: %v", err)
	}
	if foundTask.Position != 0 {
		t.Errorf("task position = %d, want 0", foundTask.Position)
	}
}
