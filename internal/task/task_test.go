package task

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

type mockStorage struct {
	err             error
	getByIDCalls    int
	requestedTaskID int64
	foundTask       Task
	processedCalls  int
	processedTaskID int64
	processedErr    error
}

func (m *mockStorage) GetByIDContext(ctx context.Context, id int64) (Task, error) {
	m.getByIDCalls++
	m.requestedTaskID = id
	return m.foundTask, m.err
}

func (m *mockStorage) MarkTaskProcessedContext(ctx context.Context, id int64) error {
	m.processedCalls++
	m.processedTaskID = id
	return m.processedErr
}

func TestGetTaskByIDContext(t *testing.T) {
	expectedTask := Task{ID: 125, Name: "send-email"}
	storage := &mockStorage{foundTask: expectedTask}
	service := NewService("Test API", storage)

	foundTask, err := service.GetTaskByIDContext(context.Background(), 125)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if foundTask.ID != expectedTask.ID || foundTask.Name != expectedTask.Name {
		t.Errorf("found task = %+v, want %+v", foundTask, expectedTask)
	}
	if storage.getByIDCalls != 1 || storage.requestedTaskID != 125 {
		t.Errorf("GetByIDContext calls = %d with ID %d, want 1 with 125", storage.getByIDCalls, storage.requestedTaskID)
	}
}

