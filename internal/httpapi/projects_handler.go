package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/Arman9128/go-backend-engineering/internal/identity"
	"github.com/Arman9128/go-backend-engineering/internal/task"
)

// ProjectService manages projects; see task.ProjectStorage.
type ProjectService interface {
	ListProjects(ctx context.Context, actor task.Actor) ([]task.Project, error)
	GetProject(ctx context.Context, actor task.Actor, projectID int64) (task.Project, []task.Board, error)
	CreateProject(ctx context.Context, actor task.Actor, draft task.ProjectDraft) (task.Project, error)
	UpdateProject(ctx context.Context, actor task.Actor, projectID int64, draft task.ProjectDraft) (task.Project, error)
	DeleteProject(ctx context.Context, actor task.Actor, projectID int64) error
	SetBoardProject(ctx context.Context, actor task.Actor, boardID int64, projectID *int64) (task.Board, error)
	ProjectAnalytics(ctx context.Context, actor task.Actor, projectID int64) (task.ProjectAnalytics, error)
}

// projectRequest is the body of project creation and update. Omitted fields
// are left unchanged by an update.
type projectRequest struct {
	Name        *string `json:"name"`
	Description *string `json:"description"`
}

type projectResponse struct {
	ID          int64     `json:"id"`
	OwnerID     uuid.UUID `json:"owner_id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	BoardCount  int       `json:"board_count"`
	TaskCount   int       `json:"task_count"`
	// CanManage tells whether the user may change the project.
	CanManage bool      `json:"can_manage"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type projectListResponse struct {
	Items []projectResponse `json:"items"`
}

type projectDetailsResponse struct {
	projectResponse
	Boards []boardResponse `json:"boards"`
}

type boardAnalyticsResponse struct {
	BoardID      int64  `json:"board_id"`
	Name         string `json:"name"`
	TaskCount    int    `json:"task_count"`
	DoneCount    int    `json:"done_count"`
	OverdueCount int    `json:"overdue_count"`
}

type assigneeAnalyticsResponse struct {
	Assignee  assigneeResponse `json:"assignee"`
	OpenCount int              `json:"open_count"`
}

type weekCountResponse struct {
	WeekStart string `json:"week_start"`
	Count     int    `json:"count"`
}

type projectAnalyticsResponse struct {
	TaskCount       int `json:"task_count"`
	OpenCount       int `json:"open_count"`
	DoneCount       int `json:"done_count"`
	OverdueCount    int `json:"overdue_count"`
	DueSoonCount    int `json:"due_soon_count"`
	UnassignedCount int `json:"unassigned_count"`
	// OpenByPriority counts open tasks by priority; every priority is listed.
	OpenByPriority map[string]int              `json:"open_by_priority"`
	ByBoard        []boardAnalyticsResponse    `json:"by_board"`
	ByAssignee     []assigneeAnalyticsResponse `json:"by_assignee"`
	CreatedByWeek  []weekCountResponse         `json:"created_by_week"`
}

func newProjectResponse(project task.Project, actor task.Actor) projectResponse {
	return projectResponse{
		ID:          project.ID,
		OwnerID:     project.OwnerID,
		Name:        project.Name,
		Description: project.Description,
		BoardCount:  project.BoardCount,
		TaskCount:   project.TaskCount,
		CanManage:   actor.Admin || project.OwnerID == actor.ID,
		CreatedAt:   project.CreatedAt,
		UpdatedAt:   project.UpdatedAt,
	}
}

func newProjectAnalyticsResponse(analytics task.ProjectAnalytics) projectAnalyticsResponse {
	response := projectAnalyticsResponse{
		TaskCount:       analytics.TaskCount,
		OpenCount:       analytics.TaskCount - analytics.DoneCount,
		DoneCount:       analytics.DoneCount,
		OverdueCount:    analytics.OverdueCount,
		DueSoonCount:    analytics.DueSoonCount,
		UnassignedCount: analytics.UnassignedCount,
		OpenByPriority:  map[string]int{},
		ByBoard:         make([]boardAnalyticsResponse, 0, len(analytics.ByBoard)),
		ByAssignee:      make([]assigneeAnalyticsResponse, 0, len(analytics.ByAssignee)),
		CreatedByWeek:   make([]weekCountResponse, 0, len(analytics.CreatedByWeek)),
	}
	for _, priority := range task.Priorities {
		response.OpenByPriority[priority] = analytics.ByPriority[priority]
	}
	for _, board := range analytics.ByBoard {
		response.ByBoard = append(response.ByBoard, boardAnalyticsResponse(board))
	}
	for _, item := range analytics.ByAssignee {
		response.ByAssignee = append(response.ByAssignee, assigneeAnalyticsResponse{
			Assignee:  assigneeResponse{ID: item.Assignee.ID, Name: item.Assignee.Name, Email: item.Assignee.Email},
			OpenCount: item.OpenCount,
		})
	}
	for _, week := range analytics.CreatedByWeek {
		response.CreatedByWeek = append(response.CreatedByWeek, weekCountResponse{
			WeekStart: week.WeekStart.Format(task.DueDateLayout),
			Count:     week.Count,
		})
	}
	return response
}

func (h *Handler) registerProjectRoutes(mux *http.ServeMux, identityHandler *IdentityHandler, service ProjectService) {
	authenticated := func(handler func(http.ResponseWriter, *http.Request, ProjectService)) http.Handler {
		return identityHandler.RequireAuthentication(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			handler(w, r, service)
		}))
	}
	mutation := func(handler func(http.ResponseWriter, *http.Request, ProjectService)) http.Handler {
		return validateOrigin(identityHandler.allowedOrigin, authenticated(handler))
	}

	mux.Handle("GET /projects", authenticated(h.listProjects))
	mux.Handle("POST /projects", mutation(h.createProject))
	mux.Handle("GET /projects/{id}", authenticated(h.getProject))
	mux.Handle("PATCH /projects/{id}", mutation(h.updateProject))
	mux.Handle("DELETE /projects/{id}", mutation(h.deleteProject))
	mux.Handle("GET /projects/{id}/analytics", authenticated(h.projectAnalytics))
	mux.Handle("PUT /boards/{id}/project", mutation(h.setBoardProject))
}

