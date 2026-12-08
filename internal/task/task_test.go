package task

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

type mockStorage struct {
	err               error
	savedTask         *Task
	saveCalls         int
	updateStatusCalls int
	getByIDCalls      int
	requestedTaskID   int64
	foundTask         Task
	updatedTaskID     int64
	updatedStatus     string
	completionErr     error
	completionCalls   int
	completionTaskID  int64
	completionContext context.Context
}

func (m *mockStorage) Save(task *Task) error {
	m.saveCalls++

	if m.err != nil {
		return m.err
	}

	task.ID = 125
	m.savedTask = task

	return nil
}

func (m *mockStorage) GetByID(id int64) (Task, error) {
	m.getByIDCalls++
	m.requestedTaskID = id
	return m.foundTask, m.err
}

func (m *mockStorage) UpdateStatus(id int64, status string) error {
	m.updateStatusCalls++
	m.updatedTaskID = id
	m.updatedStatus = status
	return m.err
}

func (m *mockStorage) CompleteTaskContext(ctx context.Context, id int64) error {
	m.completionCalls++
	m.completionTaskID = id
	m.completionContext = ctx
	return m.completionErr
}

func TestSubmitTask(t *testing.T) {
	storage := &mockStorage{}
	service := NewService("Test API", storage)

	createdTask, err := service.SubmitTask("send-email")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	if createdTask == nil {
		t.Fatal("expected created task, got nil")
	}

	if createdTask.ID != 125 {
		t.Errorf("expected ID 125, got %d", createdTask.ID)
	}

	if createdTask.Name != "send-email" {
		t.Errorf("expected send-email, got %s", createdTask.Name)
	}

	if createdTask.Status != StatusPending {
		t.Errorf("expected status %s, got %s", StatusPending, createdTask.Status)
	}

	if createdTask.CreatedAt.IsZero() {
		t.Error("expected CreatedAt to be initialized")
	}

	if createdTask != storage.savedTask {
		t.Error("expected returned task to be the same object saved in storage")
	}

	if storage.saveCalls != 1 {
		t.Errorf("expected 1 save call, got %d", storage.saveCalls)
	}
}

func TestSubmitTaskWithStorageError(t *testing.T) {
	expectedErr := errors.New("database connection failed")
	storage := &mockStorage{err: expectedErr}
	service := NewService("Test API", storage)

	createdTask, err := service.SubmitTask("send-email")

	if !errors.Is(err, expectedErr) {
		t.Errorf("expected wrapped database error, got %v", err)
	}

	if createdTask != nil {
		t.Error("expected nil task when storage fails")
	}
}

func TestSubmitTaskWithEmptyName(t *testing.T) {
	storage := &mockStorage{}
	service := NewService("Test API", storage)

	createdTask, err := service.SubmitTask("")

	if err == nil {
		t.Fatal("expected error for empty task name")
	}

	if createdTask != nil {
		t.Error("expected nil task for empty name")
	}

	if storage.saveCalls != 0 {
		t.Errorf("expected storage not to be called, got %d calls", storage.saveCalls)
	}
}

func TestUpdateTaskStatus(t *testing.T) {
	storage := &mockStorage{}
	service := NewService("Test API", storage)

	err := service.UpdateTaskStatus(125, StatusProcessing)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	if storage.updateStatusCalls != 1 {
		t.Errorf("expected 1 update call, got %d", storage.updateStatusCalls)
	}

	if storage.updatedTaskID != 125 {
		t.Errorf("expected task ID 125, got %d", storage.updatedTaskID)
	}

	if storage.updatedStatus != StatusProcessing {
		t.Errorf("expected status %s, got %s", StatusProcessing, storage.updatedStatus)
	}
}

func TestUpdateTaskStatusInvalidStatus(t *testing.T) {
	storage := &mockStorage{}
	service := NewService("Test API", storage)

	err := service.UpdateTaskStatus(125, "unknown")
	if err == nil {
		t.Fatal("expected error for invalid status")
	}

	if storage.updateStatusCalls != 0 {
		t.Errorf("expected storage not to be called, got %d calls", storage.updateStatusCalls)
	}
}

func TestUpdateTaskStatusStorageError(t *testing.T) {
	storageErr := errors.New("database unavailable")
	storage := &mockStorage{err: storageErr}
	service := NewService("Test API", storage)

	err := service.UpdateTaskStatus(125, StatusProcessing)
	if !errors.Is(err, storageErr) {
		t.Errorf("expected wrapped storage error, got %v", err)
	}
}

