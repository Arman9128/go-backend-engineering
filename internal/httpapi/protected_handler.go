package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Arman9128/go-backend-engineering/internal/identity"
	"github.com/Arman9128/go-backend-engineering/internal/task"
)

type OwnedTaskService interface {
	CreateUserTask(ctx context.Context, userID uuid.UUID, draft task.NewTask) (*task.Task, error)
	CreateAnyTask(ctx context.Context, adminID uuid.UUID, draft task.NewTask) (*task.Task, error)
	GetUserTask(ctx context.Context, userID uuid.UUID, id int64) (task.Task, error)
	GetAnyTask(ctx context.Context, id int64) (task.Task, error)
	ListUserTasks(ctx context.Context, userID uuid.UUID, limit, offset int) ([]task.Task, int, error)
	ListAnyTasks(ctx context.Context, limit, offset int) ([]task.Task, int, error)
	UpdateUserTask(ctx context.Context, userID uuid.UUID, id int64, edit task.TaskEdit) error
	UpdateAnyTask(ctx context.Context, id int64, edit task.TaskEdit) error
	DeleteUserTask(ctx context.Context, userID uuid.UUID, id int64) error
	DeleteAnyTask(ctx context.Context, id int64) error
	CreateUserBoard(ctx context.Context, userID uuid.UUID, name string) (task.Board, error)
	ListUserBoards(ctx context.Context, userID uuid.UUID) ([]task.Board, error)
	ListAnyBoards(ctx context.Context) ([]task.Board, error)
	ListUserBoardTasks(ctx context.Context, userID uuid.UUID, boardID int64, limit, offset int) ([]task.Task, int, error)
	ListAnyBoardTasks(ctx context.Context, boardID int64, limit, offset int) ([]task.Task, int, error)
}

type TaskOrderingService interface {
	ReorderUserBoardTasks(ctx context.Context, userID uuid.UUID, boardID, statusID int64, taskIDs []int64) error
	ReorderAnyBoardTasks(ctx context.Context, boardID, statusID int64, taskIDs []int64) error
}

// createOwnedTaskRequest creates a task. StatusID chooses the column and
// needs BoardID; without it the task starts in the board's initial status.
type createOwnedTaskRequest struct {
	Name        string     `json:"name"`
	Description string     `json:"description"`
	Priority    string     `json:"priority"`
	LabelIDs    []int64    `json:"label_ids,omitempty"`
	BoardID     *int64     `json:"board_id,omitempty"`
	StatusID    *int64     `json:"status_id,omitempty"`
	AssigneeID  *uuid.UUID `json:"assignee_id,omitempty"`
	DueDate     *string    `json:"due_date,omitempty"`
}

type taskListResponse struct {
	Items  []taskResponse `json:"items"`
	Total  int            `json:"total"`
	Limit  int            `json:"limit"`
	Offset int            `json:"offset"`
}

type createBoardRequest struct {
	Name string `json:"name"`
}

type TaskMoveService interface {
	MoveUserBoardTask(ctx context.Context, userID uuid.UUID, move task.TaskMove) error
	MoveAnyBoardTask(ctx context.Context, actorID uuid.UUID, move task.TaskMove) error
}

type moveBoardTaskRequest struct {
	StatusID int64   `json:"status_id"`
	TaskIDs  []int64 `json:"task_ids"`
}

type reorderBoardTasksRequest struct {
	StatusID int64   `json:"status_id"`
	TaskIDs  []int64 `json:"task_ids"`
}

type boardResponse struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	OwnerID   uuid.UUID `json:"owner_id"`
	IsDefault bool      `json:"is_default"`
	Role      string    `json:"role"`
	TaskCount int       `json:"task_count"`
	// Project is the project the board belongs to, or null.
	Project   *projectRefResponse `json:"project"`
	CreatedAt time.Time           `json:"created_at"`
	UpdatedAt time.Time           `json:"updated_at"`
}

type projectRefResponse struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type boardListResponse struct {
	Items []boardResponse `json:"items"`
}

type taskActivityService interface {
	ListUserTaskActivity(ctx context.Context, userID uuid.UUID, taskID int64, limit, offset int) ([]task.Activity, int, error)
	ListAnyTaskActivity(ctx context.Context, taskID int64, limit, offset int) ([]task.Activity, int, error)
}