func projectActor(w http.ResponseWriter, r *http.Request) (task.Actor, bool) {
	user, ok := authenticatedTaskUser(w, r)
	if !ok {
		return task.Actor{}, false
	}
	return task.Actor{ID: user.ID, Admin: user.Role == identity.RoleAdmin}, true
}

// projectTarget reads the actor and the ID in the path, which names a
// project, or a board for PUT /boards/{id}/project.
func projectTarget(w http.ResponseWriter, r *http.Request, what string) (task.Actor, int64, bool) {
	actor, ok := projectActor(w, r)
	if !ok {
		return task.Actor{}, 0, false
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid " + what + " ID"})
		return task.Actor{}, 0, false
	}
	return actor, id, true
}

func writeProjectError(w http.ResponseWriter, err error, fallback string) {
	switch {
	case errors.Is(err, task.ErrProjectNotFound):
		writeJSON(w, http.StatusNotFound, errorResponse{Error: "project not found"})
	case errors.Is(err, task.ErrBoardNotFound):
		writeJSON(w, http.StatusNotFound, errorResponse{Error: "board not found"})
	case errors.Is(err, task.ErrForbidden):
		writeJSON(w, http.StatusForbidden, errorResponse{Error: "only the owner can change this"})
	case errors.Is(err, task.ErrProjectExists):
		writeJSON(w, http.StatusConflict, errorResponse{Error: task.ErrProjectExists.Error()})
	case errors.Is(err, task.ErrInvalidProject):
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: reason(err, task.ErrInvalidProject)})
	default:
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: fallback})
	}
}

