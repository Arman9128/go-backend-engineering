package task

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

type Storage interface {
	Save(task *Task) error
	GetByID(id int64) (Task, error)
	UpdateStatus(id int64, status string) error
}

type ContextStorage interface {
	GetByIDContext(ctx context.Context, id int64) (Task, error)
}

type TaskCompletionStorage interface {
	CompleteTaskContext(ctx context.Context, id int64) error
}

type OwnedTaskStorage interface {
	SaveForUserContext(ctx context.Context, taskData *Task) error
	GetByIDForUserContext(ctx context.Context, userID uuid.UUID, id int64) (Task, error)
	GetByIDForAdminContext(ctx context.Context, id int64) (Task, error)
	UpdateStatusForUserContext(ctx context.Context, userID uuid.UUID, id int64, status string) error
	UpdateStatusForAdminContext(ctx context.Context, id int64, status string) error
}

const MaxTaskListLimit = 100

type TaskListStorage interface {
	ListForUserContext(ctx context.Context, userID uuid.UUID, limit, offset int) ([]Task, int, error)
	ListForAdminContext(ctx context.Context, limit, offset int) ([]Task, int, error)
}

type BoardStorage interface {
	CreateBoardForUserContext(ctx context.Context, userID uuid.UUID, name string) (Board, error)
	ListBoardsForUserContext(ctx context.Context, userID uuid.UUID) ([]Board, error)
	ListBoardsForAdminContext(ctx context.Context) ([]Board, error)
	ListTasksForUserBoardContext(ctx context.Context, userID uuid.UUID, boardID int64, limit, offset int) ([]Task, int, error)
	ListTasksForAdminBoardContext(ctx context.Context, boardID int64, limit, offset int) ([]Task, int, error)
}

type TaskOrderingStorage interface {
	ReorderTasksForUserContext(ctx context.Context, userID uuid.UUID, boardID int64, status string, taskIDs []int64) error
	ReorderTasksForAdminContext(ctx context.Context, boardID int64, status string, taskIDs []int64) error
}

type TaskMoveStorage interface {
	MoveTaskForUserContext(ctx context.Context, userID uuid.UUID, move TaskMove) error
	MoveTaskForAdminContext(ctx context.Context, actorID uuid.UUID, move TaskMove) error
}

type TaskMutationStorage interface {
	UpdateForUserContext(ctx context.Context, userID uuid.UUID, id int64, name, description string) error
	UpdateForAdminContext(ctx context.Context, id int64, name, description string) error
	DeleteForUserContext(ctx context.Context, userID uuid.UUID, id int64) error
	DeleteForAdminContext(ctx context.Context, id int64) error
}

type TaskActivityStorage interface {
	ListActivityForUserContext(ctx context.Context, userID uuid.UUID, taskID int64, limit, offset int) ([]Activity, int, error)
	ListActivityForAdminContext(ctx context.Context, taskID int64, limit, offset int) ([]Activity, int, error)
}

func (s *Service) ListUserTaskActivity(
	ctx context.Context,
	userID uuid.UUID,
	taskID int64,
	limit, offset int,
) ([]Activity, int, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	if userID == uuid.Nil || taskID <= 0 {
		return nil, 0, fmt.Errorf("list user task activity: invalid user or task ID")
	}
	if limit < 1 || limit > MaxTaskListLimit || offset < 0 {
		return nil, 0, fmt.Errorf("list user task activity: invalid pagination")
	}

	storage, ok := s.storage.(TaskActivityStorage)
	if !ok {
		return nil, 0, fmt.Errorf("list user task activity: storage does not support activity listing")
	}

	items, total, err := storage.ListActivityForUserContext(ctx, userID, taskID, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list activity for task %d: %w", taskID, err)
	}
	return items, total, nil
}

func (s *Service) ListAnyTaskActivity(
	ctx context.Context,
	taskID int64,
	limit, offset int,
) ([]Activity, int, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	if taskID <= 0 {
		return nil, 0, fmt.Errorf("list task activity: invalid task ID")
	}
	if limit < 1 || limit > MaxTaskListLimit || offset < 0 {
		return nil, 0, fmt.Errorf("list task activity: invalid pagination")
	}

	storage, ok := s.storage.(TaskActivityStorage)
	if !ok {
		return nil, 0, fmt.Errorf("list task activity: storage does not support activity listing")
	}

	items, total, err := storage.ListActivityForAdminContext(ctx, taskID, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list activity for task %d: %w", taskID, err)
	}
	return items, total, nil
}