type taskActivityListResponse struct {
	Items  []task.Activity `json:"items"`
	Total  int             `json:"total"`
	Limit  int             `json:"limit"`
	Offset int             `json:"offset"`
}

func (h *Handler) ProtectedRoutes(identityHandler *IdentityHandler) http.Handler {
	service := h.taskService
	if service == nil || identityHandler == nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusServiceUnavailable, errorResponse{
				Error: "task service temporarily unavailable",
			})
		})
	}

	mux := http.NewServeMux()

	mux.HandleFunc("GET /{$}", h.landingPage(identityHandler.allowedOrigin))
	mux.HandleFunc("GET /health", h.health)
	mux.Handle("GET /boards", identityHandler.RequireAuthentication(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		if boardService, ok := service.(BoardManagementService); ok && (query.Has("limit") || query.Has("offset")) {
			h.listBoardsPage(w, r, boardService)
			return
		}
		h.listOwnedBoards(w, r, service)
	})))
	mux.Handle("POST /boards", validateOrigin(
		identityHandler.allowedOrigin,
		identityHandler.RequireAuthentication(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h.createOwnedBoard(w, r, service)
		})),
	))
	mux.Handle("GET /boards/{id}/tasks", identityHandler.RequireAuthentication(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.listOwnedBoardTasks(w, r, service)
	})))
	mux.Handle("PATCH /boards/{id}/tasks/order", validateOrigin(
		identityHandler.allowedOrigin,
		identityHandler.RequireAuthentication(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h.reorderOwnedBoardTasks(w, r, service)
		})),
	))
	mux.Handle("PATCH /boards/{id}/tasks/{taskId}/move", validateOrigin(
		identityHandler.allowedOrigin,
		identityHandler.RequireAuthentication(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h.moveOwnedBoardTask(w, r, service)
		})),
	))
	if memberService, ok := service.(BoardMemberService); ok {
		h.registerBoardMemberRoutes(mux, identityHandler, memberService)
	}
	if workflowService, ok := service.(WorkflowService); ok {
		h.registerWorkflowRoutes(mux, identityHandler, workflowService)
	}
	if boardService, ok := service.(BoardManagementService); ok {
		h.registerBoardRoutes(mux, identityHandler, boardService)
	}
	if projectService, ok := service.(ProjectService); ok {
		h.registerProjectRoutes(mux, identityHandler, projectService)
	}
	if labelService, ok := service.(LabelService); ok {
		h.registerLabelRoutes(mux, identityHandler, labelService)
	}
	if commentService, ok := service.(CommentService); ok {
		h.registerCommentRoutes(mux, identityHandler, commentService)
	}
	if h.jobMonitor != nil {
		h.registerJobRoutes(mux, identityHandler)
	}
	mux.Handle("POST /tasks", validateOrigin(
		identityHandler.allowedOrigin,
		identityHandler.RequireAuthentication(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h.createOwnedTask(w, r, service)
		})),
	))
	mux.Handle("GET /tasks", identityHandler.RequireAuthentication(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.listOwnedTasks(w, r, service)
	})))
	mux.Handle("GET /tasks/{id}", identityHandler.RequireAuthentication(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.getOwnedTaskByID(w, r, service)
	})))
	mux.Handle("GET /tasks/{id}/activity", identityHandler.RequireAuthentication(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.listOwnedTaskActivity(w, r, service)
	})))
	mux.Handle("PATCH /tasks/{id}", validateOrigin(
		identityHandler.allowedOrigin,
		identityHandler.RequireAuthentication(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h.updateOwnedTask(w, r, service)
		})),
	))
	mux.Handle("DELETE /tasks/{id}", validateOrigin(
		identityHandler.allowedOrigin,
		identityHandler.RequireAuthentication(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h.deleteOwnedTask(w, r, service)
		})),
	))

	if h.statusHub != nil {
		mux.Handle("GET /ws", validateOrigin(
			identityHandler.allowedOrigin,
			identityHandler.RequireAuthentication(http.HandlerFunc(h.statusWebSocket)),
		))
	}
	return mux
}

func writeForbiddenBoardRole(w http.ResponseWriter) {
	writeJSON(w, http.StatusForbidden, errorResponse{Error: "your role on this board does not allow this"})
}