func TestGetTaskByID(t *testing.T) {
	expectedTask := Task{
		ID:     125,
		Name:   "send-email",
		Status: StatusPending,
	}

	storage := &mockStorage{foundTask: expectedTask}
	service := NewService("Test API", storage)

	foundTask, err := service.GetTaskByID(125)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	if foundTask.ID != expectedTask.ID {
		t.Errorf("expected ID %d, got %d", expectedTask.ID, foundTask.ID)
	}

	if foundTask.Name != expectedTask.Name {
		t.Errorf("expected name %s, got %s", expectedTask.Name, foundTask.Name)
	}

	if storage.getByIDCalls != 1 {
		t.Errorf("expected 1 GetByID call, got %d", storage.getByIDCalls)
	}

	if storage.requestedTaskID != 125 {
		t.Errorf("expected requested ID 125, got %d", storage.requestedTaskID)
	}
}

func TestGetTaskByIDStorageError(t *testing.T) {
	expectedErr := errors.New("database unavailable")
	storage := &mockStorage{err: expectedErr}
	service := NewService("Test API", storage)

	_, err := service.GetTaskByID(125)

	if !errors.Is(err, expectedErr) {
		t.Errorf("expected wrapped storage error, got %v", err)
	}
}

func TestGetTaskByIDInvalidID(t *testing.T) {
	storage := &mockStorage{}
	service := NewService("Test API", storage)

	_, err := service.GetTaskByID(0)

	if err == nil {
		t.Fatal("expected error for invalid ID")
	}

	if storage.getByIDCalls != 0 {
		t.Errorf("expected storage not to be called, got %d calls", storage.getByIDCalls)
	}
}

func TestGetTaskByIDContextCanceled(t *testing.T) {
	storage := &mockStorage{}
	service := NewService("Test API", storage)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := service.GetTaskByIDContext(ctx, 125)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}

	if storage.getByIDCalls != 0 {
		t.Fatalf("expected storage not to be called, got %d calls", storage.getByIDCalls)
	}
}

func TestGetTaskByIDContextLegacyStorageFallback(t *testing.T) {
	expectedTask := Task{
		ID:     125,
		Name:   "send-email",
		Status: StatusPending,
	}

	storage := &mockStorage{foundTask: expectedTask}
	service := NewService("Test API", storage)

	foundTask, err := service.GetTaskByIDContext(context.Background(), 125)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	if foundTask.ID != expectedTask.ID {
		t.Errorf("expected ID %d, got %d", expectedTask.ID, foundTask.ID)
	}

	if storage.getByIDCalls != 1 {
		t.Errorf("expected 1 GetByID call, got %d", storage.getByIDCalls)
	}
}

type legacyMockStorage struct {
	Storage
}

func TestCompleteTaskContext(t *testing.T) {
	storage := &mockStorage{}
	service := NewService("Test API", storage)
	ctx := context.Background()

	if err := service.CompleteTaskContext(ctx, 125); err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	if storage.completionCalls != 1 {
		t.Fatalf("expected 1 completion call, got %d", storage.completionCalls)
	}

	if storage.completionTaskID != 125 {
		t.Errorf("expected task ID 125, got %d", storage.completionTaskID)
	}

	if storage.completionContext != ctx {
		t.Error("expected the original context to be passed to storage")
	}
}

func TestCompleteTaskContextStorageError(t *testing.T) {
	expectedErr := errors.New("database unavailable")
	storage := &mockStorage{completionErr: expectedErr}
	service := NewService("Test API", storage)

	err := service.CompleteTaskContext(context.Background(), 125)

	if !errors.Is(err, expectedErr) {
		t.Errorf("expected wrapped storage error, got %v", err)
	}

	if storage.completionCalls != 1 {
		t.Errorf("expected 1 completion call, got %d", storage.completionCalls)
	}
}

func TestCompleteTaskContextInvalidID(t *testing.T) {
	storage := &mockStorage{}
	service := NewService("Test API", storage)

	err := service.CompleteTaskContext(context.Background(), 0)
	if err == nil {
		t.Fatal("expected error for invalid ID")
	}

	if storage.completionCalls != 0 {
		t.Errorf("expected storage not to be called, got %d calls", storage.completionCalls)
	}
}