type TaskActorMutationStorage interface {
	UpdateStatusForAdminActorContext(ctx context.Context, actorID uuid.UUID, id int64, status string) error
	UpdateForAdminActorContext(ctx context.Context, actorID uuid.UUID, id int64, name, description string) error
	DeleteForAdminActorContext(ctx context.Context, actorID uuid.UUID, id int64) error
}

type Service struct {
	Name    string
	storage Storage
}

func NewService(name string, storage Storage) *Service {
	return &Service{
		Name:    name,
		storage: storage,
	}
}

func (s *Service) SubmitTask(taskName string) (*Task, error) {
	return s.SubmitTaskWithTags(taskName, nil)
}

func (s *Service) SubmitTaskWithTags(taskName string, tags []string) (*Task, error) {
	return s.SubmitTaskWithDetails(taskName, "", tags)
}

func (s *Service) SubmitTaskWithDetails(taskName, description string, tags []string) (*Task, error) {
	taskName = strings.TrimSpace(taskName)
	if taskName == "" {
		return nil, fmt.Errorf("task name cannot be empty")
	}

	newTask := &Task{
		Name:        taskName,
		Description: strings.TrimSpace(description),
		Status:      StatusPending,
		CreatedAt:   time.Now().UTC(),
		Tags:        append([]string(nil), tags...),
	}

	if err := s.storage.Save(newTask); err != nil {
		return nil, fmt.Errorf("submit task %q: %w", taskName, err)
	}

	return newTask, nil
}

func (s *Service) SubmitUserTask(
	ctx context.Context,
	userID uuid.UUID,
	taskName string,
	tags []string,
) (*Task, error) {
	return s.SubmitUserTaskWithDetails(ctx, userID, taskName, "", tags)
}

func (s *Service) SubmitUserTaskWithDetails(
	ctx context.Context,
	userID uuid.UUID,
	taskName string,
	description string,
	tags []string,
) (*Task, error) {
	return s.SubmitUserTaskWithDetailsInBoard(ctx, userID, nil, taskName, description, tags)
}

func (s *Service) SubmitUserTaskWithDetailsInBoard(
	ctx context.Context,
	userID uuid.UUID,
	boardID *int64,
	taskName string,
	description string,
	tags []string,
) (*Task, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	taskName = strings.TrimSpace(taskName)
	if taskName == "" {
		return nil, fmt.Errorf("task name cannot be empty")
	}
	if userID == uuid.Nil {
		return nil, fmt.Errorf("submit user task: invalid user ID")
	}
	if boardID != nil && *boardID <= 0 {
		return nil, fmt.Errorf("submit user task: invalid board ID")
	}

	storage, ok := s.storage.(OwnedTaskStorage)
	if !ok {
		return nil, fmt.Errorf("submit user task: storage does not support ownership")
	}

	userIDCopy := userID
	newTask := &Task{
		UserID:      &userIDCopy,
		Name:        taskName,
		Description: strings.TrimSpace(description),
		Status:      StatusPending,
		CreatedAt:   time.Now().UTC(),
		Tags:        append([]string(nil), tags...),
	}
	if boardID != nil {
		boardIDCopy := *boardID
		newTask.BoardID = &boardIDCopy
	}

	if err := storage.SaveForUserContext(ctx, newTask); err != nil {
		return nil, fmt.Errorf("submit user task %q: %w", taskName, err)
	}
	return newTask, nil
}

func (s *Service) GetUserTask(ctx context.Context, userID uuid.UUID, id int64) (Task, error) {
	if err := ctx.Err(); err != nil {
		return Task{}, err
	}
	if userID == uuid.Nil || id <= 0 {
		return Task{}, fmt.Errorf("get user task: invalid user or task ID")
	}

	storage, ok := s.storage.(OwnedTaskStorage)
	if !ok {
		return Task{}, fmt.Errorf("get user task: storage does not support ownership")
	}
	foundTask, err := storage.GetByIDForUserContext(ctx, userID, id)
	if err != nil {
		return Task{}, fmt.Errorf("get user task %d: %w", id, err)
	}
	return foundTask, nil
}

