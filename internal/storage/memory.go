package storage

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/Arman9128/go-backend-engineering/internal/task"
)

type MemoryStorage struct {
	mu             sync.RWMutex
	tasks          map[int64]*task.Task
	activities     []task.Activity
	nextID         int64
	nextActivityID int64
}

var (
	_ task.TaskActivityStorage      = (*MemoryStorage)(nil)
	_ task.TaskActorMutationStorage = (*MemoryStorage)(nil)
)

func NewMemoryStorage() *MemoryStorage {
	return &MemoryStorage{
		tasks:          make(map[int64]*task.Task),
		activities:     make([]task.Activity, 0),
		nextID:         1,
		nextActivityID: 1,
	}
}

func (m *MemoryStorage) recordActivityLocked(
	taskID int64,
	actorID *uuid.UUID,
	action string,
	details map[string]any,
) {
	var actorCopy *uuid.UUID
	if actorID != nil {
		value := *actorID
		actorCopy = &value
	}

	detailsCopy := make(map[string]any, len(details))
	for key, value := range details {
		detailsCopy[key] = value
	}

	m.activities = append(m.activities, task.Activity{
		ID:        m.nextActivityID,
		TaskID:    taskID,
		ActorID:   actorCopy,
		Action:    action,
		Details:   detailsCopy,
		CreatedAt: time.Now().UTC(),
	})
	m.nextActivityID++
}

func (m *MemoryStorage) saveTaskLocked(taskData *task.Task, actorID *uuid.UUID) error {
	taskData.ID = m.nextID
	m.nextID++

	taskCopy := *taskData
	if taskData.UserID != nil {
		userID := *taskData.UserID
		taskCopy.UserID = &userID
	}
	taskCopy.Tags = append([]string(nil), taskData.Tags...)
	m.tasks[taskData.ID] = &taskCopy

	m.recordActivityLocked(taskData.ID, actorID, task.ActivityCreated, map[string]any{
		"name":        taskData.Name,
		"description": taskData.Description,
		"status":      taskData.Status,
		"tags":        append([]string(nil), taskData.Tags...),
	})

	fmt.Printf(
		"Task saved in memory: ID=%d, Name=%s, Status=%s\\n",
		taskData.ID,
		taskData.Name,
		taskData.Status,
	)

	return nil
}

func (m *MemoryStorage) Save(taskData *task.Task) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	return m.saveTaskLocked(taskData, nil)
}

func (m *MemoryStorage) SaveForUserContext(ctx context.Context, taskData *task.Task) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if taskData == nil || taskData.UserID == nil || *taskData.UserID == uuid.Nil {
		return fmt.Errorf("save user task: invalid task owner")
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return err
	}
	return m.saveTaskLocked(taskData, taskData.UserID)
}

func (m *MemoryStorage) GetByIDForUserContext(
	ctx context.Context,
	userID uuid.UUID,
	id int64,
) (task.Task, error) {
	if err := ctx.Err(); err != nil {
		return task.Task{}, err
	}
	if userID == uuid.Nil {
		return task.Task{}, fmt.Errorf("get user task: invalid user ID")
	}

	foundTask, err := m.GetByIDContext(ctx, id)
	if err != nil {
		return task.Task{}, err
	}
	if foundTask.UserID == nil || *foundTask.UserID != userID {
		return task.Task{}, fmt.Errorf("get user task %d: %w", id, task.ErrNotFound)
	}
	return foundTask, nil
}

func (m *MemoryStorage) GetByIDForAdminContext(
	ctx context.Context,
	id int64,
) (task.Task, error) {
	return m.GetByIDContext(ctx, id)
}

func (m *MemoryStorage) UpdateStatusForUserContext(
	ctx context.Context,
	userID uuid.UUID,
	id int64,
	status string,
) error {
	if userID == uuid.Nil {
		return fmt.Errorf("update user task: invalid user ID")
	}
	return m.updateStatusTask(ctx, &userID, &userID, id, status)
}

func (m *MemoryStorage) UpdateStatusForAdminContext(
	ctx context.Context,
	id int64,
	status string,
) error {
	return m.updateStatusTask(ctx, nil, nil, id, status)
}

func (m *MemoryStorage) UpdateStatusForAdminActorContext(
	ctx context.Context,
	actorID uuid.UUID,
	id int64,
	status string,
) error {
	if actorID == uuid.Nil {
		return fmt.Errorf("update admin task status: invalid actor ID")
	}
	return m.updateStatusTask(ctx, nil, &actorID, id, status)
}

func (m *MemoryStorage) updateStatusTask(
	ctx context.Context,
	userID, actorID *uuid.UUID,
	id int64,
	status string,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !task.IsValidStatus(status) {
		return fmt.Errorf("invalid task status: %s", status)
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return err
	}

	taskData, exists := m.tasks[id]
	if !exists || (userID != nil && (taskData.UserID == nil || *taskData.UserID != *userID)) {
		return fmt.Errorf("update task status %d: %w", id, task.ErrNotFound)
	}

	oldStatus := taskData.Status
	if oldStatus == status {
		return nil
	}

	taskData.Status = status
	m.recordActivityLocked(id, actorID, task.ActivityStatusChanged, map[string]any{
		"old_status": oldStatus,
		"new_status": status,
	})

	return nil
}