func authenticatedTaskUser(w http.ResponseWriter, r *http.Request) (identity.User, bool) {
	user, ok := AuthenticatedUser(r.Context())
	if !ok || user.ID == uuid.Nil {
		writeJSON(w, http.StatusUnauthorized, errorResponse{
			Error: "authentication required",
		})
		return identity.User{}, false
	}

	if user.Role != identity.RoleUser && user.Role != identity.RoleAdmin {
		writeJSON(w, http.StatusForbidden, errorResponse{
			Error: "insufficient permissions",
		})
		return identity.User{}, false
	}

	return user, true
}

func (h *Handler) createOwnedTask(w http.ResponseWriter, r *http.Request, service OwnedTaskService) {
	user, ok := authenticatedTaskUser(w, r)
	if !ok {
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)

	var request createOwnedTaskRequest
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(&request); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{
			Error: "invalid JSON request body",
		})
		return
	}

	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		writeJSON(w, http.StatusBadRequest, errorResponse{
			Error: "request body must contain a single JSON object",
		})
		return
	}

	if strings.TrimSpace(request.Name) == "" {
		writeJSON(w, http.StatusBadRequest, errorResponse{
			Error: "task name is required",
		})
		return
	}

	if request.BoardID != nil && *request.BoardID <= 0 {
		writeJSON(w, http.StatusBadRequest, errorResponse{
			Error: "invalid board_id",
		})
		return
	}

	var dueDate *time.Time
	if request.DueDate != nil {
		day, err := parseDueDate(*request.DueDate)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: err.Error()})
			return
		}
		dueDate = day
	}

	var statusID int64
	if request.StatusID != nil {
		if *request.StatusID <= 0 || request.BoardID == nil {
			writeJSON(w, http.StatusBadRequest, errorResponse{
				Error: "status_id must be positive and needs board_id",
			})
			return
		}
		statusID = *request.StatusID
	}

	create := service.CreateUserTask
	if user.Role == identity.RoleAdmin {
		create = service.CreateAnyTask
	}
	createdTask, err := create(r.Context(), user.ID, task.NewTask{
		BoardID:     request.BoardID,
		StatusID:    statusID,
		Name:        request.Name,
		Description: request.Description,
		Priority:    request.Priority,
		AssigneeID:  request.AssigneeID,
		DueDate:     dueDate,
		LabelIDs:    request.LabelIDs,
	})
	if err != nil {
		if errors.Is(err, task.ErrForbidden) {
			writeForbiddenBoardRole(w)
			return
		}
		if errors.Is(err, task.ErrBoardNotFound) {
			writeJSON(w, http.StatusNotFound, errorResponse{
				Error: "board not found",
			})
			return
		}
		if errors.Is(err, task.ErrStatusNotFound) {
			writeJSON(w, http.StatusNotFound, errorResponse{Error: "status not found"})
			return
		}
		if errors.Is(err, task.ErrInvalidTask) {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: reason(err, task.ErrInvalidTask)})
			return
		}
		if errors.Is(err, task.ErrInvalidAssignee) {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: task.ErrInvalidAssignee.Error()})
			return
		}
		if errors.Is(err, task.ErrInvalidLabel) || errors.Is(err, task.ErrLabelNotFound) {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: labelError(err)})
			return
		}

		writeJSON(w, http.StatusInternalServerError, errorResponse{
			Error: "failed to create task",
		})
		return
	}

	writeJSON(w, http.StatusCreated, newTaskResponse(createdTask))
}

func parseTaskListPagination(r *http.Request) (int, int, bool) {
	parseValue := func(name string, defaultValue, minValue, maxValue int) (int, bool) {
		values, exists := r.URL.Query()[name]
		if !exists {
			return defaultValue, true
		}
		if len(values) != 1 || values[0] == "" {
			return 0, false
		}

		for _, char := range values[0] {
			if char < '0' || char > '9' {
				return 0, false
			}
		}

		value, err := strconv.Atoi(values[0])
		if err != nil || value < minValue || value > maxValue {
			return 0, false
		}

		return value, true
	}

	limit, ok := parseValue("limit", 20, 1, task.MaxTaskListLimit)
	if !ok {
		return 0, 0, false
	}

	offset, ok := parseValue("offset", 0, 0, int(^uint(0)>>1))
	if !ok {
		return 0, 0, false
	}

	return limit, offset, true
}

