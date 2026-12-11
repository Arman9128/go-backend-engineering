package worker

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/Arman9128/go-backend-engineering/internal/queue"
	"github.com/Arman9128/go-backend-engineering/internal/task"
)

type mockTaskService struct {
	task            task.Task
	err             error
	id              int64
	calls           int
	receivedCtx     context.Context
	completionErr   error
	completionID    int64
	completionCalls int
	completionCtx   context.Context
}

func (m *mockTaskService) GetTaskByIDContext(ctx context.Context, id int64) (task.Task, error) {
	m.receivedCtx = ctx
	m.id = id
	m.calls++
	return m.task, m.err
}

func (m *mockTaskService) MarkTaskProcessed(ctx context.Context, id int64) error {
	m.completionCtx = ctx
	m.completionID = id
	m.completionCalls++
	return m.completionErr
}

// testContextKey marks the context a test passes in, so that it can tell it
// apart from any other.
type testContextKey struct{}

func TestTaskProcessorPassesContextToTaskService(t *testing.T) {
	createdAt := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)

	event := TaskCreatedEvent{
		ID:          10,
		Name:        "test-task",
		Description: "Test description",
		CreatedAt:   createdAt,
	}

	service := &mockTaskService{
		task: task.Task{
			ID:          event.ID,
			Name:        event.Name,
			Description: event.Description,
			CreatedAt:   event.CreatedAt,
		},
	}

	processor := NewTaskProcessor(service)

	payload, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.WithValue(context.Background(), testContextKey{}, "test-context")
	message := queue.Message{
		ID:        "1-0",
		EventID:   1,
		EventType: "task.created",
		Payload:   payload,
	}

	if err := processor.Process(ctx, message); err != nil {
		t.Fatalf("Process() error = %v", err)
	}

	if service.receivedCtx != ctx {
		t.Fatal("TaskProcessor did not pass the original context to TaskService")
	}

	if service.calls != 1 {
		t.Fatalf("GetTaskByIDContext() calls = %d, want 1", service.calls)
	}

	if service.id != event.ID {
		t.Fatalf("GetTaskByIDContext() ID = %d, want %d", service.id, event.ID)
	}

	if service.completionCalls != 1 {
		t.Fatalf("MarkTaskProcessed() calls = %d, want 1", service.completionCalls)
	}

	if service.completionID != event.ID {
		t.Fatalf("MarkTaskProcessed() ID = %d, want %d", service.completionID, event.ID)
	}

	if service.completionCtx != ctx {
		t.Fatal("TaskProcessor did not pass the original context to MarkTaskProcessed")
	}
}

func TestTaskProcessorProcessSuccess(t *testing.T) {
	createdAt := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)

	event := TaskCreatedEvent{
		ID:          10,
		Name:        "test-task",
		Description: "Test description",
		CreatedAt:   createdAt,
	}

	payload, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}

	service := &mockTaskService{
		task: task.Task{
			ID:          event.ID,
			Name:        event.Name,
			Description: event.Description,
			CreatedAt:   event.CreatedAt,
		},
	}

	processor := NewTaskProcessor(service)

	message := queue.Message{
		ID:        "1-0",
		EventID:   1,
		EventType: "task.created",
		Payload:   payload,
	}

	ctx := context.Background()
	if err := processor.Process(ctx, message); err != nil {
		t.Fatalf("Process() error = %v", err)
	}

	if service.calls != 1 {
		t.Fatalf("GetTaskByID() calls = %d, want 1", service.calls)
	}

	if service.id != event.ID {
		t.Fatalf("GetTaskByID() ID = %d, want %d", service.id, event.ID)
	}

	if service.completionCalls != 1 {
		t.Fatalf("MarkTaskProcessed() calls = %d, want 1", service.completionCalls)
	}

	if service.completionID != event.ID {
		t.Fatalf("MarkTaskProcessed() ID = %d, want %d", service.completionID, event.ID)
	}

	if service.completionCtx != ctx {
		t.Fatal("TaskProcessor did not pass the original context to MarkTaskProcessed")
	}
}

func TestTaskProcessorProcessInvalidEventType(t *testing.T) {
	service := &mockTaskService{}
	processor := NewTaskProcessor(service)

	message := queue.Message{
		EventID:   1,
		EventType: "task.updated",
	}

	err := processor.Process(context.Background(), message)
	if err == nil {
		t.Fatal("Process() error = nil, want error")
	}

	if service.calls != 0 {
		t.Fatalf("GetTaskByID() calls = %d, want 0", service.calls)
	}
}

func TestTaskProcessorProcessInvalidPayload(t *testing.T) {
	service := &mockTaskService{}
	processor := NewTaskProcessor(service)

	message := queue.Message{
		EventID:   1,
		EventType: "task.created",
		Payload:   []byte("{invalid json"),
	}

	err := processor.Process(context.Background(), message)
	if err == nil {
		t.Fatal("Process() error = nil, want error")
	}

	if service.calls != 0 {
		t.Fatalf("GetTaskByID() calls = %d, want 0", service.calls)
	}
}