func (s *Service) GetAnyTask(ctx context.Context, id int64) (Task, error) {
	if err := ctx.Err(); err != nil {
		return Task{}, err
	}
	if id <= 0 {
		return Task{}, fmt.Errorf("get task: invalid ID %d", id)
	}

	storage, ok := s.storage.(OwnedTaskStorage)
	if !ok {
		return Task{}, fmt.Errorf("get task: storage does not support ownership")
	}
	foundTask, err := storage.GetByIDForAdminContext(ctx, id)
	if err != nil {
		return Task{}, fmt.Errorf("get task %d: %w", id, err)
	}
	return foundTask, nil
}

func (s *Service) ListUserTasks(
	ctx context.Context,
	userID uuid.UUID,
	limit, offset int,
) ([]Task, int, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	if userID == uuid.Nil {
		return nil, 0, fmt.Errorf("list user tasks: invalid user ID")
	}
	if limit < 1 || limit > MaxTaskListLimit || offset < 0 {
		return nil, 0, fmt.Errorf("list user tasks: invalid pagination")
	}

	storage, ok := s.storage.(TaskListStorage)
	if !ok {
		return nil, 0, fmt.Errorf("list user tasks: storage does not support task listing")
	}

	items, total, err := storage.ListForUserContext(ctx, userID, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list user tasks: %w", err)
	}
	return items, total, nil
}

func (s *Service) ListAnyTasks(
	ctx context.Context,
	limit, offset int,
) ([]Task, int, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	if limit < 1 || limit > MaxTaskListLimit || offset < 0 {
		return nil, 0, fmt.Errorf("list tasks: invalid pagination")
	}

	storage, ok := s.storage.(TaskListStorage)
	if !ok {
		return nil, 0, fmt.Errorf("list tasks: storage does not support task listing")
	}

	items, total, err := storage.ListForAdminContext(ctx, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list tasks: %w", err)
	}
	return items, total, nil
}

func (s *Service) CreateUserBoard(ctx context.Context, userID uuid.UUID, name string) (Board, error) {
	if err := ctx.Err(); err != nil {
		return Board{}, err
	}
	if userID == uuid.Nil {
		return Board{}, fmt.Errorf("create user board: invalid user ID")
	}

	name = strings.TrimSpace(name)
	if name == "" {
		return Board{}, fmt.Errorf("create user board: board name cannot be empty")
	}
	if len(name) > 100 {
		return Board{}, fmt.Errorf("create user board: board name exceeds 100 characters")
	}

	storage, ok := s.storage.(BoardStorage)
	if !ok {
		return Board{}, fmt.Errorf("create user board: storage does not support board creation")
	}

	board, err := storage.CreateBoardForUserContext(ctx, userID, name)
	if err != nil {
		return Board{}, fmt.Errorf("create user board: %w", err)
	}
	return board, nil
}

func (s *Service) ListUserBoards(ctx context.Context, userID uuid.UUID) ([]Board, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if userID == uuid.Nil {
		return nil, fmt.Errorf("list user boards: invalid user ID")
	}

	storage, ok := s.storage.(BoardStorage)
	if !ok {
		return nil, fmt.Errorf("list user boards: storage does not support board listing")
	}

	boards, err := storage.ListBoardsForUserContext(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list user boards: %w", err)
	}
	return boards, nil
}

func (s *Service) ListAnyBoards(ctx context.Context) ([]Board, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	storage, ok := s.storage.(BoardStorage)
	if !ok {
		return nil, fmt.Errorf("list boards: storage does not support board listing")
	}

	boards, err := storage.ListBoardsForAdminContext(ctx)
	if err != nil {
		return nil, fmt.Errorf("list boards: %w", err)
	}
	return boards, nil
}

func (s *Service) ListUserBoardTasks(
	ctx context.Context,
	userID uuid.UUID,
	boardID int64,
	limit, offset int,
) ([]Task, int, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	if userID == uuid.Nil || boardID <= 0 {
		return nil, 0, fmt.Errorf("list user board tasks: invalid user or board ID")
	}
	if limit < 1 || limit > MaxTaskListLimit || offset < 0 {
		return nil, 0, fmt.Errorf("list user board tasks: invalid pagination")
	}

	storage, ok := s.storage.(BoardStorage)
	if !ok {
		return nil, 0, fmt.Errorf("list user board tasks: storage does not support board task listing")
	}

	items, total, err := storage.ListTasksForUserBoardContext(ctx, userID, boardID, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list tasks for board %d: %w", boardID, err)
	}
	return items, total, nil
}

