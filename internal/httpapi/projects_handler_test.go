package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Arman9128/go-backend-engineering/internal/identity"
	"github.com/Arman9128/go-backend-engineering/internal/task"
)

var _ ProjectService = (*task.Service)(nil)

type mockProjectService struct {
	*mockOwnedTaskService
	actor     task.Actor
	projectID int64
	boardID   int64
	target    *int64
	draft     task.ProjectDraft
	calls     int
	err       error
}

func (m *mockProjectService) ListProjects(_ context.Context, actor task.Actor) ([]task.Project, error) {
	m.calls++
	m.actor = actor
	return []task.Project{{ID: 1, OwnerID: actor.ID, Name: "Mine"}, {ID: 2, OwnerID: uuid.New(), Name: "Shared"}}, m.err
}

func (m *mockProjectService) GetProject(_ context.Context, actor task.Actor, projectID int64) (task.Project, []task.Board, error) {
	m.calls++
	m.actor, m.projectID = actor, projectID
	return task.Project{ID: projectID}, []task.Board{{ID: 3, Name: "API", Project: &task.ProjectRef{ID: projectID, Name: "P"}}}, m.err
}

func (m *mockProjectService) CreateProject(_ context.Context, actor task.Actor, draft task.ProjectDraft) (task.Project, error) {
	m.calls++
	m.actor, m.draft = actor, draft
	return task.Project{ID: 5, OwnerID: actor.ID}, m.err
}

func (m *mockProjectService) UpdateProject(_ context.Context, actor task.Actor, projectID int64, draft task.ProjectDraft) (task.Project, error) {
	m.calls++
	m.actor, m.projectID, m.draft = actor, projectID, draft
	return task.Project{ID: projectID}, m.err
}

func (m *mockProjectService) DeleteProject(_ context.Context, actor task.Actor, projectID int64) error {
	m.calls++
	m.actor, m.projectID = actor, projectID
	return m.err
}

func (m *mockProjectService) SetBoardProject(_ context.Context, actor task.Actor, boardID int64, projectID *int64) (task.Board, error) {
	m.calls++
	m.actor, m.boardID, m.target = actor, boardID, projectID
	return task.Board{ID: boardID}, m.err
}

func (m *mockProjectService) ProjectAnalytics(_ context.Context, actor task.Actor, projectID int64) (task.ProjectAnalytics, error) {
	m.calls++
	m.actor, m.projectID = actor, projectID
	return task.ProjectAnalytics{
		TaskCount: 5, DoneCount: 2,
		ByPriority:    map[string]int{task.PriorityHigh: 3},
		CreatedByWeek: []task.WeekCount{{WeekStart: time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC), Count: 5}},
	}, m.err
}

func newProjectTestHandler(t *testing.T, role string) (http.Handler, *mockProjectService) {
	t.Helper()

	service := &mockProjectService{mockOwnedTaskService: newMockOwnedTaskService()}
	identityService := newMockIdentityService()
	identityService.user.Role = role
	identityHandler := newTestIdentityHandler(identityService, false)
	return NewHandler(service, &mockHealthChecker{}).ProtectedRoutes(identityHandler), service
}

