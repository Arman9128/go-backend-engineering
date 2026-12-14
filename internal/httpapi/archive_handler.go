package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/Arman9128/go-backend-engineering/internal/task"
)

// ArchiveService archives and restores tasks and lists a board's archive;
// see task.ArchiveStorage for the permission rules.
type ArchiveService interface {
	ArchiveTask(ctx context.Context, actor task.Actor, taskID int64) (task.Task, error)
	RestoreTask(ctx context.Context, actor task.Actor, taskID int64) (task.Task, error)
	ListArchivedTasks(ctx context.Context, actor task.Actor, boardID int64, search string, limit, offset int) ([]task.Task, int, error)
}

func (h *Handler) registerArchiveRoutes(mux *http.ServeMux, identityHandler *IdentityHandler, service ArchiveService) {
	authenticated := func(handler func(http.ResponseWriter, *http.Request, ArchiveService)) http.Handler {
		return identityHandler.RequireAuthentication(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			handler(w, r, service)
		}))
	}
	mutation := func(handler func(http.ResponseWriter, *http.Request, ArchiveService)) http.Handler {
		return validateOrigin(identityHandler.allowedOrigin, authenticated(handler))
	}

	mux.Handle("POST /tasks/{id}/archive", mutation(h.archiveTask))
	mux.Handle("POST /tasks/{id}/restore", mutation(h.restoreTask))
	mux.Handle("GET /boards/{id}/archived-tasks", authenticated(h.listArchivedTasks))
}

func writeArchiveError(w http.ResponseWriter, err error, fallback string) {
	switch {
	case errors.Is(err, task.ErrBoardNotFound):
		writeJSON(w, http.StatusNotFound, errorResponse{Error: "board not found"})
	case errors.Is(err, task.ErrNotFound):
		writeJSON(w, http.StatusNotFound, errorResponse{Error: "task not found"})
	case errors.Is(err, task.ErrForbidden):
		writeForbiddenBoardRole(w)
	case errors.Is(err, task.ErrTaskArchived):
		writeJSON(w, http.StatusConflict, errorResponse{Error: "task is already archived"})
	case errors.Is(err, task.ErrNotArchived):
		writeJSON(w, http.StatusConflict, errorResponse{Error: task.ErrNotArchived.Error()})
	case errors.Is(err, task.ErrInvalidArchiveQuery):
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: reason(err, task.ErrInvalidArchiveQuery)})
	default:
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: fallback})
	}
}

// archiveRequestTarget authenticates the caller and parses the task ID.
func archiveRequestTarget(w http.ResponseWriter, r *http.Request) (task.Actor, int64, bool) {
	user, ok := authenticatedTaskUser(w, r)
	if !ok {
		return task.Actor{}, 0, false
	}
	taskID, ok := pathID(w, r, "id", "task")
	if !ok {
		return task.Actor{}, 0, false
	}
	return actorFor(user), taskID, true
}

func (h *Handler) archiveTask(w http.ResponseWriter, r *http.Request, service ArchiveService) {
	actor, taskID, ok := archiveRequestTarget(w, r)
	if !ok {
		return
	}
	archived, err := service.ArchiveTask(r.Context(), actor, taskID)
	if err != nil {
		writeArchiveError(w, err, "failed to archive task")
		return
	}
	writeJSON(w, http.StatusOK, newTaskResponse(&archived))
}

func (h *Handler) restoreTask(w http.ResponseWriter, r *http.Request, service ArchiveService) {
	actor, taskID, ok := archiveRequestTarget(w, r)
	if !ok {
		return
	}
	restored, err := service.RestoreTask(r.Context(), actor, taskID)
	if err != nil {
		writeArchiveError(w, err, "failed to restore task")
		return
	}
	writeJSON(w, http.StatusOK, newTaskResponse(&restored))
}

// parseArchiveSearch reads the optional q parameter: at most one value of
// valid UTF-8 text without NUL characters, at most
// task.MaxArchiveSearchLength characters once trimmed.
func parseArchiveSearch(r *http.Request) (string, bool) {
	values, exists := r.URL.Query()["q"]
	if !exists {
		return "", true
	}
	if len(values) != 1 {
		return "", false
	}
	search, err := task.NormalizeArchiveSearch(values[0])
	if err != nil {
		return "", false
	}
	return search, true
}

func (h *Handler) listArchivedTasks(w http.ResponseWriter, r *http.Request, service ArchiveService) {
	actor, boardID, _, ok := boardMemberRequest(w, r, false)
	if !ok {
		return
	}
	limit, offset, ok := parseTaskListPagination(r)
	if !ok {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid pagination parameters"})
		return
	}
	search, ok := parseArchiveSearch(r)
	if !ok {
		writeJSON(w, http.StatusBadRequest, errorResponse{
			Error: fmt.Sprintf("q must be text without NUL characters, at most %d characters long", task.MaxArchiveSearchLength),
		})
		return
	}

	items, total, err := service.ListArchivedTasks(r.Context(), actor, boardID, search, limit, offset)
	if err != nil {
		writeArchiveError(w, err, "failed to list archived tasks")
		return
	}
	responses := make([]taskResponse, 0, len(items))
	for i := range items {
		responses = append(responses, newTaskResponse(&items[i]))
	}
	writeJSON(w, http.StatusOK, taskListResponse{Items: responses, Total: total, Limit: limit, Offset: offset})
}
