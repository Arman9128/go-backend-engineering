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
	limit     int
	offset    int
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

func (m *mockWorkflowService) ListBoardActivity(_ context.Context, actor task.Actor, boardID int64, limit, offset int) ([]task.BoardActivity, int, error) {
	m.record(actor, boardID)
	m.limit, m.offset = limit, offset
	if m.err != nil {
		return nil, 0, m.err
	}
	actorID := actor.ID
	return []task.BoardActivity{{
		ID: 5, BoardID: boardID, ActorID: &actorID, ActorName: "Owner",
		Action:  task.BoardActivityStatusCreated,
		Details: map[string]any{"status_id": 9, "name": "Review"},
	}}, 12, nil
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
			`{"name":"Review","color":"#aa00ff"}`, testOrigin)
		if recorder.Code != http.StatusCreated || !service.actor.Admin {
			t.Fatalf("status = %d, actor = %+v: %s", recorder.Code, service.actor, recorder.Body.String())
		}
		if *service.draft.Name != "Review" || *service.draft.Color != "#aa00ff" || service.draft.IsInitial != nil {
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
				`{"name":"Review","color":"#aa00ff"}`, testOrigin)
			if recorder.Code != test.want {
				t.Fatalf("status = %d, want %d: %s", recorder.Code, test.want, recorder.Body.String())
			}
		})
	}
}

func TestBoardActivityRoute(t *testing.T) {
	t.Run("lists one page", func(t *testing.T) {
		handler, service := newWorkflowTestHandler(t, identity.RoleUser)
		recorder := serveMemberRequest(handler, http.MethodGet, "/boards/7/activity?limit=5&offset=10", "", "")
		if recorder.Code != http.StatusOK || service.boardID != 7 || service.actor.Admin || service.limit != 5 || service.offset != 10 {
			t.Fatalf("status = %d, board = %d, actor = %+v, page = %d/%d: %s",
				recorder.Code, service.boardID, service.actor, service.limit, service.offset, recorder.Body.String())
		}
		var response struct {
			Items []struct {
				ID        int64          `json:"id"`
				BoardID   int64          `json:"board_id"`
				ActorID   *string        `json:"actor_id"`
				ActorName string         `json:"actor_name"`
				Action    string         `json:"action"`
				Details   map[string]any `json:"details"`
				CreatedAt string         `json:"created_at"`
			} `json:"items"`
			Total  int `json:"total"`
			Limit  int `json:"limit"`
			Offset int `json:"offset"`
		}
		if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
			t.Fatalf("decode response: %v", err)
		}
		if response.Total != 12 || response.Limit != 5 || response.Offset != 10 || len(response.Items) != 1 {
			t.Fatalf("response = %+v", response)
		}
		item := response.Items[0]
		if item.ID != 5 || item.BoardID != 7 || item.ActorID == nil || item.ActorName != "Owner" ||
			item.Action != "status_created" || item.Details["name"] != "Review" || item.CreatedAt == "" {
			t.Errorf("item = %+v", item)
		}
	})

	t.Run("default page as admin", func(t *testing.T) {
		handler, service := newWorkflowTestHandler(t, identity.RoleAdmin)
		recorder := serveMemberRequest(handler, http.MethodGet, "/boards/7/activity", "", "")
		if recorder.Code != http.StatusOK || !service.actor.Admin || service.limit != 20 || service.offset != 0 {
			t.Fatalf("status = %d, actor = %+v, page = %d/%d", recorder.Code, service.actor, service.limit, service.offset)
		}
	})

	t.Run("reads need no origin", func(t *testing.T) {
		handler, _ := newWorkflowTestHandler(t, identity.RoleUser)
		recorder := serveMemberRequest(handler, http.MethodGet, "/boards/7/activity", "", "https://attacker.example")
		if recorder.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", recorder.Code)
		}
	})

	t.Run("empty history is an empty list", func(t *testing.T) {
		service := &emptyActivityService{mockWorkflowService: &mockWorkflowService{mockOwnedTaskService: newMockOwnedTaskService()}}
		identityHandler := newTestIdentityHandler(newMockIdentityService(), false)
		handler := NewHandler(service, &mockHealthChecker{}).ProtectedRoutes(identityHandler)
		recorder := serveMemberRequest(handler, http.MethodGet, "/boards/7/activity", "", "")
		if recorder.Code != http.StatusOK || !json.Valid(recorder.Body.Bytes()) {
			t.Fatalf("status = %d: %s", recorder.Code, recorder.Body.String())
		}
		var response map[string]any
		_ = json.Unmarshal(recorder.Body.Bytes(), &response)
		if items, ok := response["items"].([]any); !ok || len(items) != 0 {
			t.Errorf("items = %v, want []", response["items"])
		}
	})

	for _, test := range []struct {
		name, path string
	}{
		{"bad board ID", "/boards/abc/activity"},
		{"zero limit", "/boards/7/activity?limit=0"},
		{"limit too large", "/boards/7/activity?limit=101"},
		{"negative offset", "/boards/7/activity?offset=-1"},
		{"non-numeric limit", "/boards/7/activity?limit=ten"},
	} {
		t.Run(test.name, func(t *testing.T) {
			handler, service := newWorkflowTestHandler(t, identity.RoleUser)
			recorder := serveMemberRequest(handler, http.MethodGet, test.path, "", "")
			if recorder.Code != http.StatusBadRequest || service.calls != 0 {
				t.Fatalf("status = %d (want 400), calls = %d: %s", recorder.Code, service.calls, recorder.Body.String())
			}
		})
	}

	for _, test := range []struct {
		err  error
		want int
	}{
		{fmt.Errorf("list activity of board 7: %w", task.ErrBoardNotFound), http.StatusNotFound},
		{errors.New("database unavailable"), http.StatusInternalServerError},
	} {
		t.Run(test.err.Error(), func(t *testing.T) {
			handler, service := newWorkflowTestHandler(t, identity.RoleUser)
			service.err = test.err
			recorder := serveMemberRequest(handler, http.MethodGet, "/boards/7/activity", "", "")
			if recorder.Code != test.want {
				t.Fatalf("status = %d, want %d: %s", recorder.Code, test.want, recorder.Body.String())
			}
		})
	}
}

// emptyActivityService returns a nil page, as a storage without entries may.
type emptyActivityService struct {
	*mockWorkflowService
}

func (s *emptyActivityService) ListBoardActivity(context.Context, task.Actor, int64, int, int) ([]task.BoardActivity, int, error) {
	return nil, 0, nil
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
