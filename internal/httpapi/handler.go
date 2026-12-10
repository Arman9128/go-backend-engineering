package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/Arman9128/go-backend-engineering/internal/task"
	"github.com/google/uuid"
)

type HealthChecker interface {
	PingContext(ctx context.Context) error
}

type Handler struct {
	taskService OwnedTaskService
	db          HealthChecker
	statusHub   *WebSocketHub
}

func (h *Handler) SetWebSocketHub(hub *WebSocketHub) {
	h.statusHub = hub
}

func NewHandler(taskService OwnedTaskService, db HealthChecker) *Handler {
	return &Handler{
		taskService: taskService,
		db:          db,
	}
}

// updateTaskRequest edits a task. The description is HTML from the
// rich-text editor and is sanitized by the service; an omitted priority
// keeps the current one.
//
// assignee_id is optional too: omitted keeps the assignee, null removes
// it, and a user ID assigns the task to that board owner or editor.
type updateTaskRequest struct {
	Name        string       `json:"name"`
	Description string       `json:"description"`
	Priority    string       `json:"priority"`
	AssigneeID  optionalUUID `json:"assignee_id"`
}

func (r updateTaskRequest) edit() task.TaskEdit {
	return task.TaskEdit{
		Name:        r.Name,
		Description: r.Description,
		Priority:    r.Priority,
		SetAssignee: r.AssigneeID.Set,
		AssigneeID:  r.AssigneeID.Value,
	}
}

// optionalUUID tells an omitted JSON field (Set is false) from null (Set
// is true, Value is nil).
type optionalUUID struct {
	Set   bool
	Value *uuid.UUID
}

func (o *optionalUUID) UnmarshalJSON(data []byte) error {
	o.Set = true
	if string(data) == "null" {
		o.Value = nil
		return nil
	}
	var id uuid.UUID
	if err := json.Unmarshal(data, &id); err != nil {
		return err
	}
	o.Value = &id
	return nil
}

type assigneeResponse struct {
	ID    uuid.UUID `json:"id"`
	Name  string    `json:"name"`
	Email string    `json:"email"`
}

type taskStatusResponse struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Color string `json:"color"`
}

type taskResponse struct {
	ID          int64              `json:"id"`
	BoardID     int64              `json:"board_id"`
	Name        string             `json:"name"`
	Description string             `json:"description"`
	Priority    string             `json:"priority"`
	Assignee    *assigneeResponse  `json:"assignee"`
	StatusID    int64              `json:"status_id"`
	Status      taskStatusResponse `json:"status"`
	Position    int64              `json:"position"`
	CreatedAt   time.Time          `json:"created_at"`
	ProcessedAt *time.Time         `json:"processed_at"`
	Tags        []string           `json:"tags"`
}

type errorResponse struct {
	Error string `json:"error"`
}

type healthResponse struct {
	Status   string `json:"status"`
	Database string `json:"database"`
}

func (h *Handler) health(w http.ResponseWriter, r *http.Request) {
	if err := h.db.PingContext(r.Context()); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, healthResponse{
			Status:   "unavailable",
			Database: "unavailable",
		})
		return
	}

	writeJSON(w, http.StatusOK, healthResponse{
		Status:   "ok",
		Database: "ok",
	})
}

func newTaskResponse(taskData *task.Task) taskResponse {
	tags := taskData.Tags
	if tags == nil {
		tags = []string{}
	}

	var assignee *assigneeResponse
	if taskData.Assignee != nil {
		assignee = &assigneeResponse{
			ID:    taskData.Assignee.ID,
			Name:  taskData.Assignee.Name,
			Email: taskData.Assignee.Email,
		}
	}

	return taskResponse{
		Assignee:    assignee,
		ID:          taskData.ID,
		BoardID:     taskData.BoardID,
		Name:        taskData.Name,
		Description: taskData.Description,
		Priority:    taskData.Priority,
		StatusID:    taskData.Status.ID,
		Status: taskStatusResponse{
			ID:    taskData.Status.ID,
			Name:  taskData.Status.Name,
			Color: taskData.Status.Color,
		},
		Position:    taskData.Position,
		CreatedAt:   taskData.CreatedAt,
		ProcessedAt: taskData.ProcessedAt,
		Tags:        tags,
	}
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	body, err := json.Marshal(data)
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(append(body, '\n'))
}