func (s *Service) ListAnyBoardTasks(
	ctx context.Context,
	boardID int64,
	limit, offset int,
) ([]Task, int, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	if boardID <= 0 {
		return nil, 0, fmt.Errorf("list board tasks: invalid board ID")
	}
	if limit < 1 || limit > MaxTaskListLimit || offset < 0 {
		return nil, 0, fmt.Errorf("list board tasks: invalid pagination")
	}

	storage, ok := s.storage.(BoardStorage)
	if !ok {
		return nil, 0, fmt.Errorf("list board tasks: storage does not support board task listing")
	}

	items, total, err := storage.ListTasksForAdminBoardContext(ctx, boardID, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list tasks for board %d: %w", boardID, err)
	}
	return items, total, nil
}

func validateTaskOrder(boardID int64, status string, taskIDs []int64) error {
	if boardID <= 0 {
		return fmt.Errorf("reorder board tasks: invalid board ID")
	}

	if !IsValidStatus(status) {
		return fmt.Errorf("reorder board tasks: invalid column status %q", status)
	}

	if len(taskIDs) > MaxTaskListLimit {
		return fmt.Errorf("reorder board tasks: too many task IDs")
	}

	seen := make(map[int64]struct{}, len(taskIDs))
	for _, id := range taskIDs {
		if id <= 0 {
			return fmt.Errorf("reorder board tasks: invalid task ID")
		}
		if _, exists := seen[id]; exists {
			return fmt.Errorf("reorder board tasks: duplicate task ID %d", id)
		}
		seen[id] = struct{}{}
	}

	return nil
}

func (s *Service) ReorderUserBoardTasks(
	ctx context.Context,
	userID uuid.UUID,
	boardID int64,
	status string,
	taskIDs []int64,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if userID == uuid.Nil {
		return fmt.Errorf("reorder user board tasks: invalid user ID")
	}
	if err := validateTaskOrder(boardID, status, taskIDs); err != nil {
		return err
	}

	storage, ok := s.storage.(TaskOrderingStorage)
	if !ok {
		return fmt.Errorf("reorder user board tasks: storage does not support task ordering")
	}

	if err := storage.ReorderTasksForUserContext(ctx, userID, boardID, status, taskIDs); err != nil {
		return fmt.Errorf("reorder tasks for board %d: %w", boardID, err)
	}
	return nil
}

func (s *Service) ReorderAnyBoardTasks(
	ctx context.Context,
	boardID int64,
	status string,
	taskIDs []int64,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := validateTaskOrder(boardID, status, taskIDs); err != nil {
		return err
	}

	storage, ok := s.storage.(TaskOrderingStorage)
	if !ok {
		return fmt.Errorf("reorder board tasks: storage does not support task ordering")
	}

	if err := storage.ReorderTasksForAdminContext(ctx, boardID, status, taskIDs); err != nil {
		return fmt.Errorf("reorder tasks for board %d: %w", boardID, err)
	}
	return nil
}

func validateTaskMove(move TaskMove) error {
	if move.TaskID <= 0 {
		return fmt.Errorf("move task: invalid task ID: %w", ErrInvalidMove)
	}
	if err := validateTaskOrder(move.BoardID, move.Status, move.TaskIDs); err != nil {
		return fmt.Errorf("move task: %v: %w", err, ErrInvalidMove)
	}
	if !slices.Contains(move.TaskIDs, move.TaskID) {
		return fmt.Errorf("move task: task %d is missing from the column order: %w", move.TaskID, ErrInvalidMove)
	}
	return nil
}

// MoveUserBoardTask moves one of the user's tasks between or within the
// status columns of the user's board.
func (s *Service) MoveUserBoardTask(ctx context.Context, userID uuid.UUID, move TaskMove) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if userID == uuid.Nil {
		return fmt.Errorf("move user task: invalid user ID")
	}
	if err := validateTaskMove(move); err != nil {
		return err
	}

	storage, ok := s.storage.(TaskMoveStorage)
	if !ok {
		return fmt.Errorf("move user task: storage does not support task moves")
	}

	if err := storage.MoveTaskForUserContext(ctx, userID, move); err != nil {
		return fmt.Errorf("move task %d on board %d: %w", move.TaskID, move.BoardID, err)
	}
	return nil
}

