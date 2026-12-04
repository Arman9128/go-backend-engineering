package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Arman9128/go-backend-engineering/internal/identity"
	"github.com/Arman9128/go-backend-engineering/internal/task"
)

type mockOwnedTaskService struct {
	*mockTaskService
	createdUserID uuid.UUID
	queriedUserID uuid.UUID
	updatedUserID uuid.UUID
	createdName   string
	createdTags   []string
	queriedID     int64
	updatedID     int64
	updatedStatus string
	createdTask   *task.Task
	foundTask     task.Task
	getErr        error
	updateErr     error
}

func newMockOwnedTaskService() *mockOwnedTaskService {
	return &mockOwnedTaskService{
		mockTaskService: &mockTaskService{},
		createdTask: &task.Task{
			ID:     126,
			Name:   "new-task",
			Status: task.StatusPending,
		},
		foundTask: task.Task{
			ID:     125,
			Name:   "existing-task",
			Status: task.StatusPending,
		},
	}
}

func (m *mockOwnedTaskService) SubmitUserTask(
	ctx context.Context,
	userID uuid.UUID,
	name string,
	tags []string,
) (*task.Task, error) {
	m.createdUserID = userID
	m.createdName = name
	m.createdTags = append([]string(nil), tags...)
	return m.createdTask, nil
}

func (m *mockOwnedTaskService) GetUserTask(
	ctx context.Context,
	userID uuid.UUID,
	id int64,
) (task.Task, error) {
	m.queriedUserID = userID
	m.queriedID = id
	return m.foundTask, m.getErr
}

func (m *mockOwnedTaskService) GetAnyTask(ctx context.Context, id int64) (task.Task, error) {
	m.queriedID = id
	return m.foundTask, m.getErr
}

func (m *mockOwnedTaskService) UpdateUserTaskStatus(
	ctx context.Context,
	userID uuid.UUID,
	id int64,
	status string,
) error {
	m.updatedUserID = userID
	m.updatedID = id
	m.updatedStatus = status
	return m.updateErr
}

func (m *mockOwnedTaskService) UpdateAnyTaskStatus(
	ctx context.Context,
	id int64,
	status string,
) error {
	m.updatedID = id
	m.updatedStatus = status
	return m.updateErr
}

func newProtectedTestHandler(
	t *testing.T,
	service *mockOwnedTaskService,
	role string,
) (http.Handler, *mockIdentityService) {
	t.Helper()

	identityService := newMockIdentityService()
	identityService.user.Role = role

	identityHandler := newTestIdentityHandler(identityService, false)
	handler := NewHandler(service, &mockHealthChecker{})

	return handler.ProtectedRoutes(identityHandler), identityService
}

func addSessionCookie(request *http.Request) {
	request.AddCookie(&http.Cookie{
		Name:  sessionCookieName,
		Value: "test-session-token",
	})
}

func TestProtectedCreateTaskUsesAuthenticatedUser(t *testing.T) {
	service := newMockOwnedTaskService()
	handler, identityService := newProtectedTestHandler(t, service, identity.RoleUser)

	request := httptest.NewRequest(
		http.MethodPost,
		"/tasks",
		strings.NewReader(`{"name":"new-task","tags":["backend"]}`),
	)
	request.Header.Set("Origin", "http://localhost:8080")
	addSessionCookie(request)

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusCreated {
		t.Fatalf("expected status 201, got %d: %s", recorder.Code, recorder.Body.String())
	}
	if service.createdUserID != identityService.user.ID {
		t.Errorf("created task user ID = %s, want authenticated user %s", service.createdUserID, identityService.user.ID)
	}
	if service.createdName != "new-task" {
		t.Errorf("created task name = %q, want %q", service.createdName, "new-task")
	}
}

func TestProtectedCreateTaskRejectsUserIDFromRequest(t *testing.T) {
	service := newMockOwnedTaskService()
	handler, _ := newProtectedTestHandler(t, service, identity.RoleUser)

	request := httptest.NewRequest(
		http.MethodPost,
		"/tasks",
		strings.NewReader(`{"name":"new-task","user_id":"00000000-0000-0000-0000-000000000001"}`),
	)
	request.Header.Set("Origin", "http://localhost:8080")
	addSessionCookie(request)

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("expected status 400, got %d: %s", recorder.Code, recorder.Body.String())
	}
	if service.createdUserID != uuid.Nil {
		t.Error("task service must not be called with a user ID from the request")
	}
}

func TestProtectedGetTaskUsesOwnerFilterForUser(t *testing.T) {
	service := newMockOwnedTaskService()
	handler, identityService := newProtectedTestHandler(t, service, identity.RoleUser)

	request := httptest.NewRequest(http.MethodGet, "/tasks/125", nil)
	addSessionCookie(request)

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", recorder.Code, recorder.Body.String())
	}
	if service.queriedUserID != identityService.user.ID {
		t.Errorf("queried user ID = %s, want %s", service.queriedUserID, identityService.user.ID)
	}
	if service.queriedID != 125 {
		t.Errorf("queried task ID = %d, want 125", service.queriedID)
	}
}

func TestProtectedGetTaskHidesTasksOwnedByOthers(t *testing.T) {
	service := newMockOwnedTaskService()
	service.getErr = task.ErrNotFound
	handler, _ := newProtectedTestHandler(t, service, identity.RoleUser)

	request := httptest.NewRequest(http.MethodGet, "/tasks/125", nil)
	addSessionCookie(request)

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusNotFound {
		t.Fatalf("expected status 404, got %d: %s", recorder.Code, recorder.Body.String())
	}
}

