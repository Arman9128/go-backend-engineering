package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/Arman9128/go-backend-engineering/internal/identity"
	"github.com/Arman9128/go-backend-engineering/internal/task"
	"github.com/google/uuid"
)

type mockCommentService struct {
	*mockOwnedTaskService
	actor             task.Actor
	taskID, commentID int64
	limit, offset     int
	body              string
	calls             int
	err               error
}

func (m *mockCommentService) record(actor task.Actor, taskID, commentID int64) {
	m.calls++
	m.actor, m.taskID, m.commentID = actor, taskID, commentID
}

func (m *mockCommentService) ListTaskComments(_ context.Context, actor task.Actor, taskID int64, limit, offset int) ([]task.Comment, int, error) {
	m.record(actor, taskID, 0)
	m.limit, m.offset = limit, offset
	author := &task.UserRef{ID: uuid.New(), Name: "Ann", Email: "ann@example.com"}
	return []task.Comment{{ID: 5, TaskID: taskID, Author: author, Body: "<p>hi</p>"}, {ID: 6, TaskID: taskID}}, 12, m.err
}

func (m *mockCommentService) AddTaskComment(_ context.Context, actor task.Actor, taskID int64, body string) (task.Comment, error) {
	m.record(actor, taskID, 0)
	m.body = body
	return task.Comment{ID: 7, TaskID: taskID, Body: body}, m.err
}

func (m *mockCommentService) UpdateTaskComment(_ context.Context, actor task.Actor, taskID, commentID int64, body string) (task.Comment, error) {
	m.record(actor, taskID, commentID)
	m.body = body
	return task.Comment{ID: commentID, TaskID: taskID, Body: body}, m.err
}

func (m *mockCommentService) DeleteTaskComment(_ context.Context, actor task.Actor, taskID, commentID int64) error {
	m.record(actor, taskID, commentID)
	return m.err
}

func newCommentTestHandler(t *testing.T, role string) (http.Handler, *mockCommentService) {
	t.Helper()

	service := &mockCommentService{mockOwnedTaskService: newMockOwnedTaskService()}
	identityService := newMockIdentityService()
	identityService.user.Role = role
	identityHandler := newTestIdentityHandler(identityService, false)
	return NewHandler(service, &mockHealthChecker{}).ProtectedRoutes(identityHandler), service
}

func TestCommentRoutesPassArguments(t *testing.T) {
	t.Run("list", func(t *testing.T) {
		handler, service := newCommentTestHandler(t, identity.RoleUser)
		recorder := serveMemberRequest(handler, http.MethodGet, "/tasks/4/comments?limit=2&offset=10", "", "")
		if recorder.Code != http.StatusOK || service.taskID != 4 || service.limit != 2 || service.offset != 10 || service.actor.Admin {
			t.Fatalf("status = %d, service = %+v: %s", recorder.Code, service, recorder.Body.String())
		}
		var response commentListResponse
		if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if response.Total != 12 || len(response.Items) != 2 || response.Items[0].Author == nil ||
			response.Items[0].Author.Name != "Ann" || response.Items[1].Author != nil {
			t.Errorf("response = %+v", response)
		}
	})

	t.Run("add as admin", func(t *testing.T) {
		handler, service := newCommentTestHandler(t, identity.RoleAdmin)
		recorder := serveMemberRequest(handler, http.MethodPost, "/tasks/4/comments", `{"body":"<p>hello</p>"}`, testOrigin)
		if recorder.Code != http.StatusCreated || !service.actor.Admin || service.body != "<p>hello</p>" {
			t.Fatalf("status = %d, service = %+v: %s", recorder.Code, service, recorder.Body.String())
		}
	})

	t.Run("update", func(t *testing.T) {
		handler, service := newCommentTestHandler(t, identity.RoleUser)
		recorder := serveMemberRequest(handler, http.MethodPatch, "/tasks/4/comments/9", `{"body":"x"}`, testOrigin)
		if recorder.Code != http.StatusOK || service.taskID != 4 || service.commentID != 9 {
			t.Fatalf("status = %d, service = %+v: %s", recorder.Code, service, recorder.Body.String())
		}
	})

	t.Run("delete", func(t *testing.T) {
		handler, service := newCommentTestHandler(t, identity.RoleUser)
		recorder := serveMemberRequest(handler, http.MethodDelete, "/tasks/4/comments/9", "", testOrigin)
		if recorder.Code != http.StatusNoContent || service.commentID != 9 {
			t.Fatalf("status = %d, service = %+v: %s", recorder.Code, service, recorder.Body.String())
		}
	})
}

func TestCommentRoutesRejectInvalidRequests(t *testing.T) {
	tests := []struct {
		name, method, path, body, origin string
		want                             int
	}{
		{"bad task ID", http.MethodGet, "/tasks/x/comments", "", "", http.StatusBadRequest},
		{"bad comment ID", http.MethodDelete, "/tasks/4/comments/0", "", testOrigin, http.StatusBadRequest},
		{"bad limit", http.MethodGet, "/tasks/4/comments?limit=500", "", "", http.StatusBadRequest},
		{"unknown field", http.MethodPost, "/tasks/4/comments", `{"body":"x","author":"y"}`, testOrigin, http.StatusBadRequest},
		{"foreign origin", http.MethodPost, "/tasks/4/comments", `{"body":"x"}`, "https://attacker.example", http.StatusForbidden},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			handler, service := newCommentTestHandler(t, identity.RoleUser)
			recorder := serveMemberRequest(handler, test.method, test.path, test.body, test.origin)
			if recorder.Code != test.want || service.calls != 0 {
				t.Fatalf("status = %d, calls = %d, want %d and no calls: %s", recorder.Code, service.calls, test.want, recorder.Body.String())
			}
		})
	}
}

func TestCommentRoutesMapErrors(t *testing.T) {
	tests := []struct {
		err  error
		want int
	}{
		{fmt.Errorf("x: %w", task.ErrNotFound), http.StatusNotFound},
		{fmt.Errorf("x: %w", task.ErrCommentNotFound), http.StatusNotFound},
		{fmt.Errorf("x: %w", task.ErrForbidden), http.StatusForbidden},
		{fmt.Errorf("add: %w", fmt.Errorf("comment cannot be empty: %w", task.ErrInvalidComment)), http.StatusBadRequest},
		{fmt.Errorf("boom"), http.StatusInternalServerError},
	}
	for _, test := range tests {
		t.Run(test.err.Error(), func(t *testing.T) {
			handler, service := newCommentTestHandler(t, identity.RoleUser)
			service.err = test.err
			recorder := serveMemberRequest(handler, http.MethodPost, "/tasks/4/comments", `{"body":"x"}`, testOrigin)
			if recorder.Code != test.want {
				t.Fatalf("status = %d, want %d: %s", recorder.Code, test.want, recorder.Body.String())
			}
		})
	}
}
