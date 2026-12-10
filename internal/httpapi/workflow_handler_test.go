package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/Arman9128/go-backend-engineering/internal/identity"
	"github.com/Arman9128/go-backend-engineering/internal/task"
)

type mockWorkflowService struct {
	*mockOwnedTaskService
	actor     task.Actor
	boardID   int64
	statusID  int64
	draft     task.StatusDraft
	statusIDs []int64
	deletion  task.StatusDeletion
	calls     int
	err       error
}

func (m *mockWorkflowService) record(actor task.Actor, boardID int64) {
	m.calls++
	m.actor, m.boardID = actor, boardID
}

func (m *mockWorkflowService) ListBoardStatuses(_ context.Context, actor task.Actor, boardID int64) ([]task.BoardStatus, error) {
	m.record(actor, boardID)
	return []task.BoardStatus{{ID: 1, BoardID: boardID, Name: "To Do", IsInitial: true}}, m.err
}

func (m *mockWorkflowService) CreateBoardStatus(_ context.Context, actor task.Actor, boardID int64, draft task.StatusDraft) (task.BoardStatus, error) {
	m.record(actor, boardID)
	m.draft = draft
	return task.BoardStatus{ID: 9, BoardID: boardID, Name: *draft.Name}, m.err
}

func (m *mockWorkflowService) UpdateBoardStatus(_ context.Context, actor task.Actor, boardID, statusID int64, draft task.StatusDraft) (task.BoardStatus, error) {
	m.record(actor, boardID)
	m.statusID, m.draft = statusID, draft
	return task.BoardStatus{ID: statusID, BoardID: boardID}, m.err
}

func (m *mockWorkflowService) ReorderBoardStatuses(_ context.Context, actor task.Actor, boardID int64, statusIDs []int64) ([]task.BoardStatus, error) {
	m.record(actor, boardID)
	m.statusIDs = statusIDs
	return nil, m.err
}

func (m *mockWorkflowService) DeleteBoardStatus(_ context.Context, actor task.Actor, deletion task.StatusDeletion) error {
	m.record(actor, deletion.BoardID)
	m.deletion = deletion
	return m.err
}

func newWorkflowTestHandler(t *testing.T, role string) (http.Handler, *mockWorkflowService) {
	t.Helper()

	service := &mockWorkflowService{mockOwnedTaskService: newMockOwnedTaskService()}
	identityService := newMockIdentityService()
	identityService.user.Role = role
	identityHandler := newTestIdentityHandler(identityService, false)
	return NewHandler(service, &mockHealthChecker{}).ProtectedRoutes(identityHandler), service
}

const testOrigin = "http://localhost:8080"

func TestWorkflowRoutesPassArguments(t *testing.T) {
	t.Run("list", func(t *testing.T) {
		handler, service := newWorkflowTestHandler(t, identity.RoleUser)
		recorder := serveMemberRequest(handler, http.MethodGet, "/boards/7/statuses", "", "")
		if recorder.Code != http.StatusOK || service.boardID != 7 || service.actor.Admin {
			t.Fatalf("status = %d, board = %d, actor = %+v: %s", recorder.Code, service.boardID, service.actor, recorder.Body.String())
		}
		var response boardStatusListResponse
		if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil || len(response.Items) != 1 || !response.Items[0].IsInitial {
			t.Errorf("response = %+v, %v", response, err)
		}
	})

	t.Run("create as admin", func(t *testing.T) {
		handler, service := newWorkflowTestHandler(t, identity.RoleAdmin)
		recorder := serveMemberRequest(handler, http.MethodPost, "/boards/7/statuses",
			`{"name":"Review","color":"#aa00ff","category":"in_progress"}`, testOrigin)
		if recorder.Code != http.StatusCreated || !service.actor.Admin {
			t.Fatalf("status = %d, actor = %+v: %s", recorder.Code, service.actor, recorder.Body.String())
		}
		if *service.draft.Name != "Review" || *service.draft.Category != "in_progress" || service.draft.IsInitial != nil {
			t.Errorf("draft = %+v", service.draft)
		}
	})

	t.Run("partial update", func(t *testing.T) {
		handler, service := newWorkflowTestHandler(t, identity.RoleUser)
		recorder := serveMemberRequest(handler, http.MethodPatch, "/boards/7/statuses/3", `{"is_initial":true}`, testOrigin)
		if recorder.Code != http.StatusOK || service.statusID != 3 {
			t.Fatalf("status = %d, status ID = %d: %s", recorder.Code, service.statusID, recorder.Body.String())
		}
		if service.draft.Name != nil || service.draft.IsInitial == nil || !*service.draft.IsInitial {
			t.Errorf("draft = %+v, want only is_initial", service.draft)
		}
	})

	t.Run("reorder", func(t *testing.T) {
		handler, service := newWorkflowTestHandler(t, identity.RoleUser)
		recorder := serveMemberRequest(handler, http.MethodPut, "/boards/7/statuses/order", `{"status_ids":[3,1,2]}`, testOrigin)
		if recorder.Code != http.StatusOK || len(service.statusIDs) != 3 || service.statusIDs[0] != 3 {
			t.Fatalf("status = %d, ids = %v: %s", recorder.Code, service.statusIDs, recorder.Body.String())
		}
	})

	t.Run("delete with target", func(t *testing.T) {
		handler, service := newWorkflowTestHandler(t, identity.RoleUser)
		recorder := serveMemberRequest(handler, http.MethodDelete, "/boards/7/statuses/3?target_status_id=1", "", testOrigin)
		want := task.StatusDeletion{BoardID: 7, StatusID: 3, TargetStatusID: 1}
		if recorder.Code != http.StatusNoContent || service.deletion != want {
			t.Fatalf("status = %d, deletion = %+v: %s", recorder.Code, service.deletion, recorder.Body.String())
		}
	})
}