func TestGetTaskByIDContextErrors(t *testing.T) {
	expectedErr := errors.New("database unavailable")
	service := NewService("Test API", &mockStorage{err: expectedErr})
	if _, err := service.GetTaskByIDContext(context.Background(), 125); !errors.Is(err, expectedErr) {
		t.Errorf("expected wrapped storage error, got %v", err)
	}

	storage := &mockStorage{}
	service = NewService("Test API", storage)
	if _, err := service.GetTaskByIDContext(context.Background(), 0); err == nil {
		t.Error("expected error for invalid ID")
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := service.GetTaskByIDContext(ctx, 125); !errors.Is(err, context.Canceled) {
		t.Errorf("expected context.Canceled, got %v", err)
	}
	if storage.getByIDCalls != 0 {
		t.Errorf("storage called %d times for invalid requests", storage.getByIDCalls)
	}
}

func TestMarkTaskProcessed(t *testing.T) {
	storage := &mockStorage{}
	service := NewService("Test API", storage)

	if err := service.MarkTaskProcessed(context.Background(), 125); err != nil {
		t.Fatalf("MarkTaskProcessed: %v", err)
	}
	if storage.processedCalls != 1 || storage.processedTaskID != 125 {
		t.Errorf("processed calls = %d with ID %d, want 1 with 125", storage.processedCalls, storage.processedTaskID)
	}

	storage.processedErr = errors.New("database unavailable")
	if err := service.MarkTaskProcessed(context.Background(), 125); !errors.Is(err, storage.processedErr) {
		t.Errorf("expected wrapped storage error, got %v", err)
	}
	if err := service.MarkTaskProcessed(context.Background(), 0); err == nil {
		t.Error("expected error for invalid ID")
	}
}

type ownedMockStorage struct {
	*mockStorage
	saveForAdminCalls        int
	saveForUserCalls         int
	getForUserCalls          int
	getForAdminCalls         int
	updateForUserCalls       int
	updateForAdminCalls      int
	ownedTask                *Task
	ownedUserID              uuid.UUID
	ownedTaskID              int64
	ownedContext             context.Context
	ownedTaskResult          Task
	ownedStorageErr          error
	listUserCalls            int
	listAdminCalls           int
	listLimit                int
	listOffset               int
	listItems                []Task
	listTotal                int
	mutationUpdateUserCalls  int
	mutationUpdateAdminCalls int
	mutationDeleteUserCalls  int
	mutationDeleteAdminCalls int
	mutationName             string
	mutationDescription      string
}

func newOwnedMockStorage() *ownedMockStorage {
	return &ownedMockStorage{mockStorage: &mockStorage{}}
}

func (m *ownedMockStorage) SaveForUserContext(ctx context.Context, taskData *Task) error {
	m.saveForUserCalls++
	m.ownedContext = ctx
	m.ownedTask = taskData
	return m.ownedStorageErr
}

func (m *ownedMockStorage) SaveForAdminContext(ctx context.Context, taskData *Task) error {
	m.saveForAdminCalls++
	return m.SaveForUserContext(ctx, taskData)
}

func (m *ownedMockStorage) GetByIDForUserContext(
	ctx context.Context, userID uuid.UUID, id int64,
) (Task, error) {
	m.getForUserCalls++
	m.ownedContext = ctx
	m.ownedUserID = userID
	m.ownedTaskID = id
	return m.ownedTaskResult, m.ownedStorageErr
}

func (m *ownedMockStorage) GetByIDForAdminContext(
	ctx context.Context, id int64,
) (Task, error) {
	m.getForAdminCalls++
	m.ownedContext = ctx
	m.ownedTaskID = id
	return m.ownedTaskResult, m.ownedStorageErr
}

func (m *ownedMockStorage) UpdateForUserContext(
	ctx context.Context, userID uuid.UUID, id int64, edit TaskEdit,
) error {
	m.mutationUpdateUserCalls++
	m.ownedContext = ctx
	m.ownedUserID = userID
	m.ownedTaskID = id
	m.mutationName = edit.Name
	m.mutationDescription = edit.Description
	return m.ownedStorageErr
}

func (m *ownedMockStorage) UpdateForAdminContext(
	ctx context.Context, id int64, edit TaskEdit,
) error {
	m.mutationUpdateAdminCalls++
	m.ownedContext = ctx
	m.ownedTaskID = id
	m.mutationName = edit.Name
	m.mutationDescription = edit.Description
	return m.ownedStorageErr
}

func (m *ownedMockStorage) DeleteForUserContext(
	ctx context.Context, userID uuid.UUID, id int64,
) error {
	m.mutationDeleteUserCalls++
	m.ownedContext = ctx
	m.ownedUserID = userID
	m.ownedTaskID = id
	return m.ownedStorageErr
}

func (m *ownedMockStorage) DeleteForAdminContext(ctx context.Context, id int64) error {
	m.mutationDeleteAdminCalls++
	m.ownedContext = ctx
	m.ownedTaskID = id
	return m.ownedStorageErr
}

func (m *ownedMockStorage) ListForUserContext(
	ctx context.Context, userID uuid.UUID, limit, offset int,
) ([]Task, int, error) {
	m.listUserCalls++
	m.ownedContext = ctx
	m.ownedUserID = userID
	m.listLimit = limit
	m.listOffset = offset
	return m.listItems, m.listTotal, m.ownedStorageErr
}

func (m *ownedMockStorage) ListForAdminContext(
	ctx context.Context, limit, offset int,
) ([]Task, int, error) {
	m.listAdminCalls++
	m.ownedContext = ctx
	m.listLimit = limit
	m.listOffset = offset
	return m.listItems, m.listTotal, m.ownedStorageErr
}

func TestSubmitUserTask(t *testing.T) {
	storage := newOwnedMockStorage()
	service := NewService("Test API", storage)
	ctx := context.Background()
	userID := uuid.New()

	createdTask, err := service.SubmitUserTask(ctx, userID, "  send-email  ")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if createdTask == nil {
		t.Fatal("expected created task")
	}
	if createdTask.UserID == nil || *createdTask.UserID != userID {
		t.Fatal("task has incorrect owner")
	}
	if createdTask.Name != "send-email" {
		t.Errorf("name = %q, want send-email", createdTask.Name)
	}
	if storage.saveForUserCalls != 1 {
		t.Fatalf("save calls = %d, want 1", storage.saveForUserCalls)
	}
	if storage.ownedContext != ctx {
		t.Error("expected original context to be passed to storage")
	}
	if storage.ownedTask != createdTask {
		t.Error("expected created task to be passed to storage")
	}
	if storage.ownedTask.Labels == nil || len(storage.ownedTask.Labels) != 0 {
		t.Errorf("labels = %v, want an empty list", storage.ownedTask.Labels)
	}
}

func TestSubmitUserTaskWithDetailsInBoard(t *testing.T) {
	storage := newOwnedMockStorage()
	service := NewService("Test API", storage)
	ctx := context.Background()
	userID := uuid.New()
	boardID := int64(42)

	createdTask, err := service.SubmitUserTaskWithDetailsInBoard(
		ctx, userID, &boardID, "  send-email  ", "Email description",
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if createdTask == nil {
		t.Fatal("expected created task")
	}
	if storage.saveForUserCalls != 1 {
		t.Fatalf("save calls = %d, want 1", storage.saveForUserCalls)
	}
	if storage.ownedTask.BoardID != boardID {
		t.Errorf("stored BoardID = %v, want %d", storage.ownedTask.BoardID, boardID)
	}
	if storage.ownedTask.Name != "send-email" {
		t.Errorf("name = %q, want send-email", storage.ownedTask.Name)
	}
	if storage.ownedTask.Description != "Email description" {
		t.Errorf("description = %q, want Email description", storage.ownedTask.Description)
	}
}

func TestSubmitUserTaskWithDetailsInBoardRejectsInvalidBoardID(t *testing.T) {
	storage := newOwnedMockStorage()
	service := NewService("Test API", storage)
	userID := uuid.New()
	boardID := int64(0)

	createdTask, err := service.SubmitUserTaskWithDetailsInBoard(
		context.Background(), userID, &boardID, "send-email", "",
	)
	if err == nil {
		t.Fatal("expected validation error for invalid board ID")
	}
	if createdTask != nil {
		t.Fatal("expected nil task")
	}
	if storage.saveForUserCalls != 0 {
		t.Fatalf("save calls = %d, want 0", storage.saveForUserCalls)
	}
}

func TestSubmitUserTaskValidation(t *testing.T) {
	tests := []struct {
		name     string
		userID   uuid.UUID
		taskName string
	}{
		{name: "zero user ID", userID: uuid.Nil, taskName: "send-email"},
		{name: "empty task name", userID: uuid.New(), taskName: "  "},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			storage := newOwnedMockStorage()
			service := NewService("Test API", storage)

			createdTask, err := service.SubmitUserTask(
				context.Background(), tt.userID, tt.taskName,
			)
			if err == nil {
				t.Fatal("expected validation error")
			}
			if createdTask != nil {
				t.Fatal("expected nil task")
			}
			if storage.saveForUserCalls != 0 {
				t.Fatal("storage must not be called")
			}
		})
	}
}

