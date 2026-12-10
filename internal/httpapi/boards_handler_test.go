package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/Arman9128/go-backend-engineering/internal/identity"
	"github.com/Arman9128/go-backend-engineering/internal/task"
)

// The task service serves the optional route groups.
var (
	_ BoardManagementService = (*task.Service)(nil)
	_ CommentService         = (*task.Service)(nil)
	_ LabelService           = (*task.Service)(nil)
	_ WorkflowService        = (*task.Service)(nil)
)

type mockBoardService struct {
	*mockOwnedTaskService
	actor         task.Actor
	boardID       int64
	name          string
	limit, offset int
	calls         int
	err           error
}

func (m *mockBoardService) ListBoardsPage(_ context.Context, actor task.Actor, limit, offset int) ([]task.Board, int, error) {
	m.calls++
	m.actor, m.limit, m.offset = actor, limit, offset
	return []task.Board{{ID: 3, Name: "Ops", Role: task.BoardRoleOwner}}, 25, m.err
}

func (m *mockBoardService) RenameBoard(_ context.Context, actor task.Actor, boardID int64, name string) (task.Board, error) {
	m.calls++
	m.actor, m.boardID, m.name = actor, boardID, name
	return task.Board{ID: boardID, Name: name, Role: task.BoardRoleOwner}, m.err
}

func (m *mockBoardService) DeleteBoard(_ context.Context, actor task.Actor, boardID int64) error {
	m.calls++
	m.actor, m.boardID = actor, boardID
	return m.err
}

func newBoardTestHandler(t *testing.T, role string) (http.Handler, *mockBoardService) {
	t.Helper()

	service := &mockBoardService{mockOwnedTaskService: newMockOwnedTaskService()}
	identityService := newMockIdentityService()
	identityService.user.Role = role
	identityHandler := newTestIdentityHandler(identityService, false)
	return NewHandler(service, &mockHealthChecker{}).ProtectedRoutes(identityHandler), service
}

func TestBoardRoutesPassArguments(t *testing.T) {
	t.Run("paged list", func(t *testing.T) {
		handler, service := newBoardTestHandler(t, identity.RoleUser)
		recorder := serveMemberRequest(handler, http.MethodGet, "/boards?limit=12&offset=24", "", "")
		if recorder.Code != http.StatusOK || service.limit != 12 || service.offset != 24 || service.actor.Admin {
			t.Fatalf("status = %d, service = %+v: %s", recorder.Code, service, recorder.Body.String())
		}
		var response boardPageResponse
		if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil ||
			response.Total != 25 || response.Limit != 12 || len(response.Items) != 1 {
			t.Errorf("response = %+v, %v", response, err)
		}
	})

	t.Run("full list without pagination", func(t *testing.T) {
		handler, service := newBoardTestHandler(t, identity.RoleUser)
		recorder := serveMemberRequest(handler, http.MethodGet, "/boards", "", "")
		if recorder.Code != http.StatusOK || service.calls != 0 {
			t.Fatalf("status = %d, paged calls = %d: %s", recorder.Code, service.calls, recorder.Body.String())
		}
	})

	t.Run("rename as admin", func(t *testing.T) {
		handler, service := newBoardTestHandler(t, identity.RoleAdmin)
		recorder := serveMemberRequest(handler, http.MethodPatch, "/boards/5", `{"name":"Platform"}`, testOrigin)
		if recorder.Code != http.StatusOK || service.boardID != 5 || service.name != "Platform" || !service.actor.Admin {
			t.Fatalf("status = %d, service = %+v: %s", recorder.Code, service, recorder.Body.String())
		}
	})

	t.Run("delete", func(t *testing.T) {
		handler, service := newBoardTestHandler(t, identity.RoleUser)
		recorder := serveMemberRequest(handler, http.MethodDelete, "/boards/5", "", testOrigin)
		if recorder.Code != http.StatusNoContent || service.boardID != 5 {
			t.Fatalf("status = %d, service = %+v: %s", recorder.Code, service, recorder.Body.String())
		}
	})
}

func TestBoardRoutesRejectInvalidRequests(t *testing.T) {
	tests := []struct {
		name, method, path, body, origin string
		want                             int
	}{
		{"bad limit", http.MethodGet, "/boards?limit=0", "", "", http.StatusBadRequest},
		{"bad board ID", http.MethodDelete, "/boards/abc", "", testOrigin, http.StatusBadRequest},
		{"unknown field", http.MethodPatch, "/boards/5", `{"name":"x","is_default":true}`, testOrigin, http.StatusBadRequest},
		{"foreign origin", http.MethodDelete, "/boards/5", "", "https://attacker.example", http.StatusForbidden},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			handler, service := newBoardTestHandler(t, identity.RoleUser)
			recorder := serveMemberRequest(handler, test.method, test.path, test.body, test.origin)
			if recorder.Code != test.want || service.calls != 0 {
				t.Fatalf("status = %d, calls = %d, want %d and no calls: %s", recorder.Code, service.calls, test.want, recorder.Body.String())
			}
		})
	}
}

func TestBoardRoutesMapErrors(t *testing.T) {
	tests := []struct {
		err  error
		want int
	}{
		{fmt.Errorf("x: %w", task.ErrBoardNotFound), http.StatusNotFound},
		{fmt.Errorf("x: %w", task.ErrForbidden), http.StatusForbidden},
		{fmt.Errorf("x: %w", task.ErrDefaultBoard), http.StatusConflict},
		{fmt.Errorf("name too long: %w", task.ErrInvalidBoard), http.StatusBadRequest},
		{fmt.Errorf("boom"), http.StatusInternalServerError},
	}
	for _, test := range tests {
		t.Run(test.err.Error(), func(t *testing.T) {
			handler, service := newBoardTestHandler(t, identity.RoleUser)
			service.err = test.err
			recorder := serveMemberRequest(handler, http.MethodPatch, "/boards/5", `{"name":"x"}`, testOrigin)
			if recorder.Code != test.want {
				t.Fatalf("status = %d, want %d: %s", recorder.Code, test.want, recorder.Body.String())
			}
		})
	}
}