func TestProjectRoutesPassArguments(t *testing.T) {
	t.Run("list marks manageable projects", func(t *testing.T) {
		handler, _ := newProjectTestHandler(t, identity.RoleUser)
		recorder := serveMemberRequest(handler, http.MethodGet, "/projects", "", "")
		var response projectListResponse
		if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil || recorder.Code != http.StatusOK ||
			len(response.Items) != 2 || !response.Items[0].CanManage || response.Items[1].CanManage {
			t.Fatalf("status = %d, response = %+v, %v", recorder.Code, response, err)
		}
	})

	t.Run("get with boards", func(t *testing.T) {
		handler, service := newProjectTestHandler(t, identity.RoleUser)
		recorder := serveMemberRequest(handler, http.MethodGet, "/projects/4", "", "")
		var response projectDetailsResponse
		if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil || service.projectID != 4 ||
			len(response.Boards) != 1 || response.Boards[0].Project == nil {
			t.Fatalf("status = %d, response = %+v, %v", recorder.Code, response, err)
		}
	})

	t.Run("create", func(t *testing.T) {
		handler, service := newProjectTestHandler(t, identity.RoleUser)
		recorder := serveMemberRequest(handler, http.MethodPost, "/projects", `{"name":"P","description":"d"}`, testOrigin)
		if recorder.Code != http.StatusCreated || *service.draft.Name != "P" || *service.draft.Description != "d" {
			t.Fatalf("status = %d, draft = %+v: %s", recorder.Code, service.draft, recorder.Body.String())
		}
	})

	t.Run("analytics lists every priority", func(t *testing.T) {
		handler, _ := newProjectTestHandler(t, identity.RoleUser)
		recorder := serveMemberRequest(handler, http.MethodGet, "/projects/4/analytics", "", "")
		var response projectAnalyticsResponse
		if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil || recorder.Code != http.StatusOK {
			t.Fatalf("status = %d: %v", recorder.Code, err)
		}
		if response.OpenCount != 3 || len(response.OpenByPriority) != 5 || response.OpenByPriority["high"] != 3 ||
			len(response.CreatedByWeek) != 1 || response.CreatedByWeek[0].WeekStart != "2026-12-07" {
			t.Errorf("response = %+v", response)
		}
	})

	for body, want := range map[string]*int64{`{"project_id":9}`: ptrInt64(9), `{"project_id":null}`: nil} {
		t.Run("move board "+body, func(t *testing.T) {
			handler, service := newProjectTestHandler(t, identity.RoleUser)
			recorder := serveMemberRequest(handler, http.MethodPut, "/boards/3/project", body, testOrigin)
			if recorder.Code != http.StatusOK || service.boardID != 3 || fmt.Sprint(deref(service.target)) != fmt.Sprint(deref(want)) {
				t.Fatalf("status = %d, target = %v: %s", recorder.Code, service.target, recorder.Body.String())
			}
		})
	}
}

func ptrInt64(value int64) *int64 { return &value }

func deref(value *int64) any {
	if value == nil {
		return nil
	}
	return *value
}

func TestProjectRoutesRejectInvalidRequests(t *testing.T) {
	tests := []struct {
		name, method, path, body, origin string
		want                             int
	}{
		{"bad project ID", http.MethodGet, "/projects/x", "", "", http.StatusBadRequest},
		{"missing project_id", http.MethodPut, "/boards/3/project", `{}`, testOrigin, http.StatusBadRequest},
		{"extra field", http.MethodPut, "/boards/3/project", `{"project_id":1,"x":2}`, testOrigin, http.StatusBadRequest},
		{"bad project_id", http.MethodPut, "/boards/3/project", `{"project_id":"one"}`, testOrigin, http.StatusBadRequest},
		{"foreign origin", http.MethodDelete, "/projects/4", "", "https://attacker.example", http.StatusForbidden},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			handler, service := newProjectTestHandler(t, identity.RoleUser)
			recorder := serveMemberRequest(handler, test.method, test.path, test.body, test.origin)
			if recorder.Code != test.want || service.calls != 0 {
				t.Fatalf("status = %d, calls = %d, want %d and no calls: %s", recorder.Code, service.calls, test.want, recorder.Body.String())
			}
		})
	}
}

func TestProjectRoutesMapErrors(t *testing.T) {
	tests := []struct {
		err  error
		want int
	}{
		{fmt.Errorf("x: %w", task.ErrProjectNotFound), http.StatusNotFound},
		{fmt.Errorf("x: %w", task.ErrBoardNotFound), http.StatusNotFound},
		{fmt.Errorf("x: %w", task.ErrForbidden), http.StatusForbidden},
		{fmt.Errorf("x: %w", task.ErrProjectExists), http.StatusConflict},
		{fmt.Errorf("wrong owner: %w", task.ErrInvalidProject), http.StatusBadRequest},
		{fmt.Errorf("boom"), http.StatusInternalServerError},
	}
	for _, test := range tests {
		t.Run(test.err.Error(), func(t *testing.T) {
			handler, service := newProjectTestHandler(t, identity.RoleUser)
			service.err = test.err
			recorder := serveMemberRequest(handler, http.MethodPut, "/boards/3/project", `{"project_id":1}`, testOrigin)
			if recorder.Code != test.want {
				t.Fatalf("status = %d, want %d: %s", recorder.Code, test.want, recorder.Body.String())
			}
		})
	}
}
