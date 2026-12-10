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
	SubmitUserTaskWithDetailsInBoard(ctx context.Context, userID uuid.UUID, boardID *int64, name, description string, tags []string) (*task.Task, error)
	GetUserTask(ctx context.Context, userID uuid.UUID, id int64) (task.Task, error)
	GetAnyTask(ctx context.Context, id int64) (task.Task, error)
	ListUserTasks(ctx context.Context, userID uuid.UUID, limit, offset int) ([]task.Task, int, error)
	ListAnyTasks(ctx context.Context, limit, offset int) ([]task.Task, int, error)
	UpdateUserTaskStatus(ctx context.Context, userID uuid.UUID, id int64, status string) error
	UpdateAnyTaskStatus(ctx context.Context, id int64, status string) error
	UpdateUserTask(ctx context.Context, userID uuid.UUID, id int64, name, description string) error
	UpdateAnyTask(ctx context.Context, id int64, name, description string) error
	DeleteUserTask(ctx context.Context, userID uuid.UUID, id int64) error
	DeleteAnyTask(ctx context.Context, id int64) error
	CreateUserBoard(ctx context.Context, userID uuid.UUID, name string) (task.Board, error)
	ListUserBoards(ctx context.Context, userID uuid.UUID) ([]task.Board, error)
	ListAnyBoards(ctx context.Context) ([]task.Board, error)
	ListUserBoardTasks(ctx context.Context, userID uuid.UUID, boardID int64, limit, offset int) ([]task.Task, int, error)
	ListAnyBoardTasks(ctx context.Context, boardID int64, limit, offset int) ([]task.Task, int, error)
}

type TaskOrderingService interface {
	ReorderUserBoardTasks(ctx context.Context, userID uuid.UUID, boardID int64, status string, taskIDs []int64) error
	ReorderAnyBoardTasks(ctx context.Context, boardID int64, status string, taskIDs []int64) error
}

type createOwnedTaskRequest struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Tags        []string `json:"tags"`
	BoardID     *int64   `json:"board_id,omitempty"`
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
	Status  string  `json:"status"`
	TaskIDs []int64 `json:"task_ids"`
}

type reorderBoardTasksRequest struct {
	Status  string  `json:"status"`
	TaskIDs []int64 `json:"task_ids"`
}

type boardResponse struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	IsDefault bool      `json:"is_default"`
	Role      string    `json:"role"`
	TaskCount int       `json:"task_count"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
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
	service, ok := h.taskService.(OwnedTaskService)
	if !ok || identityHandler == nil {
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
	mux.Handle("PATCH /tasks/{id}/status", validateOrigin(
		identityHandler.allowedOrigin,
		identityHandler.RequireAuthentication(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h.updateOwnedTaskStatus(w, r, service)
		})),
	))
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

	createdTask, err := service.SubmitUserTaskWithDetailsInBoard(r.Context(), user.ID, request.BoardID, request.Name, request.Description, request.Tags)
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
	return boardResponse{
		ID: board.ID, Name: board.Name, IsDefault: board.IsDefault,
		Role: role, TaskCount: board.TaskCount,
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

	request.Status = strings.TrimSpace(request.Status)
	if request.Status == "" || request.TaskIDs == nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "status and task_ids are required"})
		return
	}

	orderingService, ok := service.(TaskOrderingService)
	if !ok {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "task ordering service temporarily unavailable"})
		return
	}

	if user.Role == identity.RoleAdmin {
		err = orderingService.ReorderAnyBoardTasks(r.Context(), boardID, request.Status, request.TaskIDs)
	} else {
		err = orderingService.ReorderUserBoardTasks(r.Context(), user.ID, boardID, request.Status, request.TaskIDs)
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
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid task order"})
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

	request.Status = strings.TrimSpace(request.Status)
	if request.Status == "" || request.TaskIDs == nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "status and task_ids are required"})
		return
	}

	moveService, ok := service.(TaskMoveService)
	if !ok {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{Error: "task move service temporarily unavailable"})
		return
	}

	move := task.TaskMove{
		BoardID: boardID,
		TaskID:  taskID,
		Status:  request.Status,
		TaskIDs: request.TaskIDs,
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
			UpdateAnyTaskByActor(context.Context, uuid.UUID, int64, string, string) error
		}); ok {
			err = actorService.UpdateAnyTaskByActor(r.Context(), user.ID, id, request.Name, request.Description)
		} else {
			err = service.UpdateAnyTask(r.Context(), id, request.Name, request.Description)
		}
	} else {
		err = service.UpdateUserTask(r.Context(), user.ID, id, request.Name, request.Description)
	}

	if err != nil {
		switch {
		case errors.Is(err, task.ErrForbidden):
			writeForbiddenBoardRole(w)
		case errors.Is(err, task.ErrNotFound):
			writeJSON(w, http.StatusNotFound, errorResponse{Error: "task not found"})
		case errors.Is(err, task.ErrInvalidTransition):
			writeJSON(w, http.StatusConflict, errorResponse{Error: "only pending tasks can be edited"})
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

func (h *Handler) updateOwnedTaskStatus(w http.ResponseWriter, r *http.Request, service OwnedTaskService) {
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

	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)

	var request updateTaskStatusRequest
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

	if strings.TrimSpace(request.Status) == "" {
		writeJSON(w, http.StatusBadRequest, errorResponse{
			Error: "status is required",
		})
		return
	}

	if user.Role == identity.RoleAdmin {
		if actorService, ok := service.(interface {
			UpdateAnyTaskStatusByActor(context.Context, uuid.UUID, int64, string) error
		}); ok {
			err = actorService.UpdateAnyTaskStatusByActor(r.Context(), user.ID, id, request.Status)
		} else {
			err = service.UpdateAnyTaskStatus(r.Context(), id, request.Status)
		}
	} else {
		err = service.UpdateUserTaskStatus(r.Context(), user.ID, id, request.Status)
	}

	if err != nil {
		switch {
		case errors.Is(err, task.ErrForbidden):
			writeForbiddenBoardRole(w)
		case errors.Is(err, task.ErrNotFound):
			writeJSON(w, http.StatusNotFound, errorResponse{
				Error: "task not found",
			})
		case errors.Is(err, task.ErrInvalidStatus):
			writeJSON(w, http.StatusBadRequest, errorResponse{
				Error: "invalid task status",
			})
		default:
			writeJSON(w, http.StatusInternalServerError, errorResponse{
				Error: "failed to update task status",
			})
		}
		return
	}

	w.WriteHeader(http.StatusNoContent)
}