func TestCompleteTaskContextCanceled(t *testing.T) {
	storage := &mockStorage{}
	service := NewService("Test API", storage)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := service.CompleteTaskContext(ctx, 125)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}

	if storage.completionCalls != 0 {
		t.Errorf("expected storage not to be called, got %d calls", storage.completionCalls)
	}
}

func TestCompleteTaskContextLegacyStorage(t *testing.T) {
	storage := &legacyMockStorage{Storage: &mockStorage{}}
	service := NewService("Test API", storage)

	err := service.CompleteTaskContext(context.Background(), 125)
	if err == nil {
		t.Fatal("expected error when storage does not support atomic completion")
	}
}

type ownedMockStorage struct {
	*mockStorage
	saveForUserCalls         int
	getForUserCalls          int
	getForAdminCalls         int
	updateForUserCalls       int
	updateForAdminCalls      int
	ownedTask                *Task
	ownedUserID              uuid.UUID
	ownedTaskID              int64
	ownedStatus              string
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

func (m *ownedMockStorage) UpdateStatusForUserContext(
	ctx context.Context, userID uuid.UUID, id int64, status string,
) error {
	m.updateForUserCalls++
	m.ownedContext = ctx
	m.ownedUserID = userID
	m.ownedTaskID = id
	m.ownedStatus = status
	return m.ownedStorageErr
}

func (m *ownedMockStorage) UpdateStatusForAdminContext(
	ctx context.Context, id int64, status string,
) error {
	m.updateForAdminCalls++
	m.ownedContext = ctx
	m.ownedTaskID = id
	m.ownedStatus = status
	return m.ownedStorageErr
}

func (m *ownedMockStorage) UpdateForUserContext(
	ctx context.Context, userID uuid.UUID, id int64, name, description string,
) error {
	m.mutationUpdateUserCalls++
	m.ownedContext = ctx
	m.ownedUserID = userID
	m.ownedTaskID = id
	m.mutationName = name
	m.mutationDescription = description
	return m.ownedStorageErr
}

func (m *ownedMockStorage) UpdateForAdminContext(
	ctx context.Context, id int64, name, description string,
) error {
	m.mutationUpdateAdminCalls++
	m.ownedContext = ctx
	m.ownedTaskID = id
	m.mutationName = name
	m.mutationDescription = description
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
	tags := []string{"email", "notification"}

	createdTask, err := service.SubmitUserTask(ctx, userID, "  send-email  ", tags)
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
	if createdTask.Status != StatusPending {
		t.Errorf("status = %q, want %q", createdTask.Status, StatusPending)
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
	if storage.ownedTask.Tags[0] != "email" {
		t.Errorf("first tag = %q, want email", storage.ownedTask.Tags[0])
	}
}

func TestSubmitUserTaskWithDetailsInBoard(t *testing.T) {
	storage := newOwnedMockStorage()
	service := NewService("Test API", storage)
	ctx := context.Background()
	userID := uuid.New()
	boardID := int64(42)
	tags := []string{"email", "notification"}

	createdTask, err := service.SubmitUserTaskWithDetailsInBoard(
		ctx, userID, &boardID, "  send-email  ", "Email description", tags,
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
	if storage.ownedTask.BoardID == nil || *storage.ownedTask.BoardID != boardID {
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
		context.Background(), userID, &boardID, "send-email", "", nil,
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
				context.Background(), tt.userID, tt.taskName, nil,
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
	expectedTask := Task{ID: 125, Name: "send-email", Status: StatusPending}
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

func TestOwnedTaskServiceUpdates(t *testing.T) {
	storage := newOwnedMockStorage()
	service := NewService("Test API", storage)
	ctx := context.Background()
	userID := uuid.New()

	if err := service.UpdateUserTaskStatus(ctx, userID, 125, StatusProcessing); err != nil {
		t.Fatalf("UpdateUserTaskStatus: %v", err)
	}
	if storage.updateForUserCalls != 1 {
		t.Errorf("user update calls = %d, want 1", storage.updateForUserCalls)
	}
	if storage.ownedUserID != userID || storage.ownedTaskID != 125 {
		t.Error("user update did not pass the expected owner and task ID")
	}
	if storage.ownedStatus != StatusProcessing || storage.ownedContext != ctx {
		t.Error("user update did not pass the expected status and context")
	}

	if err := service.UpdateAnyTaskStatus(ctx, 126, StatusCompleted); err != nil {
		t.Fatalf("UpdateAnyTaskStatus: %v", err)
	}
	if storage.updateForAdminCalls != 1 {
		t.Errorf("admin update calls = %d, want 1", storage.updateForAdminCalls)
	}
	if storage.ownedTaskID != 126 || storage.ownedStatus != StatusCompleted {
		t.Error("admin update did not pass the expected task ID and status")
	}
}

func TestOwnedTaskServiceStorageErrors(t *testing.T) {
	expectedErr := errors.New("database unavailable")
	storage := newOwnedMockStorage()
	storage.ownedStorageErr = expectedErr
	service := NewService("Test API", storage)
	ctx := context.Background()
	userID := uuid.New()

	_, err := service.SubmitUserTask(ctx, userID, "send-email", nil)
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

	if err := service.UpdateUserTaskStatus(ctx, userID, 125, StatusProcessing); !errors.Is(err, expectedErr) {
		t.Errorf("UpdateUserTaskStatus error = %v, want wrapped storage error", err)
	}

	if err := service.UpdateAnyTaskStatus(ctx, 125, StatusProcessing); !errors.Is(err, expectedErr) {
		t.Errorf("UpdateAnyTaskStatus error = %v, want wrapped storage error", err)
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
	if err := service.UpdateUserTaskStatus(ctx, userID, 125, "unknown"); !errors.Is(err, ErrInvalidStatus) {
		t.Errorf("expected ErrInvalidStatus, got %v", err)
	}
	if err := service.UpdateAnyTaskStatus(ctx, 0, StatusProcessing); err == nil {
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

	if _, err := service.SubmitUserTask(ctx, userID, "send-email", nil); !errors.Is(err, context.Canceled) {
		t.Errorf("SubmitUserTask error = %v, want context.Canceled", err)
	}
	if _, err := service.GetUserTask(ctx, userID, 125); !errors.Is(err, context.Canceled) {
		t.Errorf("GetUserTask error = %v, want context.Canceled", err)
	}
	if _, err := service.GetAnyTask(ctx, 125); !errors.Is(err, context.Canceled) {
		t.Errorf("GetAnyTask error = %v, want context.Canceled", err)
	}
	if err := service.UpdateUserTaskStatus(ctx, userID, 125, StatusProcessing); !errors.Is(err, context.Canceled) {
		t.Errorf("UpdateUserTaskStatus error = %v, want context.Canceled", err)
	}
	if err := service.UpdateAnyTaskStatus(ctx, 125, StatusProcessing); !errors.Is(err, context.Canceled) {
		t.Errorf("UpdateAnyTaskStatus error = %v, want context.Canceled", err)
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
		{ID: 10, Name: "first", Status: StatusPending},
		{ID: 9, Name: "second", Status: StatusCompleted},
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

		err := service.UpdateUserTask(ctx, userID, 125, "  send-email  ", "  important task  ")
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

		if err := service.UpdateAnyTask(ctx, 126, "  review  ", "  details  "); err != nil {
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
			{"zero user ID", func() error { return service.UpdateUserTask(ctx, uuid.Nil, 1, "name", "") }},
			{"invalid user task ID", func() error { return service.UpdateUserTask(ctx, userID, 0, "name", "") }},
			{"empty user task name", func() error { return service.UpdateUserTask(ctx, userID, 1, "  ", "") }},
			{"invalid admin task ID", func() error { return service.UpdateAnyTask(ctx, 0, "name", "") }},
			{"empty admin task name", func() error { return service.UpdateAnyTask(ctx, 1, "  ", "") }},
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
			{"update user", func() error { return service.UpdateUserTask(ctx, userID, 1, "name", "") }},
			{"update admin", func() error { return service.UpdateAnyTask(ctx, 1, "name", "") }},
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
			func() error { return service.UpdateUserTask(canceledCtx, userID, 1, "name", "") },
			func() error { return service.UpdateAnyTask(canceledCtx, 1, "name", "") },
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
	statuses := []string{
		StatusPending,
		StatusProcessing,
		StatusCompleted,
		StatusFailed,
		StatusRejected,
	}

	for _, status := range statuses {
		t.Run(status, func(t *testing.T) {
			if err := validateTaskOrder(1, status, []int64{1, 2, 3}); err != nil {
				t.Fatalf("validateTaskOrder(%q): %v", status, err)
			}
		})
	}

	t.Run("unknown status", func(t *testing.T) {
		if err := validateTaskOrder(1, "unknown", []int64{1}); err == nil {
			t.Fatal("expected validation error for unknown status")
		}
	})
}
