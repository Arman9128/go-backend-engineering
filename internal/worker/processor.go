package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/Arman9128/go-backend-engineering/internal/queue"
	"github.com/Arman9128/go-backend-engineering/internal/task"
)

type EventProcessor interface {
	Process(ctx context.Context, message queue.Message) error
}

// TaskService is what the processor needs from the task service. The
// worker records that it handled a task; it does not change the task's
// status, which belongs to the board's workflow.
type TaskService interface {
	GetTaskByIDContext(ctx context.Context, id int64) (task.Task, error)
	MarkTaskProcessed(ctx context.Context, id int64) error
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
	CreatedAt   time.Time `json:"created_at"`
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

	if event.CreatedAt.IsZero() {
		return fmt.Errorf("task creation time cannot be zero")
	}

	foundTask, err := p.taskService.GetTaskByIDContext(ctx, event.ID)
	if errors.Is(err, task.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("get task %d for event %d: %w", event.ID, message.EventID, err)
	}

	// Only fields that never change identify the task: its name and
	// description may have been edited since the event was written, and
	// the task is still the one the event describes.
	if foundTask.ID != event.ID || !foundTask.CreatedAt.Equal(event.CreatedAt) {
		return fmt.Errorf("task %d does not match event %d", event.ID, message.EventID)
	}

	if err := p.taskService.MarkTaskProcessed(ctx, event.ID); err != nil {
		return fmt.Errorf("mark task %d processed for event %d: %w", event.ID, message.EventID, err)
	}

	return nil
}