// MoveAnyBoardTask moves a task on any board; actorID is the administrator
// recorded in the task's activity history.
func (s *Service) MoveAnyBoardTask(ctx context.Context, actorID uuid.UUID, move TaskMove) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if actorID == uuid.Nil {
		return fmt.Errorf("move task: invalid actor ID")
	}
	if err := validateTaskMove(move); err != nil {
		return err
	}

	storage, ok := s.storage.(TaskMoveStorage)
	if !ok {
		return fmt.Errorf("move task: storage does not support task moves")
	}

	if err := storage.MoveTaskForAdminContext(ctx, actorID, move); err != nil {
		return fmt.Errorf("move task %d on board %d: %w", move.TaskID, move.BoardID, err)
	}
	return nil
}

func (s *Service) UpdateUserTaskStatus(
	ctx context.Context,
	userID uuid.UUID,
	id int64,
	status string,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if userID == uuid.Nil || id <= 0 {
		return fmt.Errorf("update user task: invalid user or task ID")
	}
	if !IsValidStatus(status) {
		return fmt.Errorf("update task status %q: %w", status, ErrInvalidStatus)
	}

	storage, ok := s.storage.(OwnedTaskStorage)
	if !ok {
		return fmt.Errorf("update user task: storage does not support ownership")
	}
	if err := storage.UpdateStatusForUserContext(ctx, userID, id, status); err != nil {
		return fmt.Errorf("update user task %d status: %w", id, err)
	}
	return nil
}

func (s *Service) UpdateAnyTaskStatus(ctx context.Context, id int64, status string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if id <= 0 {
		return fmt.Errorf("update task status: invalid ID %d", id)
	}
	if !IsValidStatus(status) {
		return fmt.Errorf("update task status %q: %w", status, ErrInvalidStatus)
	}

	storage, ok := s.storage.(OwnedTaskStorage)
	if !ok {
		return fmt.Errorf("update task: storage does not support ownership")
	}
	if err := storage.UpdateStatusForAdminContext(ctx, id, status); err != nil {
		return fmt.Errorf("update task %d status: %w", id, err)
	}
	return nil
}

func (s *Service) UpdateUserTask(
	ctx context.Context,
	userID uuid.UUID,
	id int64,
	name, description string,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if userID == uuid.Nil || id <= 0 {
		return fmt.Errorf("update user task: invalid user or task ID")
	}

	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("update task: task name cannot be empty")
	}

	storage, ok := s.storage.(TaskMutationStorage)
	if !ok {
		return fmt.Errorf("update user task: storage does not support task mutations")
	}
	if err := storage.UpdateForUserContext(ctx, userID, id, name, strings.TrimSpace(description)); err != nil {
		return fmt.Errorf("update user task %d: %w", id, err)
	}
	return nil
}

func (s *Service) UpdateAnyTask(
	ctx context.Context,
	id int64,
	name, description string,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if id <= 0 {
		return fmt.Errorf("update task: invalid ID %d", id)
	}

	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("update task: task name cannot be empty")
	}

	storage, ok := s.storage.(TaskMutationStorage)
	if !ok {
		return fmt.Errorf("update task: storage does not support task mutations")
	}
	if err := storage.UpdateForAdminContext(ctx, id, name, strings.TrimSpace(description)); err != nil {
		return fmt.Errorf("update task %d: %w", id, err)
	}
	return nil
}

func (s *Service) DeleteUserTask(ctx context.Context, userID uuid.UUID, id int64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if userID == uuid.Nil || id <= 0 {
		return fmt.Errorf("delete user task: invalid user or task ID")
	}

	storage, ok := s.storage.(TaskMutationStorage)
	if !ok {
		return fmt.Errorf("delete user task: storage does not support task mutations")
	}
	if err := storage.DeleteForUserContext(ctx, userID, id); err != nil {
		return fmt.Errorf("delete user task %d: %w", id, err)
	}
	return nil
}

