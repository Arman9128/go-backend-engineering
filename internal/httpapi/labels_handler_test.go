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

type mockLabelService struct {
	*mockOwnedTaskService
	actor            task.Actor
	boardID, labelID int64
	draft            task.LabelDraft
	calls            int
	err              error
}

func (m *mockLabelService) ListBoardLabels(_ context.Context, actor task.Actor, boardID int64) ([]task.Label, error) {
	m.calls++
	m.actor, m.boardID = actor, boardID
	return []task.Label{{ID: 1, BoardID: boardID, Name: "Bug", Color: "#d14343", TaskCount: 3}}, m.err
}

func (m *mockLabelService) CreateBoardLabel(_ context.Context, actor task.Actor, boardID int64, draft task.LabelDraft) (task.Label, error) {
	m.calls++
	m.actor, m.boardID, m.draft = actor, boardID, draft
	return task.Label{ID: 2, BoardID: boardID}, m.err
}

func (m *mockLabelService) UpdateBoardLabel(_ context.Context, actor task.Actor, boardID, labelID int64, draft task.LabelDraft) (task.Label, error) {
	m.calls++
	m.actor, m.boardID, m.labelID, m.draft = actor, boardID, labelID, draft
	return task.Label{ID: labelID, BoardID: boardID}, m.err
}

func (m *mockLabelService) DeleteBoardLabel(_ context.Context, actor task.Actor, boardID, labelID int64) error {
	m.calls++
	m.actor, m.boardID, m.labelID = actor, boardID, labelID
	return m.err
}

func newLabelTestHandler(t *testing.T, role string) (http.Handler, *mockLabelService) {
	t.Helper()

	service := &mockLabelService{mockOwnedTaskService: newMockOwnedTaskService()}
	identityService := newMockIdentityService()
	identityService.user.Role = role
	identityHandler := newTestIdentityHandler(identityService, false)
	return NewHandler(service, &mockHealthChecker{}).ProtectedRoutes(identityHandler), service
}

func TestLabelRoutesPassArguments(t *testing.T) {
	t.Run("list", func(t *testing.T) {
		handler, service := newLabelTestHandler(t, identity.RoleUser)
		recorder := serveMemberRequest(handler, http.MethodGet, "/boards/7/labels", "", "")
		if recorder.Code != http.StatusOK || service.boardID != 7 {
			t.Fatalf("status = %d, board = %d: %s", recorder.Code, service.boardID, recorder.Body.String())
		}
		var response boardLabelListResponse
		if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil || len(response.Items) != 1 || response.Items[0].TaskCount != 3 {
			t.Errorf("response = %+v, %v", response, err)
		}
	})

	t.Run("create as admin", func(t *testing.T) {
		handler, service := newLabelTestHandler(t, identity.RoleAdmin)
		recorder := serveMemberRequest(handler, http.MethodPost, "/boards/7/labels", `{"name":"Bug","color":"#d14343"}`, testOrigin)
		if recorder.Code != http.StatusCreated || !service.actor.Admin || *service.draft.Name != "Bug" {
			t.Fatalf("status = %d, service = %+v: %s", recorder.Code, service, recorder.Body.String())
		}
	})

	t.Run("partial update", func(t *testing.T) {
		handler, service := newLabelTestHandler(t, identity.RoleUser)
		recorder := serveMemberRequest(handler, http.MethodPatch, "/boards/7/labels/3", `{"color":"#000000"}`, testOrigin)
		if recorder.Code != http.StatusOK || service.labelID != 3 || service.draft.Name != nil {
			t.Fatalf("status = %d, service = %+v: %s", recorder.Code, service, recorder.Body.String())
		}
	})

	t.Run("delete", func(t *testing.T) {
		handler, service := newLabelTestHandler(t, identity.RoleUser)
		recorder := serveMemberRequest(handler, http.MethodDelete, "/boards/7/labels/3", "", testOrigin)
		if recorder.Code != http.StatusNoContent || service.labelID != 3 {
			t.Fatalf("status = %d, service = %+v: %s", recorder.Code, service, recorder.Body.String())
		}
	})
}

func TestLabelRoutesRejectInvalidRequests(t *testing.T) {
	tests := []struct {
		name, method, path, body, origin string
		want                             int
	}{
		{"bad label ID", http.MethodPatch, "/boards/7/labels/x", `{"name":"x"}`, testOrigin, http.StatusBadRequest},
		{"unknown field", http.MethodPost, "/boards/7/labels", `{"name":"x","color":"#000000","position":1}`, testOrigin, http.StatusBadRequest},
		{"foreign origin", http.MethodDelete, "/boards/7/labels/3", "", "https://attacker.example", http.StatusForbidden},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			handler, service := newLabelTestHandler(t, identity.RoleUser)
			recorder := serveMemberRequest(handler, test.method, test.path, test.body, test.origin)
			if recorder.Code != test.want || service.calls != 0 {
				t.Fatalf("status = %d, calls = %d, want %d and no calls: %s", recorder.Code, service.calls, test.want, recorder.Body.String())
			}
		})
	}
}

func TestLabelRoutesMapErrors(t *testing.T) {
	tests := []struct {
		err  error
		want int
	}{
		{fmt.Errorf("x: %w", task.ErrBoardNotFound), http.StatusNotFound},
		{fmt.Errorf("x: %w", task.ErrLabelNotFound), http.StatusNotFound},
		{fmt.Errorf("x: %w", task.ErrForbidden), http.StatusForbidden},
		{fmt.Errorf("x: %w", task.ErrLabelExists), http.StatusConflict},
		{fmt.Errorf("bad color: %w", task.ErrInvalidLabel), http.StatusBadRequest},
		{fmt.Errorf("boom"), http.StatusInternalServerError},
	}
	for _, test := range tests {
		t.Run(test.err.Error(), func(t *testing.T) {
			handler, service := newLabelTestHandler(t, identity.RoleUser)
			service.err = test.err
			recorder := serveMemberRequest(handler, http.MethodPost, "/boards/7/labels", `{"name":"x","color":"#000000"}`, testOrigin)
			if recorder.Code != test.want {
				t.Fatalf("status = %d, want %d: %s", recorder.Code, test.want, recorder.Body.String())
			}
		})
	}
}