func (h *Handler) listOwnedTasks(w http.ResponseWriter, r *http.Request, service OwnedTaskService) {
	user, ok := authenticatedTaskUser(w, r)
	if !ok {
		return
	}

	limit, offset, ok := parseTaskListPagination(r)
	if !ok {
		writeJSON(w, http.StatusBadRequest, errorResponse{
			Error: "invalid pagination parameters",
		})
		return
	}

	var (
		tasks []task.Task
		total int
		err   error
	)

	if user.Role == identity.RoleAdmin {
		tasks, total, err = service.ListAnyTasks(r.Context(), limit, offset)
	} else {
		tasks, total, err = service.ListUserTasks(r.Context(), user.ID, limit, offset)
	}

	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{
			Error: "failed to list tasks",
		})
		return
	}

	items := make([]taskResponse, 0, len(tasks))
	for i := range tasks {
		items = append(items, newTaskResponse(&tasks[i]))
	}

	writeJSON(w, http.StatusOK, taskListResponse{
		Items:  items,
		Total:  total,
		Limit:  limit,
		Offset: offset,
	})
}

// boardAdminRole is reported for boards an administrator sees without
// being a member of them.
const boardAdminRole = "admin"

func newBoardResponse(board *task.Board) boardResponse {
	role := board.Role
	if role == "" {
		role = boardAdminRole
	}
	var project *projectRefResponse
	if board.Project != nil {
		project = &projectRefResponse{ID: board.Project.ID, Name: board.Project.Name}
	}
	return boardResponse{
		ID: board.ID, Name: board.Name, OwnerID: board.UserID, IsDefault: board.IsDefault,
		Role: role, TaskCount: board.TaskCount, Project: project,
		CreatedAt: board.CreatedAt, UpdatedAt: board.UpdatedAt,
	}
}

func (h *Handler) listOwnedBoards(w http.ResponseWriter, r *http.Request, service OwnedTaskService) {
	user, ok := authenticatedTaskUser(w, r)
	if !ok {
		return
	}

	var (
		boards []task.Board
		err    error
	)
	if user.Role == identity.RoleAdmin {
		boards, err = service.ListAnyBoards(r.Context())
	} else {
		boards, err = service.ListUserBoards(r.Context(), user.ID)
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "failed to list boards"})
		return
	}

	items := make([]boardResponse, 0, len(boards))
	for i := range boards {
		items = append(items, newBoardResponse(&boards[i]))
	}
	writeJSON(w, http.StatusOK, boardListResponse{Items: items})
}

func (h *Handler) createOwnedBoard(w http.ResponseWriter, r *http.Request, service OwnedTaskService) {
	user, ok := authenticatedTaskUser(w, r)
	if !ok {
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var request createBoardRequest
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid JSON request body"})
		return
	}

	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "request body must contain a single JSON object"})
		return
	}

	request.Name = strings.TrimSpace(request.Name)
	if request.Name == "" || len(request.Name) > 100 {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "board name must contain between 1 and 100 characters"})
		return
	}

	board, err := service.CreateUserBoard(r.Context(), user.ID, request.Name)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "failed to create board"})
		return
	}
	writeJSON(w, http.StatusCreated, newBoardResponse(&board))
}

func (h *Handler) listOwnedBoardTasks(w http.ResponseWriter, r *http.Request, service OwnedTaskService) {
	user, ok := authenticatedTaskUser(w, r)
	if !ok {
		return
	}

	boardID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || boardID <= 0 {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid board ID"})
		return
	}

	limit, offset, ok := parseTaskListPagination(r)
	if !ok {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid pagination parameters"})
		return
	}

	var (
		items []task.Task
		total int
	)
	if user.Role == identity.RoleAdmin {
		items, total, err = service.ListAnyBoardTasks(r.Context(), boardID, limit, offset)
	} else {
		items, total, err = service.ListUserBoardTasks(r.Context(), user.ID, boardID, limit, offset)
	}
	if err != nil {
		if errors.Is(err, task.ErrBoardNotFound) {
			writeJSON(w, http.StatusNotFound, errorResponse{Error: "board not found"})
			return
		}
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "failed to list board tasks"})
		return
	}

	if items == nil {
		items = make([]task.Task, 0)
	}
	responses := make([]taskResponse, 0, len(items))
	for i := range items {
		responses = append(responses, newTaskResponse(&items[i]))
	}
	writeJSON(w, http.StatusOK, taskListResponse{
		Items: responses, Total: total, Limit: limit, Offset: offset,
	})
}