func TestOwnedTaskServiceReads(t *testing.T) {
	storage := newOwnedMockStorage()
	service := NewService("Test API", storage)
	ctx := context.Background()
	userID := uuid.New()
	expectedTask := Task{ID: 125, Name: "send-email"}
	storage.ownedTaskResult = expectedTask

	foundTask, err := service.GetUserTask(ctx, userID, 125)
	if err != nil {
		t.Fatalf("GetUserTask: %v", err)
	}
	if foundTask.ID != expectedTask.ID {
		t.Errorf("task ID = %d, want %d", foundTask.ID, expectedTask.ID)
	}
	if storage.getForUserCalls != 1 || storage.ownedUserID != userID {
		t.Error("user task lookup did not pass the expected user ID")
	}
	if storage.ownedTaskID != 125 || storage.ownedContext != ctx {
		t.Error("user task lookup did not pass the expected ID and context")
	}

	foundTask, err = service.GetAnyTask(ctx, 125)
	if err != nil {
		t.Fatalf("GetAnyTask: %v", err)
	}
	if foundTask.ID != expectedTask.ID {
		t.Errorf("task ID = %d, want %d", foundTask.ID, expectedTask.ID)
	}
	if storage.getForAdminCalls != 1 {
		t.Errorf("admin lookup calls = %d, want 1", storage.getForAdminCalls)
	}
	if storage.ownedTaskID != 125 || storage.ownedContext != ctx {
		t.Error("admin lookup did not pass the expected ID and context")
	}
}

func TestOwnedTaskServiceStorageErrors(t *testing.T) {
	expectedErr := errors.New("database unavailable")
	storage := newOwnedMockStorage()
	storage.ownedStorageErr = expectedErr
	service := NewService("Test API", storage)
	ctx := context.Background()
	userID := uuid.New()

	_, err := service.SubmitUserTask(ctx, userID, "send-email")
	if !errors.Is(err, expectedErr) {
		t.Errorf("SubmitUserTask error = %v, want wrapped storage error", err)
	}

	_, err = service.GetUserTask(ctx, userID, 125)
	if !errors.Is(err, expectedErr) {
		t.Errorf("GetUserTask error = %v, want wrapped storage error", err)
	}

	_, err = service.GetAnyTask(ctx, 125)
	if !errors.Is(err, expectedErr) {
		t.Errorf("GetAnyTask error = %v, want wrapped storage error", err)
	}

}

