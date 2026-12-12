package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Arman9128/go-backend-engineering/internal/task"
)

type WorkflowService interface {
	ListBoardStatuses(ctx context.Context, actor task.Actor, boardID int64) ([]task.BoardStatus, error)
	CreateBoardStatus(ctx context.Context, actor task.Actor, boardID int64, draft task.StatusDraft) (task.BoardStatus, error)
	UpdateBoardStatus(ctx context.Context, actor task.Actor, boardID, statusID int64, draft task.StatusDraft) (task.BoardStatus, error)
	ReorderBoardStatuses(ctx context.Context, actor task.Actor, boardID int64, statusIDs []int64) ([]task.BoardStatus, error)
	DeleteBoardStatus(ctx context.Context, actor task.Actor, deletion task.StatusDeletion) error
}

// BoardActivityService lists the workflow history of a board.
type BoardActivityService interface {
	ListBoardActivity(ctx context.Context, actor task.Actor, boardID int64, limit, offset int) ([]task.BoardActivity, int, error)
}

type boardActivityListResponse struct {
	Items  []task.BoardActivity `json:"items"`
	Total  int                  `json:"total"`
	Limit  int                  `json:"limit"`
	Offset int                  `json:"offset"`
}

// statusRequest is the body of status creation and update. Omitted fields
// are left unchanged by an update.
type statusRequest struct {
	Name      *string `json:"name"`
	Color     *string `json:"color"`
	IsInitial *bool   `json:"is_initial"`
	IsFinal   *bool   `json:"is_final"`
}

func (r statusRequest) draft() task.StatusDraft {
	return task.StatusDraft{Name: r.Name, Color: r.Color, IsInitial: r.IsInitial, IsFinal: r.IsFinal}
}

type reorderStatusesRequest struct {
	StatusIDs []int64 `json:"status_ids"`
}