func (h *Handler) reorderOwnedBoardTasks(w http.ResponseWriter, r *http.Request, service OwnedTaskService) {
	user, ok := authenticatedTaskUser(w, r)
	if !ok {
		return
	}

	boardID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || boardID <= 0 {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid board ID"})
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var request reorderBoardTasksRequest
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid JSON request body"})
		return
	}

	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "request body must contain a single JSON object"})
		return
	}

	if request.StatusID <= 0 || request.TaskIDs == nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "status_id and task_ids are required"})
		return
	}

	orderingService, ok := service.(TaskOrderingService)
	if !ok {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "task ordering service temporarily unavailable"})
		return
	}

	if user.Role == identity.RoleAdmin {
		err = orderingService.ReorderAnyBoardTasks(r.Context(), boardID, request.StatusID, request.TaskIDs)
	} else {
		err = orderingService.ReorderUserBoardTasks(r.Context(), user.ID, boardID, request.StatusID, request.TaskIDs)
	}

	if err != nil {
		if errors.Is(err, task.ErrForbidden) {
			writeForbiddenBoardRole(w)
			return
		}
		if errors.Is(err, task.ErrBoardNotFound) {
			writeJSON(w, http.StatusNotFound, errorResponse{Error: "board not found"})
			return
		}
		if errors.Is(err, task.ErrStatusNotFound) {
			writeJSON(w, http.StatusNotFound, errorResponse{Error: "status not found on this board"})
			return
		}
		if errors.Is(err, task.ErrInvalidMove) {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid task order"})
			return
		}
		// A database failure is not the client's mistake.
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "failed to reorder tasks"})
		return
	}

	writeJSON(w, http.StatusOK, map[string]bool{"success": true})
}

func (h *Handler) moveOwnedBoardTask(w http.ResponseWriter, r *http.Request, service OwnedTaskService) {
	user, ok := authenticatedTaskUser(w, r)
	if !ok {
		return
	}

	boardID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || boardID <= 0 {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid board ID"})
		return
	}

	taskID, err := strconv.ParseInt(r.PathValue("taskId"), 10, 64)
	if err != nil || taskID <= 0 {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid task ID"})
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var request moveBoardTaskRequest
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid JSON request body"})
		return
	}

	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "request body must contain a single JSON object"})
		return
	}

	if request.StatusID <= 0 || request.TaskIDs == nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "status_id and task_ids are required"})
		return
	}

	moveService, ok := service.(TaskMoveService)
	if !ok {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "task move service temporarily unavailable"})
		return
	}

	move := task.TaskMove{
		BoardID:  boardID,
		TaskID:   taskID,
		StatusID: request.StatusID,
		TaskIDs:  request.TaskIDs,
	}
	if user.Role == identity.RoleAdmin {
		err = moveService.MoveAnyBoardTask(r.Context(), user.ID, move)
	} else {
		err = moveService.MoveUserBoardTask(r.Context(), user.ID, move)
	}

	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, map[string]bool{"success": true})
	case errors.Is(err, task.ErrForbidden):
		writeForbiddenBoardRole(w)
	case errors.Is(err, task.ErrBoardNotFound):
		writeJSON(w, http.StatusNotFound, errorResponse{Error: "board not found"})
	case errors.Is(err, task.ErrNotFound):
		writeJSON(w, http.StatusNotFound, errorResponse{Error: "task not found"})
	case errors.Is(err, task.ErrStatusNotFound):
		writeJSON(w, http.StatusNotFound, errorResponse{Error: "status not found on this board"})
	case errors.Is(err, task.ErrOrderConflict):
		writeJSON(w, http.StatusConflict, errorResponse{Error: "the board has changed; reload it and try again"})
	case errors.Is(err, task.ErrInvalidMove):
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid task move"})
	default:
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "failed to move task"})
	}
}