func (s *Service) DeleteAnyTask(ctx context.Context, id int64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if id <= 0 {
		return fmt.Errorf("delete task: invalid ID %d", id)
	}

	storage, ok := s.storage.(TaskMutationStorage)
	if !ok {
		return fmt.Errorf("delete task: storage does not support task mutations")
	}
	if err := storage.DeleteForAdminContext(ctx, id); err != nil {
		return fmt.Errorf("delete task %d: %w", id, err)
	}
	return nil
}

func (s *Service) UpdateAnyTaskStatusByActor(
	ctx context.Context,
	actorID uuid.UUID,
	id int64,
	status string,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if actorID == uuid.Nil || id <= 0 {
		return fmt.Errorf("update task status: invalid actor or task ID")
	}
	if !IsValidStatus(status) {
		return fmt.Errorf("update task status %q: %w", status, ErrInvalidStatus)
	}

	storage, ok := s.storage.(TaskActorMutationStorage)
	if !ok {
		return fmt.Errorf("update task status: storage does not support actor-aware mutations")
	}
	if err := storage.UpdateStatusForAdminActorContext(ctx, actorID, id, status); err != nil {
		return fmt.Errorf("update task %d status: %w", id, err)
	}
	return nil
}

func (s *Service) UpdateAnyTaskByActor(
	ctx context.Context,
	actorID uuid.UUID,
	id int64,
	name, description string,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if actorID == uuid.Nil || id <= 0 {
		return fmt.Errorf("update task: invalid actor or task ID")
	}

	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("update task: task name cannot be empty")
	}

	storage, ok := s.storage.(TaskActorMutationStorage)
	if !ok {
		return fmt.Errorf("update task: storage does not support actor-aware mutations")
	}
	if err := storage.UpdateForAdminActorContext(ctx, actorID, id, name, strings.TrimSpace(description)); err != nil {
		return fmt.Errorf("update task %d: %w", id, err)
	}
	return nil
}

func (s *Service) DeleteAnyTaskByActor(
	ctx context.Context,
	actorID uuid.UUID,
	id int64,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if actorID == uuid.Nil || id <= 0 {
		return fmt.Errorf("delete task: invalid actor or task ID")
	}

	storage, ok := s.storage.(TaskActorMutationStorage)
	if !ok {
		return fmt.Errorf("delete task: storage does not support actor-aware mutations")
	}
	if err := storage.DeleteForAdminActorContext(ctx, actorID, id); err != nil {
		return fmt.Errorf("delete task %d: %w", id, err)
	}
	return nil
}

func (s *Service) GetTaskByID(id int64) (Task, error) {
	return s.GetTaskByIDContext(context.Background(), id)
}

func (s *Service) GetTaskByIDContext(ctx context.Context, id int64) (Task, error) {
	if err := ctx.Err(); err != nil {
		return Task{}, err
	}

	if id <= 0 {
		return Task{}, fmt.Errorf("get task: invalid ID %d", id)
	}

	var foundTask Task
	var err error

	if storage, ok := s.storage.(ContextStorage); ok {
		foundTask, err = storage.GetByIDContext(ctx, id)
	} else {
		foundTask, err = s.storage.GetByID(id)
	}

	if err != nil {
		return Task{}, fmt.Errorf("get task %d: %w", id, err)
	}

	return foundTask, nil
}

func (s *Service) UpdateTaskStatus(id int64, status string) error {
	if id <= 0 {
		return fmt.Errorf("update task status: invalid ID %d", id)
	}

	if !IsValidStatus(status) {
		return fmt.Errorf("update task status %q: %w", status, ErrInvalidStatus)
	}

	if err := s.storage.UpdateStatus(id, status); err != nil {
		return fmt.Errorf("update task %d status: %w", id, err)
	}

	return nil
}

func (s *Service) CompleteTaskContext(ctx context.Context, id int64) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	if id <= 0 {
		return fmt.Errorf("complete task: invalid ID %d", id)
	}

	storage, ok := s.storage.(TaskCompletionStorage)
	if !ok {
		return fmt.Errorf("complete task %d: storage does not support atomic completion", id)
	}

	if err := storage.CompleteTaskContext(ctx, id); err != nil {
		return fmt.Errorf("complete task %d: %w", id, err)
	}

	return nil
}