func TestOwnedTaskServiceRejectsInvalidInput(t *testing.T) {
	storage := newOwnedMockStorage()
	service := NewService("Test API", storage)
	ctx := context.Background()
	userID := uuid.New()

	if _, err := service.GetUserTask(ctx, uuid.Nil, 125); err == nil {
		t.Error("expected error for zero user ID")
	}
	if _, err := service.GetUserTask(ctx, userID, 0); err == nil {
		t.Error("expected error for invalid task ID")
	}
	if _, err := service.GetAnyTask(ctx, 0); err == nil {
		t.Error("expected error for invalid admin task ID")
	}
	if storage.saveForUserCalls != 0 ||
		storage.getForUserCalls != 0 ||
		storage.getForAdminCalls != 0 ||
		storage.updateForUserCalls != 0 ||
		storage.updateForAdminCalls != 0 {
		t.Error("storage must not be called for invalid input")
	}
}

func TestOwnedTaskServiceCanceledContext(t *testing.T) {
	storage := newOwnedMockStorage()
	service := NewService("Test API", storage)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	userID := uuid.New()

	if _, err := service.SubmitUserTask(ctx, userID, "send-email"); !errors.Is(err, context.Canceled) {
		t.Errorf("SubmitUserTask error = %v, want context.Canceled", err)
	}
	if _, err := service.GetUserTask(ctx, userID, 125); !errors.Is(err, context.Canceled) {
		t.Errorf("GetUserTask error = %v, want context.Canceled", err)
	}
	if _, err := service.GetAnyTask(ctx, 125); !errors.Is(err, context.Canceled) {
		t.Errorf("GetAnyTask error = %v, want context.Canceled", err)
	}

	if storage.saveForUserCalls != 0 ||
		storage.getForUserCalls != 0 ||
		storage.getForAdminCalls != 0 ||
		storage.updateForUserCalls != 0 ||
		storage.updateForAdminCalls != 0 {
		t.Error("storage must not be called with canceled context")
	}
}

func TestTaskListService(t *testing.T) {
	ctx := context.Background()
	userID := uuid.New()
	items := []Task{
		{ID: 10, Name: "first"},
		{ID: 9, Name: "second"},
	}

	t.Run("lists user tasks", func(t *testing.T) {
		storage := newOwnedMockStorage()
		storage.listItems = items
		storage.listTotal = 25
		service := NewService("Test API", storage)

		gotItems, total, err := service.ListUserTasks(ctx, userID, 10, 20)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if total != 25 || len(gotItems) != 2 {
			t.Fatalf("got %d items and total %d, want 2 items and total 25", len(gotItems), total)
		}
		if storage.listUserCalls != 1 || storage.listAdminCalls != 0 {
			t.Fatal("user listing called the wrong storage method")
		}
		if storage.ownedUserID != userID || storage.listLimit != 10 || storage.listOffset != 20 {
			t.Error("user listing passed incorrect pagination or user ID")
		}
	})

	t.Run("lists all tasks for admin", func(t *testing.T) {
		storage := newOwnedMockStorage()
		storage.listItems = items
		storage.listTotal = 2
		service := NewService("Test API", storage)

		gotItems, total, err := service.ListAnyTasks(ctx, 50, 0)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if total != 2 || len(gotItems) != 2 {
			t.Fatalf("got %d items and total %d, want 2 items and total 2", len(gotItems), total)
		}
		if storage.listAdminCalls != 1 || storage.listUserCalls != 0 {
			t.Fatal("admin listing called the wrong storage method")
		}
		if storage.listLimit != 50 || storage.listOffset != 0 {
			t.Error("admin listing passed incorrect pagination")
		}
	})

	t.Run("rejects invalid input without storage calls", func(t *testing.T) {
		storage := newOwnedMockStorage()
		service := NewService("Test API", storage)

		cases := []struct {
			name   string
			userID uuid.UUID
			limit  int
			offset int
		}{
			{name: "zero user ID", userID: uuid.Nil, limit: 10},
			{name: "zero limit", userID: userID, limit: 0},
			{name: "negative limit", userID: userID, limit: -1},
			{name: "limit too large", userID: userID, limit: MaxTaskListLimit + 1},
			{name: "negative offset", userID: userID, limit: 10, offset: -1},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				_, _, err := service.ListUserTasks(ctx, tc.userID, tc.limit, tc.offset)
				if err == nil {
					t.Error("expected validation error")
				}
			})
		}

		if storage.listUserCalls != 0 {
			t.Error("storage must not be called for invalid input")
		}

		for _, tc := range []struct {
			name   string
			limit  int
			offset int
		}{
			{name: "zero limit", limit: 0},
			{name: "negative limit", limit: -1},
			{name: "limit too large", limit: MaxTaskListLimit + 1},
			{name: "negative offset", limit: 10, offset: -1},
		} {
			t.Run("admin "+tc.name, func(t *testing.T) {
				_, _, err := service.ListAnyTasks(ctx, tc.limit, tc.offset)
				if err == nil {
					t.Error("expected validation error")
				}
			})
		}

		if storage.listAdminCalls != 0 {
			t.Error("admin storage must not be called for invalid input")
		}
	})

	t.Run("wraps storage errors", func(t *testing.T) {
		expectedErr := errors.New("database unavailable")
		storage := newOwnedMockStorage()
		storage.ownedStorageErr = expectedErr
		service := NewService("Test API", storage)

		if _, _, err := service.ListUserTasks(ctx, userID, 10, 0); !errors.Is(err, expectedErr) {
			t.Errorf("ListUserTasks error = %v, want wrapped storage error", err)
		}
		if _, _, err := service.ListAnyTasks(ctx, 10, 0); !errors.Is(err, expectedErr) {
			t.Errorf("ListAnyTasks error = %v, want wrapped storage error", err)
		}
	})

	t.Run("respects canceled context", func(t *testing.T) {
		storage := newOwnedMockStorage()
		service := NewService("Test API", storage)
		canceledCtx, cancel := context.WithCancel(ctx)
		cancel()

		if _, _, err := service.ListUserTasks(canceledCtx, userID, 10, 0); !errors.Is(err, context.Canceled) {
			t.Errorf("ListUserTasks error = %v, want context.Canceled", err)
		}
		if _, _, err := service.ListAnyTasks(canceledCtx, 10, 0); !errors.Is(err, context.Canceled) {
			t.Errorf("ListAnyTasks error = %v, want context.Canceled", err)
		}
		if storage.listUserCalls != 0 || storage.listAdminCalls != 0 {
			t.Error("storage must not be called with canceled context")
		}
	})
}