func (m *MemoryStorage) UpdateForUserContext(
	ctx context.Context,
	userID uuid.UUID,
	id int64,
	name, description string,
) error {
	if userID == uuid.Nil {
		return fmt.Errorf("update user task: invalid user ID")
	}
	return m.updateTask(ctx, &userID, &userID, id, name, description)
}

func (m *MemoryStorage) UpdateForAdminContext(
	ctx context.Context,
	id int64,
	name, description string,
) error {
	return m.updateTask(ctx, nil, nil, id, name, description)
}

func (m *MemoryStorage) UpdateForAdminActorContext(
	ctx context.Context,
	actorID uuid.UUID,
	id int64,
	name, description string,
) error {
	if actorID == uuid.Nil {
		return fmt.Errorf("update admin task: invalid actor ID")
	}
	return m.updateTask(ctx, nil, &actorID, id, name, description)
}

func (m *MemoryStorage) updateTask(
	ctx context.Context,
	userID, actorID *uuid.UUID,
	id int64,
	name, description string,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return err
	}

	taskData, exists := m.tasks[id]
	if !exists || (userID != nil && (taskData.UserID == nil || *taskData.UserID != *userID)) {
		return fmt.Errorf("update task %d: %w", id, task.ErrNotFound)
	}
	if taskData.Status != task.StatusPending {
		return fmt.Errorf("update task %d: %w", id, task.ErrInvalidTransition)
	}

	oldName := taskData.Name
	oldDescription := taskData.Description

	taskData.Name = name
	taskData.Description = description

	m.recordActivityLocked(id, actorID, task.ActivityUpdated, map[string]any{
		"name": map[string]any{
			"old": oldName,
			"new": name,
		},
		"description": map[string]any{
			"old": oldDescription,
			"new": description,
		},
	})

	return nil
}

func (m *MemoryStorage) DeleteForUserContext(
	ctx context.Context,
	userID uuid.UUID,
	id int64,
) error {
	if userID == uuid.Nil {
		return fmt.Errorf("delete user task: invalid user ID")
	}
	return m.deleteTask(ctx, &userID, &userID, id)
}

func (m *MemoryStorage) DeleteForAdminContext(ctx context.Context, id int64) error {
	return m.deleteTask(ctx, nil, nil, id)
}

func (m *MemoryStorage) DeleteForAdminActorContext(
	ctx context.Context,
	actorID uuid.UUID,
	id int64,
) error {
	if actorID == uuid.Nil {
		return fmt.Errorf("delete admin task: invalid actor ID")
	}
	return m.deleteTask(ctx, nil, &actorID, id)
}

func (m *MemoryStorage) deleteTask(
	ctx context.Context,
	userID, actorID *uuid.UUID,
	id int64,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return err
	}

	taskData, exists := m.tasks[id]
	if !exists || (userID != nil && (taskData.UserID == nil || *taskData.UserID != *userID)) {
		return fmt.Errorf("delete task %d: %w", id, task.ErrNotFound)
	}

	var ownerID any
	if taskData.UserID != nil {
		ownerID = taskData.UserID.String()
	}

	m.recordActivityLocked(id, actorID, task.ActivityDeleted, map[string]any{
		"name":        taskData.Name,
		"description": taskData.Description,
		"status":      taskData.Status,
		"user_id":     ownerID,
	})

	delete(m.tasks, id)
	return nil
}

func (m *MemoryStorage) ListForUserContext(
	ctx context.Context,
	userID uuid.UUID,
	limit, offset int,
) ([]task.Task, int, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	if userID == uuid.Nil {
		return nil, 0, fmt.Errorf("list user tasks: invalid user ID")
	}
	return m.listTasks(ctx, &userID, limit, offset)
}

func (m *MemoryStorage) ListForAdminContext(
	ctx context.Context,
	limit, offset int,
) ([]task.Task, int, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	return m.listTasks(ctx, nil, limit, offset)
}

