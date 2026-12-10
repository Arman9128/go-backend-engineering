package storage

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/Arman9128/go-backend-engineering/internal/task"
)

type MemoryStorage struct {
	mu             sync.RWMutex
	tasks          map[int64]*task.Task
	boards         map[int64]*task.Board
	activities     []task.Activity
	nextID         int64
	nextBoardID    int64
	nextActivityID int64
}

var (
	_ task.TaskActivityStorage      = (*MemoryStorage)(nil)
	_ task.TaskActorMutationStorage = (*MemoryStorage)(nil)
	_ task.BoardStorage             = (*MemoryStorage)(nil)
)

func NewMemoryStorage() *MemoryStorage {
	return &MemoryStorage{
		tasks:          make(map[int64]*task.Task),
		boards:         make(map[int64]*task.Board),
		activities:     make([]task.Activity, 0),
		nextID:         1,
		nextBoardID:    1,
		nextActivityID: 1,
	}
}

func (m *MemoryStorage) ensureDefaultBoardLocked(userID uuid.UUID) int64 {
	for id, board := range m.boards {
		if board.UserID == userID && board.IsDefault {
			return id
		}
	}

	now := time.Now().UTC()
	board := &task.Board{
		ID:        m.nextBoardID,
		UserID:    userID,
		Name:      "My Board",
		IsDefault: true,
		CreatedAt: now,
		UpdatedAt: now,
	}
	m.boards[board.ID] = board
	m.nextBoardID++
	return board.ID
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
	var nextPosition int64

	for _, existing := range m.tasks {
		sameBoard := existing.BoardID == nil && taskData.BoardID == nil
		if existing.BoardID != nil && taskData.BoardID != nil {
			sameBoard = *existing.BoardID == *taskData.BoardID
		}

		if sameBoard && existing.Status == taskData.Status && existing.Position >= nextPosition {
			nextPosition = existing.Position + 1
		}
	}

	taskData.Position = nextPosition
	taskData.ID = m.nextID
	m.nextID++

	taskCopy := *taskData
	if taskData.UserID != nil {
		userID := *taskData.UserID
		taskCopy.UserID = &userID
	}
	taskCopy.Tags = append([]string(nil), taskData.Tags...)
	if taskData.BoardID != nil {
		boardID := *taskData.BoardID
		taskCopy.BoardID = &boardID
	}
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

	if taskData.BoardID == nil {
		boardID := m.ensureDefaultBoardLocked(*taskData.UserID)
		taskData.BoardID = &boardID
	} else {
		board, ok := m.boards[*taskData.BoardID]
		if !ok || board.UserID != *taskData.UserID {
			return task.ErrBoardNotFound
		}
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
		if taskData.BoardID != nil {
			boardID := *taskData.BoardID
			taskCopy.BoardID = &boardID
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
	if taskData.BoardID != nil {
		boardID := *taskData.BoardID
		taskCopy.BoardID = &boardID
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

func (m *MemoryStorage) CreateBoardForUserContext(
	ctx context.Context,
	userID uuid.UUID,
	name string,
) (task.Board, error) {
	if err := ctx.Err(); err != nil {
		return task.Board{}, err
	}
	if userID == uuid.Nil || name == "" {
		return task.Board{}, fmt.Errorf("create board: invalid user ID or name")
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return task.Board{}, err
	}

	now := time.Now().UTC()
	board := task.Board{
		ID:        m.nextBoardID,
		UserID:    userID,
		Name:      name,
		IsDefault: false,
		CreatedAt: now,
		UpdatedAt: now,
	}
	m.boards[board.ID] = &board
	m.nextBoardID++

	return board, nil
}

func (m *MemoryStorage) ListBoardsForUserContext(
	ctx context.Context,
	userID uuid.UUID,
) ([]task.Board, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if userID == uuid.Nil {
		return nil, fmt.Errorf("list user boards: invalid user ID")
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	items := make([]task.Board, 0)
	for _, board := range m.boards {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if board.UserID == userID {
			boardCopy := *board
			for _, taskData := range m.tasks {
				if taskData.BoardID != nil && *taskData.BoardID == board.ID {
					boardCopy.TaskCount++
				}
			}
			items = append(items, boardCopy)
		}
	}

	sort.Slice(items, func(i, j int) bool {
		if items[i].CreatedAt.Equal(items[j].CreatedAt) {
			return items[i].ID > items[j].ID
		}
		return items[i].CreatedAt.After(items[j].CreatedAt)
	})

	return items, nil
}

func (m *MemoryStorage) ListBoardsForAdminContext(
	ctx context.Context,
) ([]task.Board, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	items := make([]task.Board, 0, len(m.boards))
	for _, board := range m.boards {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		boardCopy := *board
		for _, taskData := range m.tasks {
			if taskData.BoardID != nil && *taskData.BoardID == board.ID {
				boardCopy.TaskCount++
			}
		}
		items = append(items, boardCopy)
	}

	sort.Slice(items, func(i, j int) bool {
		if items[i].CreatedAt.Equal(items[j].CreatedAt) {
			return items[i].ID > items[j].ID
		}
		return items[i].CreatedAt.After(items[j].CreatedAt)
	})

	return items, nil
}

func (m *MemoryStorage) ListTasksForUserBoardContext(
	ctx context.Context,
	userID uuid.UUID,
	boardID int64,
	limit, offset int,
) ([]task.Task, int, error) {
	return m.listBoardTasks(ctx, &userID, boardID, limit, offset)
}

func (m *MemoryStorage) ListTasksForAdminBoardContext(
	ctx context.Context,
	boardID int64,
	limit, offset int,
) ([]task.Task, int, error) {
	return m.listBoardTasks(ctx, nil, boardID, limit, offset)
}

func (m *MemoryStorage) listBoardTasks(
	ctx context.Context,
	userID *uuid.UUID,
	boardID int64,
	limit, offset int,
) ([]task.Task, int, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	if boardID < 1 {
		return nil, 0, fmt.Errorf("list board tasks: invalid board ID")
	}
	if limit < 1 || limit > task.MaxTaskListLimit || offset < 0 {
		return nil, 0, fmt.Errorf("list board tasks: invalid pagination")
	}
	if userID != nil && *userID == uuid.Nil {
		return nil, 0, fmt.Errorf("list user board tasks: invalid user ID")
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	board, exists := m.boards[boardID]
	if !exists || (userID != nil && board.UserID != *userID) {
		return nil, 0, task.ErrBoardNotFound
	}

	items := make([]task.Task, 0)
	for _, taskData := range m.tasks {
		if err := ctx.Err(); err != nil {
			return nil, 0, err
		}
		if taskData.BoardID == nil || *taskData.BoardID != boardID {
			continue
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
		if taskData.BoardID != nil {
			boardIDCopy := *taskData.BoardID
			taskCopy.BoardID = &boardIDCopy
		}
		if taskData.Tags != nil {
			taskCopy.Tags = append([]string(nil), taskData.Tags...)
		}
		items = append(items, taskCopy)
	}

	sort.Slice(items, func(i, j int) bool {
		if items[i].Position == items[j].Position {
			return items[i].ID < items[j].ID
		}
		return items[i].Position < items[j].Position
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

func (m *MemoryStorage) ReorderTasksForUserContext(
	ctx context.Context,
	userID uuid.UUID,
	boardID int64,
	status string,
	taskIDs []int64,
) error {
	if userID == uuid.Nil {
		return fmt.Errorf("reorder user board tasks: invalid user ID")
	}
	return m.reorderBoardTasks(ctx, &userID, boardID, status, taskIDs)
}

func (m *MemoryStorage) ReorderTasksForAdminContext(
	ctx context.Context,
	boardID int64,
	status string,
	taskIDs []int64,
) error {
	return m.reorderBoardTasks(ctx, nil, boardID, status, taskIDs)
}

func (m *MemoryStorage) reorderBoardTasks(
	ctx context.Context,
	userID *uuid.UUID,
	boardID int64,
	status string,
	taskIDs []int64,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	board, exists := m.boards[boardID]
	if !exists || (userID != nil && board.UserID != *userID) {
		return task.ErrBoardNotFound
	}

	columnTasks := make(map[int64]*task.Task)
	for id, taskData := range m.tasks {
		if taskData.BoardID == nil || *taskData.BoardID != boardID ||
			taskData.Status != status {
			continue
		}
		if userID != nil &&
			(taskData.UserID == nil || *taskData.UserID != *userID) {
			continue
		}
		columnTasks[id] = taskData
	}

	if len(columnTasks) != len(taskIDs) {
		return fmt.Errorf("reorder board tasks: task list does not match column contents")
	}

	seen := make(map[int64]struct{}, len(taskIDs))
	for _, id := range taskIDs {
		if err := ctx.Err(); err != nil {
			return err
		}

		if _, duplicate := seen[id]; duplicate {
			return fmt.Errorf("reorder board tasks: duplicate task ID %d", id)
		}
		seen[id] = struct{}{}

		if _, exists := columnTasks[id]; !exists {
			return fmt.Errorf("reorder board tasks: task %d does not belong to this column", id)
		}
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	for position, id := range taskIDs {
		columnTasks[id].Position = int64(position)
	}

	return nil
}

func (m *MemoryStorage) MoveTaskForUserContext(
	ctx context.Context,
	userID uuid.UUID,
	move task.TaskMove,
) error {
	if userID == uuid.Nil {
		return fmt.Errorf("move user task: invalid user ID")
	}
	return m.moveTask(ctx, &userID, &userID, move)
}

func (m *MemoryStorage) MoveTaskForAdminContext(
	ctx context.Context,
	actorID uuid.UUID,
	move task.TaskMove,
) error {
	if actorID == uuid.Nil {
		return fmt.Errorf("move admin task: invalid actor ID")
	}
	return m.moveTask(ctx, nil, &actorID, move)
}

func (m *MemoryStorage) moveTask(
	ctx context.Context,
	userID, actorID *uuid.UUID,
	move task.TaskMove,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !task.IsValidStatus(move.Status) {
		return fmt.Errorf("move task: invalid status %q: %w", move.Status, task.ErrInvalidMove)
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	board, exists := m.boards[move.BoardID]
	if !exists || (userID != nil && board.UserID != *userID) {
		return fmt.Errorf("board %d: %w", move.BoardID, task.ErrBoardNotFound)
	}

	moved, exists := m.tasks[move.TaskID]
	if !exists ||
		moved.BoardID == nil || *moved.BoardID != move.BoardID ||
		(userID != nil && (moved.UserID == nil || *moved.UserID != *userID)) {
		return fmt.Errorf("move task %d: %w", move.TaskID, task.ErrNotFound)
	}

	columnIDs := m.columnTaskIDsLocked(move.BoardID, move.Status, userID)
	statusChanged := moved.Status != move.Status
	expectedIDs := columnIDs
	if statusChanged {
		expectedIDs = append(slices.Clone(columnIDs), move.TaskID)
	}
	if !sameTaskIDSet(expectedIDs, move.TaskIDs) {
		return fmt.Errorf("move task %d: %w", move.TaskID, task.ErrOrderConflict)
	}
	if !statusChanged && slices.Equal(columnIDs, move.TaskIDs) {
		return nil
	}

	oldStatus, oldPosition := moved.Status, moved.Position
	moved.Status = move.Status
	for position, id := range move.TaskIDs {
		m.tasks[id].Position = int64(position)
	}
	if statusChanged {
		for position, id := range m.columnTaskIDsLocked(move.BoardID, oldStatus, userID) {
			m.tasks[id].Position = int64(position)
		}
	}

	m.recordActivityLocked(move.TaskID, actorID, task.ActivityMoved, map[string]any{
		"old_status":   oldStatus,
		"new_status":   move.Status,
		"old_position": oldPosition,
		"new_position": moved.Position,
	})
	return nil
}

// columnTaskIDsLocked returns the IDs of one status column of a board in
// display order. The caller must hold m.mu.
func (m *MemoryStorage) columnTaskIDsLocked(boardID int64, status string, userID *uuid.UUID) []int64 {
	column := make([]*task.Task, 0)
	for _, taskData := range m.tasks {
		if taskData.BoardID == nil || *taskData.BoardID != boardID || taskData.Status != status {
			continue
		}
		if userID != nil && (taskData.UserID == nil || *taskData.UserID != *userID) {
			continue
		}
		column = append(column, taskData)
	}

	slices.SortFunc(column, func(a, b *task.Task) int {
		if a.Position != b.Position {
			return cmp.Compare(a.Position, b.Position)
		}
		return cmp.Compare(a.ID, b.ID)
	})

	ids := make([]int64, len(column))
	for i, taskData := range column {
		ids[i] = taskData.ID
	}
	return ids
}

var (
	_ task.TaskOrderingStorage = (*MemoryStorage)(nil)
	_ task.TaskMoveStorage     = (*MemoryStorage)(nil)
)