func (h *Handler) listOwnedTaskActivity(w http.ResponseWriter, r *http.Request, service OwnedTaskService) {
	user, ok := authenticatedTaskUser(w, r)
	if !ok {
		return
	}

	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid task ID"})
		return
	}

	limit, offset, ok := parseTaskListPagination(r)
	if !ok {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid pagination parameters"})
		return
	}

	activityService, ok := service.(taskActivityService)
	if !ok {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "task activity service temporarily unavailable"})
		return
	}

	var (
		items []task.Activity
		total int
	)

	if user.Role == identity.RoleAdmin {
		items, total, err = activityService.ListAnyTaskActivity(r.Context(), id, limit, offset)
	} else {
		items, total, err = activityService.ListUserTaskActivity(r.Context(), user.ID, id, limit, offset)
	}

	if err != nil {
		if errors.Is(err, task.ErrNotFound) {
			writeJSON(w, http.StatusNotFound, errorResponse{Error: "task not found"})
			return
		}

		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "failed to list task activity"})
		return
	}

	if items == nil {
		items = make([]task.Activity, 0)
	}

	writeJSON(w, http.StatusOK, taskActivityListResponse{
		Items:  items,
		Total:  total,
		Limit:  limit,
		Offset: offset,
	})
}

func (h *Handler) getOwnedTaskByID(w http.ResponseWriter, r *http.Request, service OwnedTaskService) {
	user, ok := authenticatedTaskUser(w, r)
	if !ok {
		return
	}

	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeJSON(w, http.StatusBadRequest, errorResponse{
			Error: "invalid task ID",
		})
		return
	}

	var foundTask task.Task
	if user.Role == identity.RoleAdmin {
		foundTask, err = service.GetAnyTask(r.Context(), id)
	} else {
		foundTask, err = service.GetUserTask(r.Context(), user.ID, id)
	}

	if err != nil {
		if errors.Is(err, task.ErrNotFound) {
			writeJSON(w, http.StatusNotFound, errorResponse{
				Error: "task not found",
			})
			return
		}

		writeJSON(w, http.StatusInternalServerError, errorResponse{
			Error: "internal server error",
		})
		return
	}

	writeJSON(w, http.StatusOK, newTaskResponse(&foundTask))
}

func (h *Handler) updateOwnedTask(w http.ResponseWriter, r *http.Request, service OwnedTaskService) {
	user, ok := authenticatedTaskUser(w, r)
	if !ok {
		return
	}

	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid task ID"})
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)

	var request updateTaskRequest
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(&request); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid JSON request body"})
		return
	}

	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "request body must contain a single JSON object"})
		return
	}

	if strings.TrimSpace(request.Name) == "" {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "task name is required"})
		return
	}

	if user.Role == identity.RoleAdmin {
		if actorService, ok := service.(interface {
			UpdateAnyTaskByActor(context.Context, uuid.UUID, int64, task.TaskEdit) error
		}); ok {
			err = actorService.UpdateAnyTaskByActor(r.Context(), user.ID, id, request.edit())
		} else {
			err = service.UpdateAnyTask(r.Context(), id, request.edit())
		}
	} else {
		err = service.UpdateUserTask(r.Context(), user.ID, id, request.edit())
	}

	if err != nil {
		switch {
		case errors.Is(err, task.ErrInvalidTask):
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: reason(err, task.ErrInvalidTask)})
		case errors.Is(err, task.ErrInvalidAssignee):
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: task.ErrInvalidAssignee.Error()})
		case errors.Is(err, task.ErrInvalidLabel), errors.Is(err, task.ErrLabelNotFound):
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: labelError(err)})
		case errors.Is(err, task.ErrForbidden):
			writeForbiddenBoardRole(w)
		case errors.Is(err, task.ErrNotFound):
			writeJSON(w, http.StatusNotFound, errorResponse{Error: "task not found"})
		default:
			writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "failed to update task"})
		}
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) deleteOwnedTask(w http.ResponseWriter, r *http.Request, service OwnedTaskService) {
	user, ok := authenticatedTaskUser(w, r)
	if !ok {
		return
	}

	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid task ID"})
		return
	}

	if user.Role == identity.RoleAdmin {
		if actorService, ok := service.(interface {
			DeleteAnyTaskByActor(context.Context, uuid.UUID, int64) error
		}); ok {
			err = actorService.DeleteAnyTaskByActor(r.Context(), user.ID, id)
		} else {
			err = service.DeleteAnyTask(r.Context(), id)
		}
	} else {
		err = service.DeleteUserTask(r.Context(), user.ID, id)
	}

	if err != nil {
		switch {
		case errors.Is(err, task.ErrForbidden):
			writeForbiddenBoardRole(w)
		case errors.Is(err, task.ErrNotFound):
			writeJSON(w, http.StatusNotFound, errorResponse{Error: "task not found"})
		default:
			writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "failed to delete task"})
		}
		return
	}

	w.WriteHeader(http.StatusNoContent)
}