func TestTaskProcessorProcessTaskServiceError(t *testing.T) {
	createdAt := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)

	payload, err := json.Marshal(TaskCreatedEvent{
		ID:          10,
		Name:        "test-task",
		Description: "Test description",
		CreatedAt:   createdAt,
	})
	if err != nil {
		t.Fatal(err)
	}

	serviceErr := errors.New("database unavailable")
	service := &mockTaskService{err: serviceErr}
	processor := NewTaskProcessor(service)

	message := queue.Message{
		EventID:   1,
		EventType: "task.created",
		Payload:   payload,
	}

	err = processor.Process(context.Background(), message)
	if !errors.Is(err, serviceErr) {
		t.Fatalf("Process() error = %v, want wrapped service error", err)
	}
}

// A task edited before the worker reached its task.created event is still
// that task and is processed.
func TestTaskProcessorProcessEditedTask(t *testing.T) {
	createdAt := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)

	payload, err := json.Marshal(TaskCreatedEvent{
		ID:          10,
		Name:        "event-task",
		Description: "original",
		CreatedAt:   createdAt,
	})
	if err != nil {
		t.Fatal(err)
	}

	service := &mockTaskService{
		task: task.Task{
			ID:          10,
			Name:        "renamed-task",
			Description: "<p>edited</p>",
			CreatedAt:   createdAt,
		},
	}

	message := queue.Message{EventID: 1, EventType: "task.created", Payload: payload}
	if err := NewTaskProcessor(service).Process(context.Background(), message); err != nil {
		t.Fatalf("Process() error = %v, want nil", err)
	}
	if service.completionCalls != 1 || service.completionID != 10 {
		t.Fatalf("completion calls = %d for task %d, want 1 for task 10", service.completionCalls, service.completionID)
	}
}

// A task with another creation time is not the task of the event.
func TestTaskProcessorProcessMismatchedTask(t *testing.T) {
	createdAt := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)

	payload, err := json.Marshal(TaskCreatedEvent{
		ID:        10,
		Name:      "event-task",
		CreatedAt: createdAt,
	})
	if err != nil {
		t.Fatal(err)
	}

	service := &mockTaskService{
		task: task.Task{
			ID:        10,
			Name:      "event-task",
			CreatedAt: createdAt.Add(time.Second),
		},
	}

	message := queue.Message{EventID: 1, EventType: "task.created", Payload: payload}
	if err := NewTaskProcessor(service).Process(context.Background(), message); err == nil {
		t.Fatal("Process() error = nil, want mismatch error")
	}
	if service.completionCalls != 0 {
		t.Fatalf("completion calls = %d, want 0", service.completionCalls)
	}
}

func TestTaskProcessorProcessCompletionError(t *testing.T) {
	createdAt := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)

	event := TaskCreatedEvent{
		ID:          10,
		Name:        "test-task",
		Description: "Test description",
		CreatedAt:   createdAt,
	}

	payload, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}

	completionErr := errors.New("completion failed")
	service := &mockTaskService{
		task: task.Task{
			ID:          event.ID,
			Name:        event.Name,
			Description: event.Description,
			CreatedAt:   event.CreatedAt,
		},
		completionErr: completionErr,
	}

	processor := NewTaskProcessor(service)

	message := queue.Message{
		ID:        "1-0",
		EventID:   1,
		EventType: "task.created",
		Payload:   payload,
	}

	err = processor.Process(context.Background(), message)
	if !errors.Is(err, completionErr) {
		t.Fatalf("Process() error = %v, want wrapped completion error", err)
	}

	if service.completionCalls != 1 {
		t.Fatalf("MarkTaskProcessed() calls = %d, want 1", service.completionCalls)
	}

	if service.completionID != event.ID {
		t.Fatalf("MarkTaskProcessed() ID = %d, want %d", service.completionID, event.ID)
	}
}

func TestTaskProcessorTreatsDeletedTaskAsSuccessfullyProcessed(t *testing.T) {
	createdAt := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)

	payload, err := json.Marshal(TaskCreatedEvent{
		ID:          10,
		Name:        "deleted-task",
		Description: "Task deleted before processing",
		CreatedAt:   createdAt,
	})
	if err != nil {
		t.Fatal(err)
	}

	service := &mockTaskService{
		err: task.ErrNotFound,
	}
	processor := NewTaskProcessor(service)

	message := queue.Message{
		EventID:   1,
		EventType: "task.created",
		Payload:   payload,
	}

	if err := processor.Process(context.Background(), message); err != nil {
		t.Fatalf("Process() error = %v, want nil for deleted task", err)
	}

	if service.calls != 1 {
		t.Fatalf("GetTaskByID() calls = %d, want 1", service.calls)
	}

	if service.completionCalls != 0 {
		t.Fatalf("MarkTaskProcessed() calls = %d, want 0", service.completionCalls)
	}
}
