package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/Arman9128/go-backend-engineering/internal/task"
)

// LabelService manages a board's labels; see task.LabelStorage.
type LabelService interface {
	ListBoardLabels(ctx context.Context, actor task.Actor, boardID int64) ([]task.Label, error)
	CreateBoardLabel(ctx context.Context, actor task.Actor, boardID int64, draft task.LabelDraft) (task.Label, error)
	UpdateBoardLabel(ctx context.Context, actor task.Actor, boardID, labelID int64, draft task.LabelDraft) (task.Label, error)
	DeleteBoardLabel(ctx context.Context, actor task.Actor, boardID, labelID int64) error
}

// labelRequest is the body of label creation and update. Omitted fields are
// left unchanged by an update.
type labelRequest struct {
	Name  *string `json:"name"`
	Color *string `json:"color"`
}

type boardLabelResponse struct {
	ID        int64     `json:"id"`
	BoardID   int64     `json:"board_id"`
	Name      string    `json:"name"`
	Color     string    `json:"color"`
	TaskCount int       `json:"task_count"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type boardLabelListResponse struct {
	Items []boardLabelResponse `json:"items"`
}

func newBoardLabelResponse(label task.Label) boardLabelResponse {
	return boardLabelResponse{
		ID:        label.ID,
		BoardID:   label.BoardID,
		Name:      label.Name,
		Color:     label.Color,
		TaskCount: label.TaskCount,
		CreatedAt: label.CreatedAt,
		UpdatedAt: label.UpdatedAt,
	}
}

func (h *Handler) registerLabelRoutes(mux *http.ServeMux, identityHandler *IdentityHandler, service LabelService) {
	authenticated := func(handler func(http.ResponseWriter, *http.Request, LabelService)) http.Handler {
		return identityHandler.RequireAuthentication(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			handler(w, r, service)
		}))
	}
	mutation := func(handler func(http.ResponseWriter, *http.Request, LabelService)) http.Handler {
		return validateOrigin(identityHandler.allowedOrigin, authenticated(handler))
	}

	mux.Handle("GET /boards/{id}/labels", authenticated(h.listBoardLabels))
	mux.Handle("POST /boards/{id}/labels", mutation(h.createBoardLabel))
	mux.Handle("PATCH /boards/{id}/labels/{labelId}", mutation(h.updateBoardLabel))
	mux.Handle("DELETE /boards/{id}/labels/{labelId}", mutation(h.deleteBoardLabel))
}

// labelRequestTarget authenticates the caller and parses the board ID and,
// with withLabel, the label ID from the path.
func labelRequestTarget(w http.ResponseWriter, r *http.Request, withLabel bool) (task.Actor, int64, int64, bool) {
	actor, boardID, _, ok := boardMemberRequest(w, r, false)
	if !ok {
		return task.Actor{}, 0, 0, false
	}
	var labelID int64
	if withLabel {
		id, err := strconv.ParseInt(r.PathValue("labelId"), 10, 64)
		if err != nil || id <= 0 {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid label ID"})
			return task.Actor{}, 0, 0, false
		}
		labelID = id
	}
	return actor, boardID, labelID, true
}

func writeLabelError(w http.ResponseWriter, err error, fallback string) {
	switch {
	case errors.Is(err, task.ErrBoardNotFound):
		writeJSON(w, http.StatusNotFound, errorResponse{Error: "board not found"})
	case errors.Is(err, task.ErrForbidden):
		writeJSON(w, http.StatusForbidden, errorResponse{Error: "viewers cannot change labels"})
	case errors.Is(err, task.ErrLabelNotFound):
		writeJSON(w, http.StatusNotFound, errorResponse{Error: task.ErrLabelNotFound.Error()})
	case errors.Is(err, task.ErrLabelExists):
		writeJSON(w, http.StatusConflict, errorResponse{Error: task.ErrLabelExists.Error()})
	case errors.Is(err, task.ErrInvalidLabel):
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid label: " + reason(err, task.ErrInvalidLabel)})
	default:
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: fallback})
	}
}

func (h *Handler) listBoardLabels(w http.ResponseWriter, r *http.Request, service LabelService) {
	actor, boardID, _, ok := labelRequestTarget(w, r, false)
	if !ok {
		return
	}
	labels, err := service.ListBoardLabels(r.Context(), actor, boardID)
	if err != nil {
		writeLabelError(w, err, "failed to list labels")
		return
	}
	items := make([]boardLabelResponse, 0, len(labels))
	for _, label := range labels {
		items = append(items, newBoardLabelResponse(label))
	}
	writeJSON(w, http.StatusOK, boardLabelListResponse{Items: items})
}

func (h *Handler) createBoardLabel(w http.ResponseWriter, r *http.Request, service LabelService) {
	actor, boardID, _, ok := labelRequestTarget(w, r, false)
	if !ok {
		return
	}
	var request labelRequest
	if !decodeSingleJSON(w, r, &request) {
		return
	}
	label, err := service.CreateBoardLabel(r.Context(), actor, boardID, task.LabelDraft{Name: request.Name, Color: request.Color})
	if err != nil {
		writeLabelError(w, err, "failed to create label")
		return
	}
	writeJSON(w, http.StatusCreated, newBoardLabelResponse(label))
}

func (h *Handler) updateBoardLabel(w http.ResponseWriter, r *http.Request, service LabelService) {
	actor, boardID, labelID, ok := labelRequestTarget(w, r, true)
	if !ok {
		return
	}
	var request labelRequest
	if !decodeSingleJSON(w, r, &request) {
		return
	}
	label, err := service.UpdateBoardLabel(r.Context(), actor, boardID, labelID, task.LabelDraft{Name: request.Name, Color: request.Color})
	if err != nil {
		writeLabelError(w, err, "failed to update label")
		return
	}
	writeJSON(w, http.StatusOK, newBoardLabelResponse(label))
}

func (h *Handler) deleteBoardLabel(w http.ResponseWriter, r *http.Request, service LabelService) {
	actor, boardID, labelID, ok := labelRequestTarget(w, r, true)
	if !ok {
		return
	}
	if err := service.DeleteBoardLabel(r.Context(), actor, boardID, labelID); err != nil {
		writeLabelError(w, err, "failed to delete label")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