func (h *Handler) listProjects(w http.ResponseWriter, r *http.Request, service ProjectService) {
	actor, ok := projectActor(w, r)
	if !ok {
		return
	}
	projects, err := service.ListProjects(r.Context(), actor)
	if err != nil {
		writeProjectError(w, err, "failed to list projects")
		return
	}
	items := make([]projectResponse, 0, len(projects))
	for _, project := range projects {
		items = append(items, newProjectResponse(project, actor))
	}
	writeJSON(w, http.StatusOK, projectListResponse{Items: items})
}

func (h *Handler) createProject(w http.ResponseWriter, r *http.Request, service ProjectService) {
	actor, ok := projectActor(w, r)
	if !ok {
		return
	}
	var request projectRequest
	if !decodeSingleJSON(w, r, &request) {
		return
	}
	project, err := service.CreateProject(r.Context(), actor, task.ProjectDraft{Name: request.Name, Description: request.Description})
	if err != nil {
		writeProjectError(w, err, "failed to create project")
		return
	}
	writeJSON(w, http.StatusCreated, newProjectResponse(project, actor))
}

func (h *Handler) getProject(w http.ResponseWriter, r *http.Request, service ProjectService) {
	actor, projectID, ok := projectTarget(w, r, "project")
	if !ok {
		return
	}
	project, boards, err := service.GetProject(r.Context(), actor, projectID)
	if err != nil {
		writeProjectError(w, err, "failed to get project")
		return
	}
	response := projectDetailsResponse{
		projectResponse: newProjectResponse(project, actor),
		Boards:          make([]boardResponse, 0, len(boards)),
	}
	for i := range boards {
		response.Boards = append(response.Boards, newBoardResponse(&boards[i]))
	}
	writeJSON(w, http.StatusOK, response)
}

func (h *Handler) updateProject(w http.ResponseWriter, r *http.Request, service ProjectService) {
	actor, projectID, ok := projectTarget(w, r, "project")
	if !ok {
		return
	}
	var request projectRequest
	if !decodeSingleJSON(w, r, &request) {
		return
	}
	project, err := service.UpdateProject(r.Context(), actor, projectID, task.ProjectDraft{Name: request.Name, Description: request.Description})
	if err != nil {
		writeProjectError(w, err, "failed to update project")
		return
	}
	writeJSON(w, http.StatusOK, newProjectResponse(project, actor))
}

func (h *Handler) deleteProject(w http.ResponseWriter, r *http.Request, service ProjectService) {
	actor, projectID, ok := projectTarget(w, r, "project")
	if !ok {
		return
	}
	if err := service.DeleteProject(r.Context(), actor, projectID); err != nil {
		writeProjectError(w, err, "failed to delete project")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) projectAnalytics(w http.ResponseWriter, r *http.Request, service ProjectService) {
	actor, projectID, ok := projectTarget(w, r, "project")
	if !ok {
		return
	}
	analytics, err := service.ProjectAnalytics(r.Context(), actor, projectID)
	if err != nil {
		writeProjectError(w, err, "failed to compute project analytics")
		return
	}
	writeJSON(w, http.StatusOK, newProjectAnalyticsResponse(analytics))
}

func (h *Handler) setBoardProject(w http.ResponseWriter, r *http.Request, service ProjectService) {
	actor, boardID, ok := projectTarget(w, r, "board")
	if !ok {
		return
	}
	// The body is {"project_id": <id or null>}; null takes the board out of
	// its project. A raw map tells a null from a missing field.
	var raw map[string]json.RawMessage
	if !decodeSingleJSON(w, r, &raw) {
		return
	}
	value, present := raw["project_id"]
	if !present || len(raw) != 1 {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "the body must be {\"project_id\": <id or null>}"})
		return
	}
	var projectID *int64
	if err := json.Unmarshal(value, &projectID); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "project_id must be a project ID or null"})
		return
	}
	board, err := service.SetBoardProject(r.Context(), actor, boardID, projectID)
	if err != nil {
		writeProjectError(w, err, "failed to move board")
		return
	}
	writeJSON(w, http.StatusOK, newBoardResponse(&board))
}