func TestWorkflowRoutesRejectInvalidRequests(t *testing.T) {
	tests := []struct {
		name, method, path, body, origin string
		want                             int
	}{
		{"bad status ID", http.MethodPatch, "/boards/7/statuses/abc", `{"name":"x"}`, testOrigin, http.StatusBadRequest},
		{"bad target", http.MethodDelete, "/boards/7/statuses/3?target_status_id=-1", "", testOrigin, http.StatusBadRequest},
		{"unknown field", http.MethodPost, "/boards/7/statuses", `{"name":"x","position":1}`, testOrigin, http.StatusBadRequest},
		{"foreign origin", http.MethodPost, "/boards/7/statuses", `{"name":"x"}`, "https://attacker.example", http.StatusForbidden},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			handler, service := newWorkflowTestHandler(t, identity.RoleUser)
			recorder := serveMemberRequest(handler, test.method, test.path, test.body, test.origin)
			if recorder.Code != test.want || service.calls != 0 {
				t.Fatalf("status = %d (want %d), calls = %d: %s", recorder.Code, test.want, service.calls, recorder.Body.String())
			}
		})
	}
}

func TestWorkflowRoutesMapServiceErrors(t *testing.T) {
	tests := []struct {
		err  error
		want int
	}{
		{task.ErrBoardNotFound, http.StatusNotFound},
		{task.ErrForbidden, http.StatusForbidden},
		{task.ErrStatusNotFound, http.StatusNotFound},
		{task.ErrStatusExists, http.StatusConflict},
		{fmt.Errorf("create: name must contain 1 to 50 characters: %w", task.ErrInvalidStatus), http.StatusBadRequest},
		{fmt.Errorf("delete: status 3 has 2 tasks; choose where to move them: %w", task.ErrWorkflowConflict), http.StatusConflict},
		{errors.New("database unavailable"), http.StatusInternalServerError},
	}
	for _, test := range tests {
		t.Run(test.err.Error(), func(t *testing.T) {
			handler, service := newWorkflowTestHandler(t, identity.RoleUser)
			service.err = test.err
			recorder := serveMemberRequest(handler, http.MethodPost, "/boards/7/statuses",
				`{"name":"Review","color":"#aa00ff","category":"done"}`, testOrigin)
			if recorder.Code != test.want {
				t.Fatalf("status = %d, want %d: %s", recorder.Code, test.want, recorder.Body.String())
			}
		})
	}
}

func TestWorkflowErrorReasonIsTheValidationMessage(t *testing.T) {
	err := fmt.Errorf("create status on board 7: %w",
		fmt.Errorf("create board status: %w",
			fmt.Errorf("name must contain 1 to 50 characters: %w", task.ErrInvalidStatus)))
	if got := reason(err, task.ErrInvalidStatus); got != "name must contain 1 to 50 characters" {
		t.Errorf("reason = %q", got)
	}
	if got := reason(task.ErrWorkflowConflict, task.ErrWorkflowConflict); got != task.ErrWorkflowConflict.Error() {
		t.Errorf("reason of a bare sentinel = %q", got)
	}
}
