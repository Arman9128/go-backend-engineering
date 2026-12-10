package storage

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/Arman9128/go-backend-engineering/internal/task"
)

func TestMemoryStorageMoveTask(t *testing.T) {
	ctx := context.Background()
	storage := NewMemoryStorage()
	userID := uuid.New()

	board, err := storage.CreateBoardForUserContext(ctx, userID, "Memory move board")
	if err != nil {
		t.Fatalf("create board: %v", err)
	}

	tasks := make([]*task.Task, 3)
	for i := range tasks {
		tasks[i] = &task.Task{UserID: &userID, BoardID: &board.ID, Name: "task", Status: task.StatusPending}
		if err := storage.SaveForUserContext(ctx, tasks[i]); err != nil {
			t.Fatalf("save task %d: %v", i, err)
		}
	}
	first, second, third := tasks[0].ID, tasks[1].ID, tasks[2].ID

	column := func(status string) []int64 {
		storage.mu.RLock()
		defer storage.mu.RUnlock()
		return storage.columnTaskIDsLocked(board.ID, status, nil)
	}

	stale := task.TaskMove{BoardID: board.ID, TaskID: first, Status: task.StatusProcessing, TaskIDs: []int64{first, second}}
	if err := storage.MoveTaskForUserContext(ctx, userID, stale); !errors.Is(err, task.ErrOrderConflict) {
		t.Fatalf("stale move error = %v, want %v", err, task.ErrOrderConflict)
	}

	if err := storage.MoveTaskForUserContext(ctx, uuid.New(), task.TaskMove{
		BoardID: board.ID, TaskID: first, Status: task.StatusProcessing, TaskIDs: []int64{first},
	}); !errors.Is(err, task.ErrBoardNotFound) {
		t.Fatalf("foreign user move error = %v, want %v", err, task.ErrBoardNotFound)
	}

	if err := storage.MoveTaskForUserContext(ctx, userID, task.TaskMove{
		BoardID: board.ID, TaskID: second, Status: task.StatusProcessing, TaskIDs: []int64{second},
	}); err != nil {
		t.Fatalf("move task: %v", err)
	}

	assertIDs(t, "processing column", column(task.StatusProcessing), []int64{second})
	assertIDs(t, "pending column", column(task.StatusPending), []int64{first, third})
	storage.mu.RLock()
	firstPosition, thirdPosition := storage.tasks[first].Position, storage.tasks[third].Position
	storage.mu.RUnlock()
	if firstPosition != 0 || thirdPosition != 1 {
		t.Errorf("pending positions = %d, %d, want 0, 1", firstPosition, thirdPosition)
	}

	activities, _, err := storage.ListActivityForUserContext(ctx, userID, second, 10, 0)
	if err != nil {
		t.Fatalf("list activity: %v", err)
	}
	if activities[0].Action != task.ActivityMoved {
		t.Fatalf("latest activity = %q, want %q", activities[0].Action, task.ActivityMoved)
	}
}