func (m *MemoryStorage) listTasks(
	ctx context.Context,
	userID *uuid.UUID,
	limit, offset int,
) ([]task.Task, int, error) {
	if limit < 1 || limit > task.MaxTaskListLimit || offset < 0 {
		return nil, 0, fmt.Errorf("list tasks: invalid pagination")
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	items := make([]task.Task, 0)
	for _, taskData := range m.tasks {
		if err := ctx.Err(); err != nil {
			return nil, 0, err
		}
		if userID != nil &&
			(taskData.UserID == nil || *taskData.UserID != *userID) {
			continue
		}

		taskCopy := *taskData
		if taskData.UserID != nil {
			ownerID := *taskData.UserID
			taskCopy.UserID = &ownerID
		}
		if taskData.Tags != nil {
			taskCopy.Tags = append([]string(nil), taskData.Tags...)
		}
		items = append(items, taskCopy)
	}

	sort.Slice(items, func(i, j int) bool {
		if items[i].CreatedAt.Equal(items[j].CreatedAt) {
			return items[i].ID > items[j].ID
		}
		return items[i].CreatedAt.After(items[j].CreatedAt)
	})

	total := len(items)
	if offset >= total {
		return []task.Task{}, total, nil
	}

	end := total
	if limit < total-offset {
		end = offset + limit
	}

	return items[offset:end], total, nil
}

func (m *MemoryStorage) ListActivityForUserContext(
	ctx context.Context,
	userID uuid.UUID,
	taskID int64,
	limit, offset int,
) ([]task.Activity, int, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	if userID == uuid.Nil {
		return nil, 0, fmt.Errorf("list user task activity: invalid user ID")
	}
	if taskID < 1 {
		return nil, 0, fmt.Errorf("list user task activity: invalid task ID")
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}

	taskData, exists := m.tasks[taskID]
	if !exists || taskData.UserID == nil || *taskData.UserID != userID {
		return []task.Activity{}, 0, nil
	}

	return m.listActivityLocked(ctx, taskID, limit, offset)
}

func (m *MemoryStorage) ListActivityForAdminContext(
	ctx context.Context,
	taskID int64,
	limit, offset int,
) ([]task.Activity, int, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	if taskID < 1 {
		return nil, 0, fmt.Errorf("list admin task activity: invalid task ID")
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	return m.listActivityLocked(ctx, taskID, limit, offset)
}

func (m *MemoryStorage) listActivityLocked(
	ctx context.Context,
	taskID int64,
	limit, offset int,
) ([]task.Activity, int, error) {
	if limit < 1 || limit > task.MaxTaskListLimit || offset < 0 {
		return nil, 0, fmt.Errorf("list task activity: invalid pagination")
	}

	items := make([]task.Activity, 0)
	for _, activity := range m.activities {
		if err := ctx.Err(); err != nil {
			return nil, 0, err
		}
		if activity.TaskID == taskID {
			items = append(items, cloneActivity(activity))
		}
	}

	sort.Slice(items, func(i, j int) bool {
		if items[i].CreatedAt.Equal(items[j].CreatedAt) {
			return items[i].ID > items[j].ID
		}
		return items[i].CreatedAt.After(items[j].CreatedAt)
	})

	total := len(items)
	if offset >= total {
		return []task.Activity{}, total, nil
	}

	end := total
	if limit < total-offset {
		end = offset + limit
	}

	return items[offset:end], total, nil
}

func cloneActivity(activity task.Activity) task.Activity {
	if activity.ActorID != nil {
		actorID := *activity.ActorID
		activity.ActorID = &actorID
	}
	activity.Details = cloneActivityDetails(activity.Details).(map[string]any)
	return activity
}

func cloneActivityDetails(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		cloned := make(map[string]any, len(typed))
		for key, item := range typed {
			cloned[key] = cloneActivityDetails(item)
		}
		return cloned
	case []any:
		cloned := make([]any, len(typed))
		for index, item := range typed {
			cloned[index] = cloneActivityDetails(item)
		}
		return cloned
	case []string:
		return append([]string(nil), typed...)
	default:
		return value
	}
}

func (m *MemoryStorage) GetByID(id int64) (task.Task, error) {
	return m.GetByIDContext(context.Background(), id)
}

func (m *MemoryStorage) GetByIDContext(ctx context.Context, id int64) (task.Task, error) {
	if err := ctx.Err(); err != nil {
		return task.Task{}, err
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	taskData, exists := m.tasks[id]
	if !exists {
		return task.Task{}, fmt.Errorf("get task %d: %w", id, task.ErrNotFound)
	}

	taskCopy := *taskData
	if taskData.UserID != nil {
		userID := *taskData.UserID
		taskCopy.UserID = &userID
	}

	if taskData.Tags != nil {
		taskCopy.Tags = make([]string, len(taskData.Tags))
		copy(taskCopy.Tags, taskData.Tags)
	}

	return taskCopy, nil
}

func (m *MemoryStorage) UpdateStatus(id int64, status string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	taskData, exists := m.tasks[id]
	if !exists {
		return fmt.Errorf("update task %d: %w", id, task.ErrNotFound)
	}

	if !task.IsValidStatus(status) {
		return fmt.Errorf("invalid task status: %s", status)
	}

	taskData.Status = status

	return nil
}

func (m *MemoryStorage) CompleteTaskContext(ctx context.Context, id int64) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return err
	}

	taskData, exists := m.tasks[id]
	if !exists {
		return fmt.Errorf("complete task %d: %w", id, task.ErrNotFound)
	}

	if taskData.Status == task.StatusCompleted {
		return nil
	}

	if taskData.Status != task.StatusPending {
		return fmt.Errorf(
			"complete task %d from status %q: %w",
			id,
			taskData.Status,
			task.ErrInvalidTransition,
		)
	}

	oldStatus := taskData.Status
	taskData.Status = task.StatusCompleted

	m.recordActivityLocked(id, nil, task.ActivityStatusChanged, map[string]any{
		"old_status": oldStatus,
		"new_status": task.StatusCompleted,
	})

	return nil
}
