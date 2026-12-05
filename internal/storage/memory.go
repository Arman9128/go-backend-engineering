package storage

import (
	"context"
	"fmt"
	"sort"
	"sync"

	"github.com/google/uuid"

	"github.com/Arman9128/go-backend-engineering/internal/task"
)

type MemoryStorage struct {
	mu     sync.RWMutex
	tasks  map[int64]*task.Task
	nextID int64
}

func NewMemoryStorage() *MemoryStorage {
	return &MemoryStorage{
		tasks:  make(map[int64]*task.Task),
		nextID: 1,
	}
}

func (m *MemoryStorage) Save(taskData *task.Task) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	taskData.ID = m.nextID
	m.nextID++

	taskCopy := *taskData
	if taskData.UserID != nil {
		userID := *taskData.UserID
		taskCopy.UserID = &userID
	}
	taskCopy.Tags = make([]string, len(taskData.Tags))
	copy(taskCopy.Tags, taskData.Tags)
	m.tasks[taskData.ID] = &taskCopy

	fmt.Printf(
		"Task saved in memory: ID=%d, Name=%s, Status=%s\n",
		taskData.ID,
		taskData.Name,
		taskData.Status,
	)

	return nil
}

func (m *MemoryStorage) SaveForUserContext(ctx context.Context, taskData *task.Task) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if taskData == nil || taskData.UserID == nil || *taskData.UserID == uuid.Nil {
		return fmt.Errorf("save user task: invalid task owner")
	}
	return m.Save(taskData)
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
	if err := ctx.Err(); err != nil {
		return err
	}
	if userID == uuid.Nil {
		return fmt.Errorf("update user task: invalid user ID")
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
	if !exists || taskData.UserID == nil || *taskData.UserID != userID {
		return fmt.Errorf("update user task %d: %w", id, task.ErrNotFound)
	}
	taskData.Status = status
	return nil
}

func (m *MemoryStorage) UpdateStatusForAdminContext(
	ctx context.Context,
	id int64,
	status string,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return m.UpdateStatus(id, status)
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
        return m.updateTask(ctx, &userID, id, name, description)
}

func (m *MemoryStorage) UpdateForAdminContext(
        ctx context.Context,
        id int64,
        name, description string,
) error {
        return m.updateTask(ctx, nil, id, name, description)
}

func (m *MemoryStorage) updateTask(
        ctx context.Context,
        userID *uuid.UUID,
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

        taskData.Name = name
        taskData.Description = description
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
        return m.deleteTask(ctx, &userID, id)
}

func (m *MemoryStorage) DeleteForAdminContext(ctx context.Context, id int64) error {
        return m.deleteTask(ctx, nil, id)
}

func (m *MemoryStorage) deleteTask(
        ctx context.Context,
        userID *uuid.UUID,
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

	taskData.Status = task.StatusCompleted

	return nil
}