func TestTaskMutationService(t *testing.T) {
	ctx := context.Background()
	userID := uuid.New()

	t.Run("updates user task with normalized fields", func(t *testing.T) {
		storage := newOwnedMockStorage()
		service := NewService("Test API", storage)

		err := service.UpdateUserTask(ctx, userID, 125, TaskEdit{Name: "  send-email  ", Description: "  important task  "})
		if err != nil {
			t.Fatalf("UpdateUserTask: %v", err)
		}
		if storage.mutationUpdateUserCalls != 1 {
			t.Fatalf("user update calls = %d, want 1", storage.mutationUpdateUserCalls)
		}
		if storage.ownedUserID != userID || storage.ownedTaskID != 125 || storage.ownedContext != ctx {
			t.Error("user update did not pass the expected owner, task ID and context")
		}
		if storage.mutationName != "send-email" || storage.mutationDescription != "important task" {
			t.Errorf("updated fields = %q, %q", storage.mutationName, storage.mutationDescription)
		}
	})

	t.Run("updates any task", func(t *testing.T) {
		storage := newOwnedMockStorage()
		service := NewService("Test API", storage)

		if err := service.UpdateAnyTask(ctx, 126, TaskEdit{Name: "  review  ", Description: "  details  "}); err != nil {
			t.Fatalf("UpdateAnyTask: %v", err)
		}
		if storage.mutationUpdateAdminCalls != 1 || storage.ownedTaskID != 126 {
			t.Error("admin update did not pass the expected task ID")
		}
		if storage.mutationName != "review" || storage.mutationDescription != "details" {
			t.Errorf("updated fields = %q, %q", storage.mutationName, storage.mutationDescription)
		}
	})

	t.Run("deletes user task", func(t *testing.T) {
		storage := newOwnedMockStorage()
		service := NewService("Test API", storage)

		if err := service.DeleteUserTask(ctx, userID, 127); err != nil {
			t.Fatalf("DeleteUserTask: %v", err)
		}
		if storage.mutationDeleteUserCalls != 1 || storage.ownedUserID != userID ||
			storage.ownedTaskID != 127 || storage.ownedContext != ctx {
			t.Error("user delete did not pass the expected owner, task ID and context")
		}
	})

	t.Run("deletes any task", func(t *testing.T) {
		storage := newOwnedMockStorage()
		service := NewService("Test API", storage)

		if err := service.DeleteAnyTask(ctx, 128); err != nil {
			t.Fatalf("DeleteAnyTask: %v", err)
		}
		if storage.mutationDeleteAdminCalls != 1 || storage.ownedTaskID != 128 ||
			storage.ownedContext != ctx {
			t.Error("admin delete did not pass the expected task ID and context")
		}
	})

	t.Run("rejects invalid input without storage calls", func(t *testing.T) {
		storage := newOwnedMockStorage()
		service := NewService("Test API", storage)

		tests := []struct {
			name string
			call func() error
		}{
			{"zero user ID", func() error { return service.UpdateUserTask(ctx, uuid.Nil, 1, TaskEdit{Name: "name", Description: ""}) }},
			{"invalid user task ID", func() error { return service.UpdateUserTask(ctx, userID, 0, TaskEdit{Name: "name", Description: ""}) }},
			{"empty user task name", func() error { return service.UpdateUserTask(ctx, userID, 1, TaskEdit{Name: "  ", Description: ""}) }},
			{"invalid admin task ID", func() error { return service.UpdateAnyTask(ctx, 0, TaskEdit{Name: "name", Description: ""}) }},
			{"empty admin task name", func() error { return service.UpdateAnyTask(ctx, 1, TaskEdit{Name: "  ", Description: ""}) }},
			{"zero user ID on delete", func() error { return service.DeleteUserTask(ctx, uuid.Nil, 1) }},
			{"invalid user task ID on delete", func() error { return service.DeleteUserTask(ctx, userID, 0) }},
			{"invalid admin task ID on delete", func() error { return service.DeleteAnyTask(ctx, 0) }},
		}

		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				if err := tc.call(); err == nil {
					t.Fatal("expected validation error")
				}
			})
		}

		if storage.mutationUpdateUserCalls != 0 || storage.mutationUpdateAdminCalls != 0 ||
			storage.mutationDeleteUserCalls != 0 || storage.mutationDeleteAdminCalls != 0 {
			t.Error("storage must not be called for invalid input")
		}
	})

	t.Run("wraps storage errors", func(t *testing.T) {
		expectedErr := errors.New("database unavailable")
		storage := newOwnedMockStorage()
		storage.ownedStorageErr = expectedErr
		service := NewService("Test API", storage)

		calls := []struct {
			name string
			call func() error
		}{
			{"update user", func() error { return service.UpdateUserTask(ctx, userID, 1, TaskEdit{Name: "name", Description: ""}) }},
			{"update admin", func() error { return service.UpdateAnyTask(ctx, 1, TaskEdit{Name: "name", Description: ""}) }},
			{"delete user", func() error { return service.DeleteUserTask(ctx, userID, 1) }},
			{"delete admin", func() error { return service.DeleteAnyTask(ctx, 1) }},
		}

		for _, tc := range calls {
			t.Run(tc.name, func(t *testing.T) {
				if err := tc.call(); !errors.Is(err, expectedErr) {
					t.Errorf("error = %v, want wrapped storage error", err)
				}
			})
		}
	})

	t.Run("respects canceled context", func(t *testing.T) {
		storage := newOwnedMockStorage()
		service := NewService("Test API", storage)
		canceledCtx, cancel := context.WithCancel(ctx)
		cancel()

		calls := []func() error{
			func() error {
				return service.UpdateUserTask(canceledCtx, userID, 1, TaskEdit{Name: "name", Description: ""})
			},
			func() error { return service.UpdateAnyTask(canceledCtx, 1, TaskEdit{Name: "name", Description: ""}) },
			func() error { return service.DeleteUserTask(canceledCtx, userID, 1) },
			func() error { return service.DeleteAnyTask(canceledCtx, 1) },
		}

		for _, call := range calls {
			if err := call(); !errors.Is(err, context.Canceled) {
				t.Errorf("error = %v, want context.Canceled", err)
			}
		}

		if storage.mutationUpdateUserCalls != 0 || storage.mutationUpdateAdminCalls != 0 ||
			storage.mutationDeleteUserCalls != 0 || storage.mutationDeleteAdminCalls != 0 {
			t.Error("storage must not be called with canceled context")
		}
	})
}

