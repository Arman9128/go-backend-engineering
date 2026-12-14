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
	GetByIDContext(ctx context.Context, id int64) (Task, error)
}

// TaskProcessingStorage records that the background worker handled a task.
type TaskProcessingStorage interface {
	MarkTaskProcessedContext(ctx context.Context, id int64) error
}

type OwnedTaskStorage interface {
	SaveForUserContext(ctx context.Context, taskData *Task) error
	// SaveForAdminContext is SaveForUserContext without the board
	// membership check: an administrator may add tasks to any board.
	SaveForAdminContext(ctx context.Context, taskData *Task) error
	GetByIDForUserContext(ctx context.Context, userID uuid.UUID, id int64) (Task, error)
	GetByIDForAdminContext(ctx context.Context, id int64) (Task, error)
}

const MaxTaskListLimit = 100

// MaxColumnOrderLength is the maximum number of task IDs accepted as the
// order of a single board column. It matches the board page's task cap
// (web TASK_CAP), so a column of a fully loaded board can always be
// reordered.
const MaxColumnOrderLength = 2000

// ValidPage reports whether limit and offset describe a page of at most
// MaxTaskListLimit items.
func ValidPage(limit, offset int) bool {
	return limit >= 1 && limit <= MaxTaskListLimit && offset >= 0
}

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
	ReorderTasksForUserContext(ctx context.Context, userID uuid.UUID, boardID, statusID int64, taskIDs []int64) error
	ReorderTasksForAdminContext(ctx context.Context, boardID, statusID int64, taskIDs []int64) error
}

type TaskMoveStorage interface {
	MoveTaskForUserContext(ctx context.Context, userID uuid.UUID, move TaskMove) error
	MoveTaskForAdminContext(ctx context.Context, actorID uuid.UUID, move TaskMove) error
}