func TestProtectedAdminCanGetAnyTask(t *testing.T) {
	service := newMockOwnedTaskService()
	handler, _ := newProtectedTestHandler(t, service, identity.RoleAdmin)

	request := httptest.NewRequest(http.MethodGet, "/tasks/125", nil)
	addSessionCookie(request)

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", recorder.Code, recorder.Body.String())
	}
	if service.queriedUserID != uuid.Nil {
		t.Error("admin task lookup must not use the owner-filtered service method")
	}
}

func TestProtectedUpdateTaskUsesOwnerFilterForUser(t *testing.T) {
	service := newMockOwnedTaskService()
	handler, identityService := newProtectedTestHandler(t, service, identity.RoleUser)

	request := httptest.NewRequest(
		http.MethodPatch,
		"/tasks/125/status",
		strings.NewReader(`{"status":"completed"}`),
	)
	request.Header.Set("Origin", "http://localhost:8080")
	addSessionCookie(request)

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusNoContent {
		t.Fatalf("expected status 204, got %d: %s", recorder.Code, recorder.Body.String())
	}
	if service.updatedUserID != identityService.user.ID {
		t.Errorf("updated user ID = %s, want %s", service.updatedUserID, identityService.user.ID)
	}
	if service.updatedStatus != task.StatusCompleted {
		t.Errorf("updated status = %q, want %q", service.updatedStatus, task.StatusCompleted)
	}
}

func TestProtectedAdminCanUpdateAnyTask(t *testing.T) {
	service := newMockOwnedTaskService()
	handler, _ := newProtectedTestHandler(t, service, identity.RoleAdmin)

	request := httptest.NewRequest(
		http.MethodPatch,
		"/tasks/125/status",
		strings.NewReader(`{"status":"completed"}`),
	)
	request.Header.Set("Origin", "http://localhost:8080")
	addSessionCookie(request)

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusNoContent {
		t.Fatalf("expected status 204, got %d: %s", recorder.Code, recorder.Body.String())
	}
	if service.updatedUserID != uuid.Nil {
		t.Error("admin task update must not use the owner-filtered service method")
	}
}

func TestProtectedTasksRequireAuthentication(t *testing.T) {
	service := newMockOwnedTaskService()
	handler, identityService := newProtectedTestHandler(t, service, identity.RoleUser)

	request := httptest.NewRequest(http.MethodGet, "/tasks/125", nil)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("expected status 401, got %d", recorder.Code)
	}
	if identityService.authenticateCalls != 0 {
		t.Error("identity service must not be called without a session cookie")
	}
}

func TestProtectedMutationRejectsInvalidOrigin(t *testing.T) {
	service := newMockOwnedTaskService()
	handler, identityService := newProtectedTestHandler(t, service, identity.RoleUser)

	request := httptest.NewRequest(
		http.MethodPost,
		"/tasks",
		strings.NewReader(`{"name":"new-task"}`),
	)
	request.Header.Set("Origin", "https://attacker.example")
	addSessionCookie(request)

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusForbidden {
		t.Fatalf("expected status 403, got %d", recorder.Code)
	}
	if identityService.authenticateCalls != 0 {
		t.Error("authentication must not run after origin validation fails")
	}
	if service.createdUserID != uuid.Nil {
		t.Error("task service must not be called for an invalid origin")
	}
}

func TestProtectedHealthIsPublic(t *testing.T) {
	service := newMockOwnedTaskService()
	health := &mockHealthChecker{}
	identityService := newMockIdentityService()
	identityHandler := newTestIdentityHandler(identityService, false)
	handler := NewHandler(service, health).ProtectedRoutes(identityHandler)

	request := httptest.NewRequest(http.MethodGet, "/health", nil)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", recorder.Code, recorder.Body.String())
	}
	if identityService.authenticateCalls != 0 {
		t.Error("public health route must not authenticate requests")
	}
}

func TestProtectedRoutesUnavailableWithoutOwnedTaskService(t *testing.T) {
	identityService := newMockIdentityService()
	identityHandler := newTestIdentityHandler(identityService, false)
	handler := NewHandler(&mockTaskService{}, &mockHealthChecker{}).ProtectedRoutes(identityHandler)

	request := httptest.NewRequest(http.MethodGet, "/health", nil)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected status 503, got %d", recorder.Code)
	}
}

func TestProtectedGetTaskPropagatesUnexpectedServiceError(t *testing.T) {
	service := newMockOwnedTaskService()
	service.getErr = errors.New("database unavailable")
	handler, _ := newProtectedTestHandler(t, service, identity.RoleUser)

	request := httptest.NewRequest(http.MethodGet, "/tasks/125", nil)
	addSessionCookie(request)

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("expected status 500, got %d", recorder.Code)
	}
}

func TestProtectedTasksRejectUnknownRole(t *testing.T) {
	service := newMockOwnedTaskService()
	handler, identityService := newProtectedTestHandler(t, service, "superuser")

	request := httptest.NewRequest(http.MethodGet, "/tasks/125", nil)
	addSessionCookie(request)

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusForbidden {
		t.Fatalf("expected status 403, got %d: %s", recorder.Code, recorder.Body.String())
	}
	if identityService.authenticateCalls != 1 {
		t.Errorf("authenticate calls = %d, want 1", identityService.authenticateCalls)
	}
	if service.queriedID != 0 {
		t.Error("task service must not be called for an unknown role")
	}
}