func TestValidateTaskOrder(t *testing.T) {
	if err := validateTaskOrder(1, 7, []int64{1, 2, 3}); err != nil {
		t.Fatalf("validateTaskOrder: %v", err)
	}
	if err := validateTaskOrder(1, 0, []int64{1}); err == nil {
		t.Fatal("expected validation error for a missing status ID")
	}
	if err := validateTaskOrder(1, 7, []int64{1, 1}); err == nil {
		t.Fatal("expected validation error for duplicate task IDs")
	}
}

func TestCreateUserTask(t *testing.T) {
	ctx := context.Background()
	userID := uuid.New()
	boardID := int64(4)

	storage := newOwnedMockStorage()
	service := NewService("test", storage)
	created, err := service.CreateUserTask(ctx, userID, NewTask{
		BoardID:     &boardID,
		StatusID:    9,
		Name:        "  Fix login  ",
		Description: `<p>See <a href="javascript:x()">log</a></p><script>x()</script>`,
		Priority:    PriorityHigh,
	})
	if err != nil {
		t.Fatalf("CreateUserTask: %v", err)
	}
	saved := storage.ownedTask
	if created != saved || saved.Name != "Fix login" || saved.BoardID != boardID ||
		saved.Status.ID != 9 || saved.Priority != PriorityHigh {
		t.Errorf("saved task = %+v", saved)
	}
	if saved.Description != "<p>See log</p>" {
		t.Errorf("description = %q, want it sanitized", saved.Description)
	}

	if _, err := service.CreateUserTask(ctx, userID, NewTask{Name: "default"}); err != nil {
		t.Fatalf("CreateUserTask without options: %v", err)
	}
	if storage.ownedTask.Priority != DefaultPriority || storage.ownedTask.Status.ID != 0 {
		t.Errorf("defaults = %+v, want medium priority and initial status", storage.ownedTask)
	}
}

