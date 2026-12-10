package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/Arman9128/go-backend-engineering/internal/identity"
	"github.com/Arman9128/go-backend-engineering/internal/task"
)

// BoardManagementService pages through boards and renames and deletes them;
// see task.BoardManagementStorage.
type BoardManagementService interface {
	ListBoardsPage(ctx context.Context, actor task.Actor, limit, offset int) ([]task.Board, int, error)
	RenameBoard(ctx context.Context, actor task.Actor, boardID int64, name string) (task.Board, error)
	DeleteBoard(ctx context.Context, actor task.Actor, boardID int64) error
}

type renameBoardRequest struct {
	Name string `json:"name"`
}

type boardPageResponse struct {
	Items  []boardResponse `json:"items"`
	Total  int             `json:"total"`
	Limit  int             `json:"limit"`
	Offset int             `json:"offset"`
}

func (h *Handler) registerBoardRoutes(mux *http.ServeMux, identityHandler *IdentityHandler, service BoardManagementService) {
	mutation := func(handler func(http.ResponseWriter, *http.Request, BoardManagementService)) http.Handler {
		return validateOrigin(identityHandler.allowedOrigin, identityHandler.RequireAuthentication(
			http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { handler(w, r, service) }),
		))
	}
	mux.Handle("PATCH /boards/{id}", mutation(h.renameBoard))
	mux.Handle("DELETE /boards/{id}", mutation(h.deleteBoard))
}

// boardRequestTarget reads the actor and the board ID of a board request.
func boardRequestTarget(w http.ResponseWriter, r *http.Request) (task.Actor, int64, bool) {
	user, ok := authenticatedTaskUser(w, r)
	if !ok {
		return task.Actor{}, 0, false
	}
	boardID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || boardID <= 0 {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid board ID"})
		return task.Actor{}, 0, false
	}
	return task.Actor{ID: user.ID, Admin: user.Role == identity.RoleAdmin}, boardID, true
}

func writeBoardError(w http.ResponseWriter, err error, fallback string) {
	switch {
	case errors.Is(err, task.ErrBoardNotFound):
		writeJSON(w, http.StatusNotFound, errorResponse{Error: "board not found"})
	case errors.Is(err, task.ErrForbidden):
		writeJSON(w, http.StatusForbidden, errorResponse{Error: "only the board owner can change this board"})
	case errors.Is(err, task.ErrInvalidBoard):
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: reason(err, task.ErrInvalidBoard)})
	case errors.Is(err, task.ErrDefaultBoard):
		writeJSON(w, http.StatusConflict, errorResponse{Error: task.ErrDefaultBoard.Error()})
	default:
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: fallback})
	}
}

// listBoardsPage serves GET /boards when the request asks for a page with
// limit or offset; without them GET /boards lists every board.
func (h *Handler) listBoardsPage(w http.ResponseWriter, r *http.Request, service BoardManagementService) {
	user, ok := authenticatedTaskUser(w, r)
	if !ok {
		return
	}
	limit, offset, ok := parseTaskListPagination(r)
	if !ok {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid pagination parameters"})
		return
	}

	actor := task.Actor{ID: user.ID, Admin: user.Role == identity.RoleAdmin}
	boards, total, err := service.ListBoardsPage(r.Context(), actor, limit, offset)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "failed to list boards"})
		return
	}
	items := make([]boardResponse, 0, len(boards))
	for i := range boards {
		items = append(items, newBoardResponse(&boards[i]))
	}
	writeJSON(w, http.StatusOK, boardPageResponse{Items: items, Total: total, Limit: limit, Offset: offset})
}

func (h *Handler) renameBoard(w http.ResponseWriter, r *http.Request, service BoardManagementService) {
	actor, boardID, ok := boardRequestTarget(w, r)
	if !ok {
		return
	}
	var request renameBoardRequest
	if !decodeSingleJSON(w, r, &request) {
		return
	}
	board, err := service.RenameBoard(r.Context(), actor, boardID, request.Name)
	if err != nil {
		writeBoardError(w, err, "failed to rename board")
		return
	}
	writeJSON(w, http.StatusOK, newBoardResponse(&board))
}

func (h *Handler) deleteBoard(w http.ResponseWriter, r *http.Request, service BoardManagementService) {
	actor, boardID, ok := boardRequestTarget(w, r)
	if !ok {
		return
	}
	if err := service.DeleteBoard(r.Context(), actor, boardID); err != nil {
		writeBoardError(w, err, "failed to delete board")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