type TaskMutationStorage interface {
	UpdateForUserContext(ctx context.Context, userID uuid.UUID, id int64, edit TaskEdit) error
	UpdateForAdminContext(ctx context.Context, id int64, edit TaskEdit) error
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
	if !ValidPage(limit, offset) {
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
	if !ValidPage(limit, offset) {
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
	UpdateForAdminActorContext(ctx context.Context, actorID uuid.UUID, id int64, edit TaskEdit) error
	DeleteForAdminActorContext(ctx context.Context, actorID uuid.UUID, id int64) error
}

type Service struct {
	Name    string
	storage Storage

	invitationSender InvitationSender
	invitationOrigin string
}

func NewService(name string, storage Storage) *Service {
	return &Service{
		Name:    name,
		storage: storage,
	}
}

func (s *Service) SubmitUserTask(
	ctx context.Context,
	userID uuid.UUID,
	taskName string,
) (*Task, error) {
	return s.SubmitUserTaskWithDetails(ctx, userID, taskName, "")
}

func (s *Service) SubmitUserTaskWithDetails(
	ctx context.Context,
	userID uuid.UUID,
	taskName string,
	description string,
) (*Task, error) {
	return s.SubmitUserTaskWithDetailsInBoard(ctx, userID, nil, taskName, description)
}

func (s *Service) SubmitUserTaskWithDetailsInBoard(
	ctx context.Context,
	userID uuid.UUID,
	boardID *int64,
	taskName string,
	description string,
) (*Task, error) {
	return s.CreateUserTask(ctx, userID, NewTask{
		BoardID:     boardID,
		Name:        taskName,
		Description: description,
	})
}

// CreateUserTask creates a task for userID. The description is sanitized
// HTML; see SanitizeDescription.
func (s *Service) CreateUserTask(ctx context.Context, userID uuid.UUID, draft NewTask) (*Task, error) {
	return s.createTask(ctx, userID, draft, false)
}

// CreateAnyTask creates a task for the administrator adminID on any board,
// whether or not the administrator is a member of it.
func (s *Service) CreateAnyTask(ctx context.Context, adminID uuid.UUID, draft NewTask) (*Task, error) {
	return s.createTask(ctx, adminID, draft, true)
}

func (s *Service) createTask(ctx context.Context, userID uuid.UUID, draft NewTask, admin bool) (*Task, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if userID == uuid.Nil {
		return nil, fmt.Errorf("submit user task: invalid user ID")
	}
	if draft.BoardID != nil && *draft.BoardID <= 0 {
		return nil, fmt.Errorf("submit user task: invalid board ID")
	}
	if draft.StatusID < 0 {
		return nil, fmt.Errorf("submit user task: %w", ErrStatusNotFound)
	}
	if draft.AssigneeID != nil && *draft.AssigneeID == uuid.Nil {
		return nil, fmt.Errorf("submit user task: %w", ErrInvalidAssignee)
	}
	if draft.StatusID > 0 && draft.BoardID == nil {
		// A status belongs to a board, so it cannot apply to the default
		// board chosen by the server.
		return nil, fmt.Errorf("submit user task: a status needs a board: %w", ErrInvalidTask)
	}
	name, description, priority, err := normalizeTaskFields(draft.Name, draft.Description, draft.Priority)
	if err != nil {
		return nil, fmt.Errorf("submit user task: %w", err)
	}
	labelIDs, err := NormalizeLabelIDs(draft.LabelIDs)
	if err != nil {
		return nil, fmt.Errorf("submit user task: %w", err)
	}
	if len(labelIDs) > 0 && draft.BoardID == nil {
		// Labels belong to a board, like statuses.
		return nil, fmt.Errorf("submit user task: labels need a board: %w", ErrInvalidTask)
	}
	if priority == "" {
		priority = DefaultPriority
	}

	storage, ok := s.storage.(OwnedTaskStorage)
	if !ok {
		return nil, fmt.Errorf("submit user task: storage does not support ownership")
	}

	userIDCopy := userID
	newTask := &Task{
		UserID:      &userIDCopy,
		Name:        name,
		Description: description,
		Priority:    priority,
		Status:      StatusRef{ID: draft.StatusID},
		Assignee:    assigneeRef(draft.AssigneeID),
		DueDate:     NormalizeDueDate(draft.DueDate),
		CreatedAt:   time.Now().UTC(),
		Labels:      labelRefs(labelIDs),
	}
	// Without a board, the task goes to the user's default board.
	if draft.BoardID != nil {
		newTask.BoardID = *draft.BoardID
	}

	save := storage.SaveForUserContext
	if admin {
		save = storage.SaveForAdminContext
	}
	if err := save(ctx, newTask); err != nil {
		return nil, fmt.Errorf("submit user task %q: %w", name, err)
	}
	return newTask, nil
}

// normalizeEdit validates an edit; see normalizeTaskFields.
func normalizeEdit(edit TaskEdit) (TaskEdit, error) {
	name, description, priority, err := normalizeTaskFields(edit.Name, edit.Description, edit.Priority)
	if err != nil {
		return TaskEdit{}, err
	}
	if edit.SetAssignee && edit.AssigneeID != nil && *edit.AssigneeID == uuid.Nil {
		return TaskEdit{}, ErrInvalidAssignee
	}
	var labelIDs []int64
	if edit.SetLabels {
		if labelIDs, err = NormalizeLabelIDs(edit.LabelIDs); err != nil {
			return TaskEdit{}, err
		}
	}
	return TaskEdit{
		Name:        name,
		Description: description,
		Priority:    priority,
		SetAssignee: edit.SetAssignee,
		AssigneeID:  edit.AssigneeID,
		SetDueDate:  edit.SetDueDate,
		DueDate:     NormalizeDueDate(edit.DueDate),
		SetLabels:   edit.SetLabels,
		LabelIDs:    labelIDs,
	}, nil
}

// assigneeRef is the assignee a new task asks for: storage resolves the
// name and checks the board role.
// labelRefs returns the labels to attach to a new task, by ID only: the
// storage fills in their names and colors.
func labelRefs(ids []int64) []LabelRef {
	refs := make([]LabelRef, 0, len(ids))
	for _, id := range ids {
		refs = append(refs, LabelRef{ID: id})
	}
	return refs
}

func assigneeRef(id *uuid.UUID) *Assignee {
	if id == nil {
		return nil
	}
	return &Assignee{ID: *id}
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
	if !ValidPage(limit, offset) {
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
	if !ValidPage(limit, offset) {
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
	if !ValidPage(limit, offset) {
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
	if !ValidPage(limit, offset) {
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

func validateTaskOrder(boardID, statusID int64, taskIDs []int64) error {
	if boardID <= 0 {
		return fmt.Errorf("reorder board tasks: invalid board ID: %w", ErrInvalidMove)
	}

	if statusID <= 0 {
		return fmt.Errorf("reorder board tasks: invalid status ID %d: %w", statusID, ErrInvalidMove)
	}

	if len(taskIDs) > MaxColumnOrderLength {
		return fmt.Errorf("reorder board tasks: too many task IDs: %w", ErrInvalidMove)
	}

	seen := make(map[int64]struct{}, len(taskIDs))
	for _, id := range taskIDs {
		if id <= 0 {
			return fmt.Errorf("reorder board tasks: invalid task ID: %w", ErrInvalidMove)
		}
		if _, exists := seen[id]; exists {
			return fmt.Errorf("reorder board tasks: duplicate task ID %d: %w", id, ErrInvalidMove)
		}
		seen[id] = struct{}{}
	}

	return nil
}

func (s *Service) ReorderUserBoardTasks(
	ctx context.Context,
	userID uuid.UUID,
	boardID int64,
	statusID int64,
	taskIDs []int64,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if userID == uuid.Nil {
		return fmt.Errorf("reorder user board tasks: invalid user ID")
	}
	if err := validateTaskOrder(boardID, statusID, taskIDs); err != nil {
		return err
	}

	storage, ok := s.storage.(TaskOrderingStorage)
	if !ok {
		return fmt.Errorf("reorder user board tasks: storage does not support task ordering")
	}

	if err := storage.ReorderTasksForUserContext(ctx, userID, boardID, statusID, taskIDs); err != nil {
		return fmt.Errorf("reorder tasks for board %d: %w", boardID, err)
	}
	return nil
}

func (s *Service) ReorderAnyBoardTasks(
	ctx context.Context,
	boardID int64,
	statusID int64,
	taskIDs []int64,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := validateTaskOrder(boardID, statusID, taskIDs); err != nil {
		return err
	}

	storage, ok := s.storage.(TaskOrderingStorage)
	if !ok {
		return fmt.Errorf("reorder board tasks: storage does not support task ordering")
	}

	if err := storage.ReorderTasksForAdminContext(ctx, boardID, statusID, taskIDs); err != nil {
		return fmt.Errorf("reorder tasks for board %d: %w", boardID, err)
	}
	return nil
}

func validateTaskMove(move TaskMove) error {
	if move.TaskID <= 0 {
		return fmt.Errorf("move task: invalid task ID: %w", ErrInvalidMove)
	}
	if err := validateTaskOrder(move.BoardID, move.StatusID, move.TaskIDs); err != nil {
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

func (s *Service) UpdateUserTask(
	ctx context.Context,
	userID uuid.UUID,
	id int64,
	edit TaskEdit,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if userID == uuid.Nil || id <= 0 {
		return fmt.Errorf("update user task: invalid user or task ID")
	}

	edit, err := normalizeEdit(edit)
	if err != nil {
		return fmt.Errorf("update task: %w", err)
	}

	storage, ok := s.storage.(TaskMutationStorage)
	if !ok {
		return fmt.Errorf("update user task: storage does not support task mutations")
	}
	if err := storage.UpdateForUserContext(ctx, userID, id, edit); err != nil {
		return fmt.Errorf("update user task %d: %w", id, err)
	}
	return nil
}

func (s *Service) UpdateAnyTask(
	ctx context.Context,
	id int64,
	edit TaskEdit,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if id <= 0 {
		return fmt.Errorf("update task: invalid ID %d", id)
	}

	edit, err := normalizeEdit(edit)
	if err != nil {
		return fmt.Errorf("update task: %w", err)
	}

	storage, ok := s.storage.(TaskMutationStorage)
	if !ok {
		return fmt.Errorf("update task: storage does not support task mutations")
	}
	if err := storage.UpdateForAdminContext(ctx, id, edit); err != nil {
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

func (s *Service) UpdateAnyTaskByActor(
	ctx context.Context,
	actorID uuid.UUID,
	id int64,
	edit TaskEdit,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if actorID == uuid.Nil || id <= 0 {
		return fmt.Errorf("update task: invalid actor or task ID")
	}

	edit, err := normalizeEdit(edit)
	if err != nil {
		return fmt.Errorf("update task: %w", err)
	}

	storage, ok := s.storage.(TaskActorMutationStorage)
	if !ok {
		return fmt.Errorf("update task: storage does not support actor-aware mutations")
	}
	if err := storage.UpdateForAdminActorContext(ctx, actorID, id, edit); err != nil {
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

func (s *Service) GetTaskByIDContext(ctx context.Context, id int64) (Task, error) {
	if err := ctx.Err(); err != nil {
		return Task{}, err
	}
	if id <= 0 {
		return Task{}, fmt.Errorf("get task: invalid ID %d", id)
	}

	foundTask, err := s.storage.GetByIDContext(ctx, id)
	if err != nil {
		return Task{}, fmt.Errorf("get task %d: %w", id, err)
	}
	return foundTask, nil
}

// MarkTaskProcessed records that the background worker handled the task.
// It does not move the task: the board's workflow belongs to its members.
func (s *Service) MarkTaskProcessed(ctx context.Context, id int64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if id <= 0 {
		return fmt.Errorf("mark task processed: invalid ID %d", id)
	}

	storage, ok := s.storage.(TaskProcessingStorage)
	if !ok {
		return fmt.Errorf("mark task %d processed: storage does not support processing", id)
	}
	if err := storage.MarkTaskProcessedContext(ctx, id); err != nil {
		return fmt.Errorf("mark task %d processed: %w", id, err)
	}
	return nil
}