func TestCreateAnyTaskSkipsMembership(t *testing.T) {
	ctx := context.Background()
	boardID := int64(4)

	storage := newOwnedMockStorage()
	service := NewService("test", storage)
	if _, err := service.CreateUserTask(ctx, uuid.New(), NewTask{BoardID: &boardID, Name: "user"}); err != nil {
		t.Fatalf("CreateUserTask: %v", err)
	}
	if storage.saveForAdminCalls != 0 {
		t.Fatalf("CreateUserTask used the administrator path")
	}

	adminID := uuid.New()
	if _, err := service.CreateAnyTask(ctx, adminID, NewTask{BoardID: &boardID, Name: "  admin  "}); err != nil {
		t.Fatalf("CreateAnyTask: %v", err)
	}
	if storage.saveForAdminCalls != 1 {
		t.Errorf("admin saves = %d, want 1", storage.saveForAdminCalls)
	}
	if saved := storage.ownedTask; saved.Name != "admin" || saved.UserID == nil || *saved.UserID != adminID {
		t.Errorf("saved task = %+v, want a normalized task created by the administrator", saved)
	}
}

func TestCreateUserTaskRejectsInvalidInput(t *testing.T) {
	ctx := context.Background()
	userID := uuid.New()
	boardID := int64(4)

	tests := []struct {
		name  string
		draft NewTask
		want  error
	}{
		{"empty name", NewTask{Name: " "}, ErrInvalidTask},
		{"unknown priority", NewTask{Name: "x", Priority: "urgent"}, ErrInvalidTask},
		{"status without board", NewTask{Name: "x", StatusID: 3}, ErrInvalidTask},
		{"negative status", NewTask{Name: "x", BoardID: &boardID, StatusID: -1}, ErrStatusNotFound},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			storage := newOwnedMockStorage()
			_, err := NewService("test", storage).CreateUserTask(ctx, userID, test.draft)
			if !errors.Is(err, test.want) {
				t.Errorf("error = %v, want %v", err, test.want)
			}
			if storage.saveForUserCalls != 0 {
				t.Error("invalid task was saved")
			}
		})
	}
}

func TestCreateUserTaskRejectsNilAssignee(t *testing.T) {
	nilID := uuid.Nil
	storage := newOwnedMockStorage()
	_, err := NewService("test", storage).CreateUserTask(context.Background(), uuid.New(), NewTask{
		Name: "x", AssigneeID: &nilID,
	})
	if !errors.Is(err, ErrInvalidAssignee) || storage.saveForUserCalls != 0 {
		t.Errorf("error = %v, saves = %d", err, storage.saveForUserCalls)
	}
}