type boardStatusResponse struct {
	ID        int64     `json:"id"`
	BoardID   int64     `json:"board_id"`
	Name      string    `json:"name"`
	Color     string    `json:"color"`
	Position  int       `json:"position"`
	IsInitial bool      `json:"is_initial"`
	IsFinal   bool      `json:"is_final"`
	TaskCount int       `json:"task_count"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type boardStatusListResponse struct {
	Items []boardStatusResponse `json:"items"`
}

func newBoardStatusResponse(status task.BoardStatus) boardStatusResponse {
	return boardStatusResponse{
		ID:        status.ID,
		BoardID:   status.BoardID,
		Name:      status.Name,
		Color:     status.Color,
		Position:  status.Position,
		IsInitial: status.IsInitial,
		IsFinal:   status.IsFinal,
		TaskCount: status.TaskCount,
		CreatedAt: status.CreatedAt,
		UpdatedAt: status.UpdatedAt,
	}
}

func newBoardStatusListResponse(statuses []task.BoardStatus) boardStatusListResponse {
	items := make([]boardStatusResponse, 0, len(statuses))
	for _, status := range statuses {
		items = append(items, newBoardStatusResponse(status))
	}
	return boardStatusListResponse{Items: items}
}

func (h *Handler) registerWorkflowRoutes(mux *http.ServeMux, identityHandler *IdentityHandler, service WorkflowService) {
	mutation := func(handler func(http.ResponseWriter, *http.Request, WorkflowService)) http.Handler {
		return validateOrigin(
			identityHandler.allowedOrigin,
			identityHandler.RequireAuthentication(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				handler(w, r, service)
			})),
		)
	}

	mux.Handle("GET /boards/{id}/statuses", identityHandler.RequireAuthentication(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.listBoardStatuses(w, r, service)
	})))
	mux.Handle("POST /boards/{id}/statuses", mutation(h.createBoardStatus))
	mux.Handle("PUT /boards/{id}/statuses/order", mutation(h.reorderBoardStatuses))
	mux.Handle("PATCH /boards/{id}/statuses/{statusId}", mutation(h.updateBoardStatus))
	mux.Handle("DELETE /boards/{id}/statuses/{statusId}", mutation(h.deleteBoardStatus))

	if activityService, ok := service.(BoardActivityService); ok {
		mux.Handle("GET /boards/{id}/activity", identityHandler.RequireAuthentication(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h.listBoardActivity(w, r, activityService)
		})))
	}
}

// listBoardActivity returns one page of the board's workflow history,
// newest first, with the same pagination as task activity.
func (h *Handler) listBoardActivity(w http.ResponseWriter, r *http.Request, service BoardActivityService) {
	actor, boardID, _, ok := workflowRequest(w, r, false)
	if !ok {
		return
	}

	limit, offset, ok := parseTaskListPagination(r)
	if !ok {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid pagination parameters"})
		return
	}

	items, total, err := service.ListBoardActivity(r.Context(), actor, boardID, limit, offset)
	if err != nil {
		writeWorkflowError(w, err, "failed to list board activity")
		return
	}
	if items == nil {
		items = make([]task.BoardActivity, 0)
	}
	writeJSON(w, http.StatusOK, boardActivityListResponse{Items: items, Total: total, Limit: limit, Offset: offset})
}

// workflowRequest authenticates the caller and parses the board ID and,
// when withStatus is set, the status ID from the path.
func workflowRequest(w http.ResponseWriter, r *http.Request, withStatus bool) (task.Actor, int64, int64, bool) {
	actor, boardID, _, ok := boardMemberRequest(w, r, false)
	if !ok {
		return task.Actor{}, 0, 0, false
	}

	var statusID int64
	if withStatus {
		id, ok := pathID(w, r, "statusId", "status")
		if !ok {
			return task.Actor{}, 0, 0, false
		}
		statusID = id
	}
	return actor, boardID, statusID, true
}

func writeWorkflowError(w http.ResponseWriter, err error, fallback string) {
	switch {
	case errors.Is(err, task.ErrBoardNotFound):
		writeJSON(w, http.StatusNotFound, errorResponse{Error: "board not found"})
	case errors.Is(err, task.ErrForbidden):
		writeJSON(w, http.StatusForbidden, errorResponse{Error: "only the board owner can change its workflow"})
	case errors.Is(err, task.ErrStatusNotFound):
		writeJSON(w, http.StatusNotFound, errorResponse{Error: "status not found on this board"})
	case errors.Is(err, task.ErrStatusExists):
		writeJSON(w, http.StatusConflict, errorResponse{Error: "a status with this name already exists on the board"})
	case errors.Is(err, task.ErrInvalidStatus):
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid status: " + reason(err, task.ErrInvalidStatus)})
	case errors.Is(err, task.ErrWorkflowConflict):
		writeJSON(w, http.StatusConflict, errorResponse{Error: reason(err, task.ErrWorkflowConflict)})
	default:
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: fallback})
	}
}

// reason returns the explanation attached directly to sentinel, such as
// "name must contain 1 to 50 characters" for a validation error, without
// the outer operation context or internal details.
func reason(err, sentinel error) string {
	for err != nil {
		if errors.Unwrap(err) == sentinel {
			return strings.TrimSuffix(err.Error(), ": "+sentinel.Error())
		}
		err = errors.Unwrap(err)
	}
	return sentinel.Error()
}

func (h *Handler) listBoardStatuses(w http.ResponseWriter, r *http.Request, service WorkflowService) {
	actor, boardID, _, ok := workflowRequest(w, r, false)
	if !ok {
		return
	}

	statuses, err := service.ListBoardStatuses(r.Context(), actor, boardID)
	if err != nil {
		writeWorkflowError(w, err, "failed to list board statuses")
		return
	}
	writeJSON(w, http.StatusOK, newBoardStatusListResponse(statuses))
}

func (h *Handler) createBoardStatus(w http.ResponseWriter, r *http.Request, service WorkflowService) {
	actor, boardID, _, ok := workflowRequest(w, r, false)
	if !ok {
		return
	}

	var request statusRequest
	if !decodeSingleJSON(w, r, &request) {
		return
	}

	status, err := service.CreateBoardStatus(r.Context(), actor, boardID, request.draft())
	if err != nil {
		writeWorkflowError(w, err, "failed to create status")
		return
	}
	writeJSON(w, http.StatusCreated, newBoardStatusResponse(status))
}

func (h *Handler) updateBoardStatus(w http.ResponseWriter, r *http.Request, service WorkflowService) {
	actor, boardID, statusID, ok := workflowRequest(w, r, true)
	if !ok {
		return
	}

	var request statusRequest
	if !decodeSingleJSON(w, r, &request) {
		return
	}

	status, err := service.UpdateBoardStatus(r.Context(), actor, boardID, statusID, request.draft())
	if err != nil {
		writeWorkflowError(w, err, "failed to update status")
		return
	}
	writeJSON(w, http.StatusOK, newBoardStatusResponse(status))
}

func (h *Handler) reorderBoardStatuses(w http.ResponseWriter, r *http.Request, service WorkflowService) {
	actor, boardID, _, ok := workflowRequest(w, r, false)
	if !ok {
		return
	}

	var request reorderStatusesRequest
	if !decodeSingleJSON(w, r, &request) {
		return
	}

	statuses, err := service.ReorderBoardStatuses(r.Context(), actor, boardID, request.StatusIDs)
	if err != nil {
		writeWorkflowError(w, err, "failed to reorder statuses")
		return
	}
	writeJSON(w, http.StatusOK, newBoardStatusListResponse(statuses))
}

// deleteBoardStatus deletes a status. A status with tasks needs the
// target_status_id query parameter: the status its tasks move to.
func (h *Handler) deleteBoardStatus(w http.ResponseWriter, r *http.Request, service WorkflowService) {
	actor, boardID, statusID, ok := workflowRequest(w, r, true)
	if !ok {
		return
	}

	var targetID int64
	if value := r.URL.Query().Get("target_status_id"); value != "" {
		id, err := strconv.ParseInt(value, 10, 64)
		if err != nil || id <= 0 {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid target_status_id"})
			return
		}
		targetID = id
	}

	err := service.DeleteBoardStatus(r.Context(), actor, task.StatusDeletion{
		BoardID:        boardID,
		StatusID:       statusID,
		TargetStatusID: targetID,
	})
	if err != nil {
		writeWorkflowError(w, err, "failed to delete status")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
