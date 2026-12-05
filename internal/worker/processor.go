package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/Arman9128/go-backend-engineering/internal/queue"
	"github.com/Arman9128/go-backend-engineering/internal/task"
)

type EventProcessor interface {
	Process(ctx context.Context, message queue.Message) error
}

type TaskService interface {
	GetTaskByID(id int64) (task.Task, error)
}

type ContextTaskService interface {
	GetTaskByIDContext(ctx context.Context, id int64) (task.Task, error)
}

type TaskCompletionService interface {
	CompleteTaskContext(ctx context.Context, id int64) error
}

type TaskProcessor struct {
	taskService TaskService
}

func NewTaskProcessor(taskService TaskService) *TaskProcessor {
	return &TaskProcessor{
		taskService: taskService,
	}
}

type TaskCreatedEvent struct {
	ID          int64     `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"created_at"`
	Tags        []string  `json:"tags"`
}

func (p *TaskProcessor) Process(ctx context.Context, message queue.Message) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	if message.EventType != "task.created" {
		return fmt.Errorf("unsupported event type %q", message.EventType)
	}

	if message.EventID <= 0 {
		return fmt.Errorf("invalid event ID %d", message.EventID)
	}

	var event TaskCreatedEvent
	if err := json.Unmarshal(message.Payload, &event); err != nil {
		return fmt.Errorf("decode task.created event: %w", err)
	}

	if event.ID <= 0 {
		return fmt.Errorf("invalid task ID %d", event.ID)
	}

	if event.Name == "" {
		return fmt.Errorf("task name cannot be empty")
	}

	if event.Status != task.StatusPending {
		return fmt.Errorf("task.created event has invalid initial status %q", event.Status)
	}

	if event.CreatedAt.IsZero() {
		return fmt.Errorf("task creation time cannot be zero")
	}

	var foundTask task.Task
	var err error

	if service, ok := p.taskService.(ContextTaskService); ok {
		foundTask, err = service.GetTaskByIDContext(ctx, event.ID)
	} else {
		if err := ctx.Err(); err != nil {
			return err
		}
		foundTask, err = p.taskService.GetTaskByID(event.ID)
	}
	if errors.Is(err, task.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("get task %d for event %d: %w", event.ID, message.EventID, err)
	}

	if foundTask.ID != event.ID ||
		foundTask.Name != event.Name ||
		foundTask.Description != event.Description ||
		!foundTask.CreatedAt.Equal(event.CreatedAt) ||
		!slices.Equal(foundTask.Tags, event.Tags) {
		return fmt.Errorf("task data does not match event %d", message.EventID)
	}

	completionService, ok := p.taskService.(TaskCompletionService)
	if !ok {
		return fmt.Errorf("complete task %d: task service does not support completion", event.ID)
	}

	if err := completionService.CompleteTaskContext(ctx, event.ID); err != nil {
		return fmt.Errorf("complete task %d for event %d: %w", event.ID, message.EventID, err)
	}

	return nil
}
