package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/Arman9128/go-backend-engineering/internal/identity"
	"github.com/Arman9128/go-backend-engineering/internal/task"
)

// CommentService manages task comments; see task.CommentStorage for the
// permission rules.
type CommentService interface {
	ListTaskComments(ctx context.Context, actor task.Actor, taskID int64, limit, offset int) ([]task.Comment, int, error)
	AddTaskComment(ctx context.Context, actor task.Actor, taskID int64, body string) (task.Comment, error)
	UpdateTaskComment(ctx context.Context, actor task.Actor, taskID, commentID int64, body string) (task.Comment, error)
	DeleteTaskComment(ctx context.Context, actor task.Actor, taskID, commentID int64) error
}

type commentRequest struct {
	Body string `json:"body"`
}

type commentResponse struct {
	ID        int64             `json:"id"`
	TaskID    int64             `json:"task_id"`
	Author    *assigneeResponse `json:"author"`
	Body      string            `json:"body"`
	CreatedAt time.Time         `json:"created_at"`
	UpdatedAt time.Time         `json:"updated_at"`
}

type commentListResponse struct {
	Items  []commentResponse `json:"items"`
	Total  int               `json:"total"`
	Limit  int               `json:"limit"`
	Offset int               `json:"offset"`
}

func newCommentResponse(comment task.Comment) commentResponse {
	var author *assigneeResponse
	if comment.Author != nil {
		author = &assigneeResponse{ID: comment.Author.ID, Name: comment.Author.Name, Email: comment.Author.Email}
	}
	return commentResponse{
		ID:        comment.ID,
		TaskID:    comment.TaskID,
		Author:    author,
		Body:      comment.Body,
		CreatedAt: comment.CreatedAt,
		UpdatedAt: comment.UpdatedAt,
	}
}

func (h *Handler) registerCommentRoutes(mux *http.ServeMux, identityHandler *IdentityHandler, service CommentService) {
	authenticated := func(handler func(http.ResponseWriter, *http.Request, CommentService)) http.Handler {
		return identityHandler.RequireAuthentication(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			handler(w, r, service)
		}))
	}
	mutation := func(handler func(http.ResponseWriter, *http.Request, CommentService)) http.Handler {
		return validateOrigin(identityHandler.allowedOrigin, authenticated(handler))
	}

	mux.Handle("GET /tasks/{id}/comments", authenticated(h.listTaskComments))
	mux.Handle("POST /tasks/{id}/comments", mutation(h.addTaskComment))
	mux.Handle("PATCH /tasks/{id}/comments/{commentId}", mutation(h.updateTaskComment))
	mux.Handle("DELETE /tasks/{id}/comments/{commentId}", mutation(h.deleteTaskComment))
}

// commentRequestTarget reads the actor, the task ID and, with withComment,
// the comment ID of a comment request.
func commentRequestTarget(w http.ResponseWriter, r *http.Request, withComment bool) (task.Actor, int64, int64, bool) {
	user, ok := authenticatedTaskUser(w, r)
	if !ok {
		return task.Actor{}, 0, 0, false
	}
	taskID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || taskID <= 0 {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid task ID"})
		return task.Actor{}, 0, 0, false
	}
	var commentID int64
	if withComment {
		commentID, err = strconv.ParseInt(r.PathValue("commentId"), 10, 64)
		if err != nil || commentID <= 0 {
			writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid comment ID"})
			return task.Actor{}, 0, 0, false
		}
	}
	return task.Actor{ID: user.ID, Admin: user.Role == identity.RoleAdmin}, taskID, commentID, true
}

func writeCommentError(w http.ResponseWriter, err error, fallback string) {
	switch {
	case errors.Is(err, task.ErrNotFound):
		writeJSON(w, http.StatusNotFound, errorResponse{Error: "task not found"})
	case errors.Is(err, task.ErrCommentNotFound):
		writeJSON(w, http.StatusNotFound, errorResponse{Error: "comment not found"})
	case errors.Is(err, task.ErrForbidden):
		writeJSON(w, http.StatusForbidden, errorResponse{Error: "you are not allowed to change this comment"})
	case errors.Is(err, task.ErrInvalidComment):
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: reason(err, task.ErrInvalidComment)})
	default:
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: fallback})
	}
}

func (h *Handler) listTaskComments(w http.ResponseWriter, r *http.Request, service CommentService) {
	actor, taskID, _, ok := commentRequestTarget(w, r, false)
	if !ok {
		return
	}
	limit, offset, ok := parseTaskListPagination(r)
	if !ok {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: "invalid pagination parameters"})
		return
	}

	comments, total, err := service.ListTaskComments(r.Context(), actor, taskID, limit, offset)
	if err != nil {
		writeCommentError(w, err, "failed to list comments")
		return
	}
	items := make([]commentResponse, 0, len(comments))
	for _, comment := range comments {
		items = append(items, newCommentResponse(comment))
	}
	writeJSON(w, http.StatusOK, commentListResponse{Items: items, Total: total, Limit: limit, Offset: offset})
}

func (h *Handler) addTaskComment(w http.ResponseWriter, r *http.Request, service CommentService) {
	actor, taskID, _, ok := commentRequestTarget(w, r, false)
	if !ok {
		return
	}
	var request commentRequest
	if !decodeSingleJSON(w, r, &request) {
		return
	}
	comment, err := service.AddTaskComment(r.Context(), actor, taskID, request.Body)
	if err != nil {
		writeCommentError(w, err, "failed to add comment")
		return
	}
	writeJSON(w, http.StatusCreated, newCommentResponse(comment))
}

func (h *Handler) updateTaskComment(w http.ResponseWriter, r *http.Request, service CommentService) {
	actor, taskID, commentID, ok := commentRequestTarget(w, r, true)
	if !ok {
		return
	}
	var request commentRequest
	if !decodeSingleJSON(w, r, &request) {
		return
	}
	comment, err := service.UpdateTaskComment(r.Context(), actor, taskID, commentID, request.Body)
	if err != nil {
		writeCommentError(w, err, "failed to update comment")
		return
	}
	writeJSON(w, http.StatusOK, newCommentResponse(comment))
}

func (h *Handler) deleteTaskComment(w http.ResponseWriter, r *http.Request, service CommentService) {
	actor, taskID, commentID, ok := commentRequestTarget(w, r, true)
	if !ok {
		return
	}
	if err := service.DeleteTaskComment(r.Context(), actor, taskID, commentID); err != nil {
		writeCommentError(w, err, "failed to delete comment")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
