package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Arman9128/go-backend-engineering/internal/identity"
	"github.com/Arman9128/go-backend-engineering/internal/task"
)

type mockOwnedTaskService struct {
	createdUserID            uuid.UUID
	queriedUserID            uuid.UUID
	updatedUserID            uuid.UUID
	createdName              string
	createdDescription       string
	createdBoardID           *int64
	createdByAdmin           bool
	createdLabelIDs          []int64
	createdDraft             task.NewTask
	updatedEdit              task.TaskEdit
	queriedID                int64
	updatedID                int64
	mutationName             string
	mutationDescription      string
	mutationUpdateUserCalls  int
	mutationUpdateAdminCalls int
	mutationDeleteUserCalls  int
	mutationDeleteAdminCalls int
	createdTask              *task.Task
	createErr                error
	foundTask                task.Task
	getErr                   error
	updateErr                error
	listUserCalls            int
	listAdminCalls           int
	listUserID               uuid.UUID
	listLimit                int
	listOffset               int
	listItems                []task.Task
	listTotal                int
	listErr                  error
	activityUserCalls        int
	activityAdminCalls       int
	activityUserID           uuid.UUID
	activityTaskID           int64
	activityLimit            int
	activityOffset           int
	activityItems            []task.Activity
	activityTotal            int
	activityErr              error
	createdBoardUserID       uuid.UUID
	createdBoardName         string
	createdBoard             task.Board
	boardErr                 error
	boardItems               []task.Board
	boardUserCalls           int
	boardAdminCalls          int
	boardUserID              uuid.UUID
	boardTaskUserCalls       int
	boardTaskAdminCalls      int
	boardTaskUserID          uuid.UUID
	boardTaskID              int64
	boardTaskLimit           int
	boardTaskOffset          int
}

func newMockOwnedTaskService() *mockOwnedTaskService {
	return &mockOwnedTaskService{
		createdTask: &task.Task{
			ID:     126,
			Name:   "new-task",
			Status: task.StatusRef{ID: 1, Name: "To Do", Color: "#8490a3"},
		},
		foundTask: task.Task{
			ID:     125,
			Name:   "existing-task",
			Status: task.StatusRef{ID: 1, Name: "To Do", Color: "#8490a3"},
		},
	}
}

func (m *mockOwnedTaskService) CreateUserTask(
	ctx context.Context,
	userID uuid.UUID,
	draft task.NewTask,
) (*task.Task, error) {
	m.createdUserID = userID
	if draft.BoardID != nil {
		boardIDCopy := *draft.BoardID
		m.createdBoardID = &boardIDCopy
	} else {
		m.createdBoardID = nil
	}
	m.createdDraft = draft
	m.createdName = draft.Name
	m.createdDescription = draft.Description
	m.createdLabelIDs = append([]int64(nil), draft.LabelIDs...)
	return m.createdTask, m.createErr
}

func (m *mockOwnedTaskService) CreateAnyTask(
	ctx context.Context,
	adminID uuid.UUID,
	draft task.NewTask,
) (*task.Task, error) {
	m.createdByAdmin = true
	return m.CreateUserTask(ctx, adminID, draft)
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

func (m *mockOwnedTaskService) ListUserTasks(
	ctx context.Context,
	userID uuid.UUID,
	limit, offset int,
) ([]task.Task, int, error) {
	m.listUserCalls++
	m.listUserID = userID
	m.listLimit = limit
	m.listOffset = offset
	return m.listItems, m.listTotal, m.listErr
}

func (m *mockOwnedTaskService) ListAnyTasks(
	ctx context.Context,
	limit, offset int,
) ([]task.Task, int, error) {
	m.listAdminCalls++
	m.listLimit = limit
	m.listOffset = offset
	return m.listItems, m.listTotal, m.listErr
}

func (m *mockOwnedTaskService) UpdateUserTask(
	ctx context.Context,
	userID uuid.UUID,
	id int64,
	edit task.TaskEdit,
) error {
	m.mutationUpdateUserCalls++
	m.updatedUserID = userID
	m.updatedID = id
	m.updatedEdit = edit
	m.mutationName = edit.Name
	m.mutationDescription = edit.Description
	return m.updateErr
}

func (m *mockOwnedTaskService) UpdateAnyTask(
	ctx context.Context,
	id int64,
	edit task.TaskEdit,
) error {
	m.mutationUpdateAdminCalls++
	m.updatedID = id
	m.updatedEdit = edit
	m.mutationName = edit.Name
	m.mutationDescription = edit.Description
	return m.updateErr
}

func (m *mockOwnedTaskService) DeleteUserTask(
	ctx context.Context,
	userID uuid.UUID,
	id int64,
) error {
	m.mutationDeleteUserCalls++
	m.updatedUserID = userID
	m.updatedID = id
	return m.updateErr
}

func (m *mockOwnedTaskService) DeleteAnyTask(
	ctx context.Context,
	id int64,
) error {
	m.mutationDeleteAdminCalls++
	m.updatedID = id
	return m.updateErr
}

func (m *mockOwnedTaskService) CreateUserBoard(
	ctx context.Context,
	userID uuid.UUID,
	name string,
) (task.Board, error) {
	m.createdBoardUserID = userID
	m.createdBoardName = name
	return m.createdBoard, m.boardErr
}

func (m *mockOwnedTaskService) ListUserBoards(
	ctx context.Context,
	userID uuid.UUID,
) ([]task.Board, error) {
	m.boardUserCalls++
	m.boardUserID = userID
	return m.boardItems, m.boardErr
}

func (m *mockOwnedTaskService) ListAnyBoards(ctx context.Context) ([]task.Board, error) {
	m.boardAdminCalls++
	return m.boardItems, m.boardErr
}

func (m *mockOwnedTaskService) ListUserBoardTasks(
	ctx context.Context,
	userID uuid.UUID,
	boardID int64,
	limit, offset int,
) ([]task.Task, int, error) {
	m.boardTaskUserCalls++
	m.boardTaskUserID = userID
	m.boardTaskID = boardID
	m.boardTaskLimit = limit
	m.boardTaskOffset = offset
	return m.listItems, m.listTotal, m.boardErr
}

func (m *mockOwnedTaskService) ListAnyBoardTasks(
	ctx context.Context,
	boardID int64,
	limit, offset int,
) ([]task.Task, int, error) {
	m.boardTaskAdminCalls++
	m.boardTaskID = boardID
	m.boardTaskLimit = limit
	m.boardTaskOffset = offset
	return m.listItems, m.listTotal, m.boardErr
}

func (m *mockOwnedTaskService) ListUserTaskActivity(
	ctx context.Context,
	userID uuid.UUID,
	taskID int64,
	limit, offset int,
) ([]task.Activity, int, error) {
	m.activityUserCalls++
	m.activityUserID = userID
	m.activityTaskID = taskID
	m.activityLimit = limit
	m.activityOffset = offset
	return m.activityItems, m.activityTotal, m.activityErr
}

func (m *mockOwnedTaskService) ListAnyTaskActivity(
	ctx context.Context,
	taskID int64,
	limit, offset int,
) ([]task.Activity, int, error) {
	m.activityAdminCalls++
	m.activityTaskID = taskID
	m.activityLimit = limit
	m.activityOffset = offset
	return m.activityItems, m.activityTotal, m.activityErr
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

func TestProtectedListBoardsUsesOwnerFilterForUser(t *testing.T) {
	service := newMockOwnedTaskService()
	service.boardItems = []task.Board{{ID: 10, Name: "Personal Board"}}
	handler, identityService := newProtectedTestHandler(t, service, identity.RoleUser)

	request := httptest.NewRequest(http.MethodGet, "/boards", nil)
	addSessionCookie(request)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", recorder.Code, recorder.Body.String())
	}
	if service.boardUserCalls != 1 || service.boardAdminCalls != 0 {
		t.Fatalf("board calls: user=%d admin=%d, want user=1 admin=0",
			service.boardUserCalls, service.boardAdminCalls)
	}
	if service.boardUserID != identityService.user.ID {
		t.Errorf("board user ID = %s, want %s", service.boardUserID, identityService.user.ID)
	}

	var response boardListResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(response.Items) != 1 || response.Items[0].ID != 10 {
		t.Errorf("response items = %+v, want board 10", response.Items)
	}
}

func TestProtectedAdminCanListAnyBoards(t *testing.T) {
	service := newMockOwnedTaskService()
	handler, _ := newProtectedTestHandler(t, service, identity.RoleAdmin)

	request := httptest.NewRequest(http.MethodGet, "/boards", nil)
	addSessionCookie(request)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", recorder.Code, recorder.Body.String())
	}
	if service.boardAdminCalls != 1 || service.boardUserCalls != 0 {
		t.Fatalf("board calls: user=%d admin=%d, want user=0 admin=1",
			service.boardUserCalls, service.boardAdminCalls)
	}
}

func TestProtectedCreateBoardUsesAuthenticatedUser(t *testing.T) {
	service := newMockOwnedTaskService()
	service.createdBoard = task.Board{ID: 15, Name: "Work Board"}
	handler, identityService := newProtectedTestHandler(t, service, identity.RoleUser)

	request := httptest.NewRequest(http.MethodPost, "/boards", strings.NewReader(`{"name":"  Work Board  "}`))
	request.Header.Set("Origin", "http://localhost:8080")
	addSessionCookie(request)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusCreated {
		t.Fatalf("expected status 201, got %d: %s", recorder.Code, recorder.Body.String())
	}
	if service.createdBoardUserID != identityService.user.ID {
		t.Errorf("created board user ID = %s, want %s",
			service.createdBoardUserID, identityService.user.ID)
	}
	if service.createdBoardName != "Work Board" {
		t.Errorf("created board name = %q, want %q", service.createdBoardName, "Work Board")
	}
}

func TestProtectedCreateBoardRejectsInvalidRequests(t *testing.T) {
	testCases := []struct {
		name string
		body string
	}{
		{name: "empty name", body: `{"name":" "}`},
		{name: "missing name", body: `{}`},
		{name: "unknown field", body: `{"name":"Board","user_id":"00000000-0000-0000-0000-000000000001"}`},
		{name: "invalid JSON", body: `{"name":`},
		{name: "multiple JSON values", body: `{"name":"Board"} {}`},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			service := newMockOwnedTaskService()
			handler, _ := newProtectedTestHandler(t, service, identity.RoleUser)

			request := httptest.NewRequest(http.MethodPost, "/boards", strings.NewReader(tc.body))
			request.Header.Set("Origin", "http://localhost:8080")
			addSessionCookie(request)
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, request)

			if recorder.Code != http.StatusBadRequest {
				t.Fatalf("expected status 400, got %d: %s", recorder.Code, recorder.Body.String())
			}
			if service.createdBoardUserID != uuid.Nil {
				t.Error("board service must not be called for an invalid request")
			}
		})
	}
}

func TestProtectedListBoardTasksUsesOwnerFilterAndPagination(t *testing.T) {
	service := newMockOwnedTaskService()
	service.listItems = []task.Task{{ID: 125, Name: "board-task", Status: task.StatusRef{ID: 1, Name: "To Do"}}}
	service.listTotal = 7
	handler, identityService := newProtectedTestHandler(t, service, identity.RoleUser)

	request := httptest.NewRequest(http.MethodGet, "/boards/42/tasks?limit=5&offset=2", nil)
	addSessionCookie(request)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", recorder.Code, recorder.Body.String())
	}
	if service.boardTaskUserCalls != 1 || service.boardTaskAdminCalls != 0 {
		t.Fatalf("board task calls: user=%d admin=%d, want user=1 admin=0",
			service.boardTaskUserCalls, service.boardTaskAdminCalls)
	}
	if service.boardTaskUserID != identityService.user.ID || service.boardTaskID != 42 {
		t.Errorf("board task query user=%s board=%d, want user=%s board=42",
			service.boardTaskUserID, service.boardTaskID, identityService.user.ID)
	}
	if service.boardTaskLimit != 5 || service.boardTaskOffset != 2 {
		t.Errorf("pagination = limit %d offset %d, want 5 and 2",
			service.boardTaskLimit, service.boardTaskOffset)
	}
}

func TestProtectedAdminCanListAnyBoardTasks(t *testing.T) {
	service := newMockOwnedTaskService()
	handler, _ := newProtectedTestHandler(t, service, identity.RoleAdmin)

	request := httptest.NewRequest(http.MethodGet, "/boards/42/tasks", nil)
	addSessionCookie(request)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", recorder.Code, recorder.Body.String())
	}
	if service.boardTaskAdminCalls != 1 || service.boardTaskUserCalls != 0 {
		t.Fatalf("board task calls: user=%d admin=%d, want user=0 admin=1",
			service.boardTaskUserCalls, service.boardTaskAdminCalls)
	}
}

func TestProtectedListBoardTasksHidesUnavailableBoards(t *testing.T) {
	service := newMockOwnedTaskService()
	service.boardErr = task.ErrBoardNotFound
	handler, _ := newProtectedTestHandler(t, service, identity.RoleUser)

	request := httptest.NewRequest(http.MethodGet, "/boards/42/tasks", nil)
	addSessionCookie(request)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusNotFound {
		t.Fatalf("expected status 404, got %d: %s", recorder.Code, recorder.Body.String())
	}
}

func TestProtectedCreateTaskUsesAuthenticatedUser(t *testing.T) {
	service := newMockOwnedTaskService()
	handler, identityService := newProtectedTestHandler(t, service, identity.RoleUser)

	request := httptest.NewRequest(
		http.MethodPost,
		"/tasks",
		strings.NewReader(`{"name":"new-task","description":"Protected task description","label_ids":[3,4]}`),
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
	if service.createdDescription != "Protected task description" {
		t.Errorf("created task description = %q, want %q", service.createdDescription, "Protected task description")
	}
	if len(service.createdLabelIDs) != 2 || service.createdLabelIDs[0] != 3 {
		t.Errorf("created task label IDs = %v, want [3 4]", service.createdLabelIDs)
	}
	if service.createdBoardID != nil {
		t.Errorf("created task board ID = %v, want nil when board_id is omitted", *service.createdBoardID)
	}
}

func TestProtectedCreateTaskPassesSelectedBoardID(t *testing.T) {
	service := newMockOwnedTaskService()
	handler, _ := newProtectedTestHandler(t, service, identity.RoleUser)

	request := httptest.NewRequest(
		http.MethodPost,
		"/tasks",
		strings.NewReader(`{"name":"new-task","board_id":42}`),
	)
	request.Header.Set("Origin", "http://localhost:8080")
	addSessionCookie(request)

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusCreated {
		t.Fatalf("expected status 201, got %d: %s", recorder.Code, recorder.Body.String())
	}
	if service.createdBoardID == nil || *service.createdBoardID != 42 {
		t.Errorf("created task board ID = %v, want 42", service.createdBoardID)
	}
}

func TestProtectedCreateTaskUsesAdminPathForAdmins(t *testing.T) {
	for _, role := range []string{identity.RoleUser, identity.RoleAdmin} {
		service := newMockOwnedTaskService()
		handler, _ := newProtectedTestHandler(t, service, role)

		request := httptest.NewRequest(http.MethodPost, "/tasks", strings.NewReader(`{"name":"new-task","board_id":42}`))
		request.Header.Set("Origin", "http://localhost:8080")
		addSessionCookie(request)

		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)

		if recorder.Code != http.StatusCreated {
			t.Fatalf("%s: expected status 201, got %d: %s", role, recorder.Code, recorder.Body.String())
		}
		if want := role == identity.RoleAdmin; service.createdByAdmin != want {
			t.Errorf("%s: created by admin = %v, want %v", role, service.createdByAdmin, want)
		}
	}
}

func TestProtectedCreateTaskRejectsInvalidBoardID(t *testing.T) {
	service := newMockOwnedTaskService()
	handler, _ := newProtectedTestHandler(t, service, identity.RoleUser)

	request := httptest.NewRequest(
		http.MethodPost,
		"/tasks",
		strings.NewReader(`{"name":"new-task","board_id":0}`),
	)
	request.Header.Set("Origin", "http://localhost:8080")
	addSessionCookie(request)

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("expected status 400, got %d: %s", recorder.Code, recorder.Body.String())
	}
	if service.createdUserID != uuid.Nil {
		t.Error("task service must not be called with an invalid board ID")
	}
}

func TestProtectedCreateTaskHidesUnavailableBoard(t *testing.T) {
	service := newMockOwnedTaskService()
	service.createErr = task.ErrBoardNotFound
	handler, _ := newProtectedTestHandler(t, service, identity.RoleUser)

	request := httptest.NewRequest(
		http.MethodPost,
		"/tasks",
		strings.NewReader(`{"name":"new-task","board_id":42}`),
	)
	request.Header.Set("Origin", "http://localhost:8080")
	addSessionCookie(request)

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusNotFound {
		t.Fatalf("expected status 404, got %d: %s", recorder.Code, recorder.Body.String())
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

func TestProtectedStatusEndpointIsRemoved(t *testing.T) {
	service := newMockOwnedTaskService()
	handler, _ := newProtectedTestHandler(t, service, identity.RoleUser)

	request := httptest.NewRequest(http.MethodPatch, "/tasks/125/status", strings.NewReader(`{"status":"completed"}`))
	request.Header.Set("Origin", "http://localhost:8080")
	addSessionCookie(request)

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusNotFound {
		t.Fatalf("expected status 404, got %d: %s", recorder.Code, recorder.Body.String())
	}
}

func TestProtectedEditTaskUsesOwnerFilterForUser(t *testing.T) {
	service := newMockOwnedTaskService()
	handler, identityService := newProtectedTestHandler(t, service, identity.RoleUser)

	request := httptest.NewRequest(http.MethodPatch, "/tasks/125", strings.NewReader(
		`{"name":"  updated-task  ","description":"  updated description  "}`,
	))
	request.Header.Set("Origin", "http://localhost:8080")
	addSessionCookie(request)

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusNoContent {
		t.Fatalf("expected status 204, got %d: %s", recorder.Code, recorder.Body.String())
	}
	if service.mutationUpdateUserCalls != 1 || service.mutationUpdateAdminCalls != 0 {
		t.Fatalf("unexpected update calls: user=%d admin=%d", service.mutationUpdateUserCalls, service.mutationUpdateAdminCalls)
	}
	if service.updatedUserID != identityService.user.ID || service.updatedID != 125 {
		t.Errorf("unexpected update identity: user=%s task=%d", service.updatedUserID, service.updatedID)
	}
	if service.mutationName != "  updated-task  " || service.mutationDescription != "  updated description  " {
		t.Errorf("request fields were changed before service call: name=%q description=%q", service.mutationName, service.mutationDescription)
	}
}

func TestProtectedAdminCanEditAnyTask(t *testing.T) {
	service := newMockOwnedTaskService()
	handler, _ := newProtectedTestHandler(t, service, identity.RoleAdmin)

	request := httptest.NewRequest(http.MethodPatch, "/tasks/125", strings.NewReader(
		`{"name":"updated-task","description":"updated description"}`,
	))
	request.Header.Set("Origin", "http://localhost:8080")
	addSessionCookie(request)

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusNoContent {
		t.Fatalf("expected status 204, got %d: %s", recorder.Code, recorder.Body.String())
	}
	if service.mutationUpdateAdminCalls != 1 || service.mutationUpdateUserCalls != 0 {
		t.Fatalf("unexpected update calls: user=%d admin=%d", service.mutationUpdateUserCalls, service.mutationUpdateAdminCalls)
	}
}

func TestProtectedDeleteTaskUsesOwnerFilterForUser(t *testing.T) {
	service := newMockOwnedTaskService()
	handler, identityService := newProtectedTestHandler(t, service, identity.RoleUser)

	request := httptest.NewRequest(http.MethodDelete, "/tasks/125", nil)
	request.Header.Set("Origin", "http://localhost:8080")
	addSessionCookie(request)

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusNoContent {
		t.Fatalf("expected status 204, got %d: %s", recorder.Code, recorder.Body.String())
	}
	if service.mutationDeleteUserCalls != 1 || service.mutationDeleteAdminCalls != 0 {
		t.Fatalf("unexpected delete calls: user=%d admin=%d", service.mutationDeleteUserCalls, service.mutationDeleteAdminCalls)
	}
	if service.updatedUserID != identityService.user.ID || service.updatedID != 125 {
		t.Errorf("unexpected delete identity: user=%s task=%d", service.updatedUserID, service.updatedID)
	}
}

func TestProtectedAdminCanDeleteAnyTask(t *testing.T) {
	service := newMockOwnedTaskService()
	handler, _ := newProtectedTestHandler(t, service, identity.RoleAdmin)

	request := httptest.NewRequest(http.MethodDelete, "/tasks/125", nil)
	request.Header.Set("Origin", "http://localhost:8080")
	addSessionCookie(request)

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusNoContent {
		t.Fatalf("expected status 204, got %d: %s", recorder.Code, recorder.Body.String())
	}
	if service.mutationDeleteAdminCalls != 1 || service.mutationDeleteUserCalls != 0 {
		t.Fatalf("unexpected delete calls: user=%d admin=%d", service.mutationDeleteUserCalls, service.mutationDeleteAdminCalls)
	}
}

func TestProtectedUpdateTaskRejectsInvalidRequests(t *testing.T) {
	tests := []struct {
		name string
		path string
		body string
	}{
		{"empty body", "/tasks/125", ""},
		{"null body", "/tasks/125", "null"},
		{"wrong field type", "/tasks/125", `{"name":123}`},
		{"unknown field", "/tasks/125", `{"name":"valid","unexpected":true}`},
		{"multiple JSON values", "/tasks/125", `{"name":"valid"} {"name":"another"}`},
		{"body too large", "/tasks/125", `{"name":"` + strings.Repeat("a", 1<<20) + `"}`},
		{"blank name", "/tasks/125", `{"name":"   "}`},
		{"invalid task ID", "/tasks/not-a-number", `{"name":"valid"}`},
		{"zero task ID", "/tasks/0", `{"name":"valid"}`},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			service := newMockOwnedTaskService()
			handler, _ := newProtectedTestHandler(t, service, identity.RoleUser)

			request := httptest.NewRequest(
				http.MethodPatch,
				test.path,
				strings.NewReader(test.body),
			)
			request.Header.Set("Origin", "http://localhost:8080")
			addSessionCookie(request)

			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, request)

			if recorder.Code != http.StatusBadRequest {
				t.Fatalf("expected status 400, got %d: %s", recorder.Code, recorder.Body.String())
			}
			if service.mutationUpdateUserCalls != 0 || service.mutationUpdateAdminCalls != 0 {
				t.Error("task service must not be called for an invalid request")
			}
		})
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

func TestProtectedTaskCRUDRequiresAuthentication(t *testing.T) {
	for _, method := range []string{http.MethodPatch, http.MethodDelete} {
		t.Run(method, func(t *testing.T) {
			service := newMockOwnedTaskService()
			handler, identityService := newProtectedTestHandler(t, service, identity.RoleUser)

			var body io.Reader
			if method == http.MethodPatch {
				body = strings.NewReader(`{"name":"updated-task"}`)
			}

			request := httptest.NewRequest(method, "/tasks/125", body)
			request.Header.Set("Origin", "http://localhost:8080")
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, request)

			if recorder.Code != http.StatusUnauthorized {
				t.Fatalf("expected status 401, got %d: %s", recorder.Code, recorder.Body.String())
			}
			if identityService.authenticateCalls != 0 {
				t.Error("identity service must not be called without a session cookie")
			}
			if service.mutationUpdateUserCalls != 0 || service.mutationDeleteUserCalls != 0 {
				t.Error("task service must not be called without authentication")
			}
		})
	}
}

func TestProtectedTaskCRUDRejectsInvalidOrigin(t *testing.T) {
	for _, method := range []string{http.MethodPatch, http.MethodDelete} {
		t.Run(method, func(t *testing.T) {
			service := newMockOwnedTaskService()
			handler, identityService := newProtectedTestHandler(t, service, identity.RoleUser)

			var body io.Reader
			if method == http.MethodPatch {
				body = strings.NewReader(`{"name":"updated-task"}`)
			}

			request := httptest.NewRequest(method, "/tasks/125", body)
			request.Header.Set("Origin", "https://attacker.example")
			addSessionCookie(request)

			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, request)

			if recorder.Code != http.StatusForbidden {
				t.Fatalf("expected status 403, got %d: %s", recorder.Code, recorder.Body.String())
			}
			if identityService.authenticateCalls != 0 {
				t.Error("authentication must not run after origin validation fails")
			}
			if service.mutationUpdateUserCalls != 0 || service.mutationDeleteUserCalls != 0 {
				t.Error("task service must not be called for an invalid origin")
			}
		})
	}
}

func TestProtectedTaskCRUDMapsServiceErrors(t *testing.T) {
	tests := []struct {
		name           string
		method         string
		serviceErr     error
		expectedStatus int
	}{
		{"PATCH not found", http.MethodPatch, task.ErrNotFound, http.StatusNotFound},
		{"PATCH forbidden role", http.MethodPatch, task.ErrForbidden, http.StatusForbidden},
		{"DELETE forbidden role", http.MethodDelete, task.ErrForbidden, http.StatusForbidden},
		{"PATCH unexpected error", http.MethodPatch, errors.New("database unavailable"), http.StatusInternalServerError},
		{"DELETE not found", http.MethodDelete, task.ErrNotFound, http.StatusNotFound},
		{"DELETE unexpected error", http.MethodDelete, errors.New("database unavailable"), http.StatusInternalServerError},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			service := newMockOwnedTaskService()
			service.updateErr = test.serviceErr
			handler, _ := newProtectedTestHandler(t, service, identity.RoleUser)

			var body io.Reader
			if test.method == http.MethodPatch {
				body = strings.NewReader(`{"name":"updated-task"}`)
			}

			request := httptest.NewRequest(test.method, "/tasks/125", body)
			request.Header.Set("Origin", "http://localhost:8080")
			addSessionCookie(request)

			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, request)

			if recorder.Code != test.expectedStatus {
				t.Fatalf("expected status %d, got %d: %s",
					test.expectedStatus, recorder.Code, recorder.Body.String())
			}
		})
	}
}

func TestProtectedLandingPageIsPublic(t *testing.T) {
	service := newMockOwnedTaskService()
	identityService := newMockIdentityService()
	identityHandler := newTestIdentityHandler(identityService, false)
	identityHandler.SetAllowedOrigin("http://localhost:3000")
	handler := NewHandler(service, &mockHealthChecker{}).ProtectedRoutes(identityHandler)

	request := httptest.NewRequest(http.MethodGet, "/", nil)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", recorder.Code)
	}
	if contentType := recorder.Header().Get("Content-Type"); !strings.Contains(contentType, "text/html") {
		t.Errorf("content type = %q, want text/html", contentType)
	}
	if !strings.Contains(recorder.Body.String(), `href="http://localhost:3000"`) {
		t.Error("landing page must link to the configured dashboard")
	}
	if identityService.authenticateCalls != 0 {
		t.Error("landing page must not authenticate requests")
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

func TestProtectedListTasksUsesOwnerFilterAndPagination(t *testing.T) {
	service := newMockOwnedTaskService()
	service.listItems = []task.Task{
		{
			ID:     125,
			Name:   "user-task",
			Status: task.StatusRef{ID: 1, Name: "To Do", Color: "#8490a3"},
		},
	}
	service.listTotal = 7

	handler, identityService := newProtectedTestHandler(t, service, identity.RoleUser)

	request := httptest.NewRequest(http.MethodGet, "/tasks?limit=5&offset=2", nil)
	addSessionCookie(request)

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", recorder.Code, recorder.Body.String())
	}
	if service.listUserCalls != 1 || service.listAdminCalls != 0 {
		t.Fatalf("list calls: user=%d admin=%d, want user=1 admin=0",
			service.listUserCalls, service.listAdminCalls)
	}
	if service.listUserID != identityService.user.ID {
		t.Errorf("list user ID = %s, want %s", service.listUserID, identityService.user.ID)
	}
	if service.listLimit != 5 || service.listOffset != 2 {
		t.Errorf("pagination = limit %d offset %d, want limit 5 offset 2",
			service.listLimit, service.listOffset)
	}

	var response struct {
		Items  []taskResponse `json:"items"`
		Total  int            `json:"total"`
		Limit  int            `json:"limit"`
		Offset int            `json:"offset"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(response.Items) != 1 || response.Items[0].ID != 125 {
		t.Errorf("response items = %+v, want task 125", response.Items)
	}
	if response.Total != 7 || response.Limit != 5 || response.Offset != 2 {
		t.Errorf("response pagination = total:%d limit:%d offset:%d, want 7, 5, 2",
			response.Total, response.Limit, response.Offset)
	}
}

func TestProtectedAdminCanListAnyTasks(t *testing.T) {
	service := newMockOwnedTaskService()
	service.listTotal = 12

	handler, _ := newProtectedTestHandler(t, service, identity.RoleAdmin)

	request := httptest.NewRequest(http.MethodGet, "/tasks", nil)
	addSessionCookie(request)

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", recorder.Code, recorder.Body.String())
	}
	if service.listAdminCalls != 1 || service.listUserCalls != 0 {
		t.Fatalf("list calls: user=%d admin=%d, want user=0 admin=1",
			service.listUserCalls, service.listAdminCalls)
	}
	if service.listLimit != 20 || service.listOffset != 0 {
		t.Errorf("default pagination = limit %d offset %d, want 20 and 0",
			service.listLimit, service.listOffset)
	}
}

func TestProtectedListTasksRejectsInvalidPagination(t *testing.T) {
	service := newMockOwnedTaskService()
	handler, _ := newProtectedTestHandler(t, service, identity.RoleUser)

	testCases := []struct {
		name  string
		query string
	}{
		{name: "zero limit", query: "?limit=0"},
		{name: "negative limit", query: "?limit=-1"},
		{name: "limit above maximum", query: "?limit=101"},
		{name: "non numeric limit", query: "?limit=abc"},
		{name: "empty limit", query: "?limit="},
		{name: "duplicate limit", query: "?limit=10&limit=20"},
		{name: "negative offset", query: "?offset=-1"},
		{name: "non numeric offset", query: "?offset=abc"},
		{name: "empty offset", query: "?offset="},
		{name: "duplicate offset", query: "?offset=1&offset=2"},
		{name: "offset overflow", query: "?offset=999999999999999999999999999999"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "/tasks"+tc.query, nil)
			addSessionCookie(request)

			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, request)

			if recorder.Code != http.StatusBadRequest {
				t.Fatalf("expected status 400, got %d: %s", recorder.Code, recorder.Body.String())
			}
		})
	}

	if service.listUserCalls != 0 || service.listAdminCalls != 0 {
		t.Errorf("task service called for invalid pagination: user=%d admin=%d",
			service.listUserCalls, service.listAdminCalls)
	}
}

func TestProtectedListTasksRequiresAuthentication(t *testing.T) {
	service := newMockOwnedTaskService()
	handler, identityService := newProtectedTestHandler(t, service, identity.RoleUser)

	request := httptest.NewRequest(http.MethodGet, "/tasks", nil)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("expected status 401, got %d: %s", recorder.Code, recorder.Body.String())
	}
	if identityService.authenticateCalls != 0 {
		t.Error("identity service must not authenticate without a session cookie")
	}
	if service.listUserCalls != 0 || service.listAdminCalls != 0 {
		t.Error("task service must not be called without authentication")
	}
}

func TestProtectedListTasksPropagatesServiceError(t *testing.T) {
	service := newMockOwnedTaskService()
	service.listErr = errors.New("database unavailable")
	handler, _ := newProtectedTestHandler(t, service, identity.RoleUser)

	request := httptest.NewRequest(http.MethodGet, "/tasks", nil)
	addSessionCookie(request)

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("expected status 500, got %d: %s", recorder.Code, recorder.Body.String())
	}
}

func TestProtectedListTaskActivityUsesOwnerFilterAndPagination(t *testing.T) {
	service := newMockOwnedTaskService()
	service.activityItems = []task.Activity{
		{
			ID:      9,
			TaskID:  125,
			Action:  task.ActivityUpdated,
			Details: map[string]any{"name": "updated-task"},
		},
	}
	service.activityTotal = 4

	handler, identityService := newProtectedTestHandler(t, service, identity.RoleUser)

	request := httptest.NewRequest(http.MethodGet, "/tasks/125/activity?limit=5&offset=2", nil)
	addSessionCookie(request)

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", recorder.Code, recorder.Body.String())
	}
	if service.activityUserCalls != 1 || service.activityAdminCalls != 0 {
		t.Fatalf("activity calls: user=%d admin=%d, want user=1 admin=0",
			service.activityUserCalls, service.activityAdminCalls)
	}
	if service.activityUserID != identityService.user.ID {
		t.Errorf("activity user ID = %s, want %s", service.activityUserID, identityService.user.ID)
	}
	if service.activityTaskID != 125 || service.activityLimit != 5 || service.activityOffset != 2 {
		t.Errorf("activity query = task:%d limit:%d offset:%d, want 125, 5, 2",
			service.activityTaskID, service.activityLimit, service.activityOffset)
	}

	var response struct {
		Items  []task.Activity `json:"items"`
		Total  int             `json:"total"`
		Limit  int             `json:"limit"`
		Offset int             `json:"offset"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(response.Items) != 1 || response.Items[0].ID != 9 {
		t.Errorf("response items = %+v, want activity 9", response.Items)
	}
	if response.Total != 4 || response.Limit != 5 || response.Offset != 2 {
		t.Errorf("response pagination = total:%d limit:%d offset:%d, want 4, 5, 2",
			response.Total, response.Limit, response.Offset)
	}
}

func TestProtectedAdminCanListAnyTaskActivity(t *testing.T) {
	service := newMockOwnedTaskService()
	service.activityTotal = 3

	handler, _ := newProtectedTestHandler(t, service, identity.RoleAdmin)

	request := httptest.NewRequest(http.MethodGet, "/tasks/125/activity", nil)
	addSessionCookie(request)

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", recorder.Code, recorder.Body.String())
	}
	if service.activityAdminCalls != 1 || service.activityUserCalls != 0 {
		t.Fatalf("activity calls: user=%d admin=%d, want user=0 admin=1",
			service.activityUserCalls, service.activityAdminCalls)
	}
	if service.activityTaskID != 125 || service.activityLimit != 20 || service.activityOffset != 0 {
		t.Errorf("activity query = task:%d limit:%d offset:%d, want 125, 20, 0",
			service.activityTaskID, service.activityLimit, service.activityOffset)
	}
}

func TestProtectedListTaskActivityRejectsInvalidRequests(t *testing.T) {
	testCases := []struct {
		name string
		path string
	}{
		{name: "invalid task ID", path: "/tasks/not-a-number/activity"},
		{name: "zero task ID", path: "/tasks/0/activity"},
		{name: "zero limit", path: "/tasks/125/activity?limit=0"},
		{name: "negative offset", path: "/tasks/125/activity?offset=-1"},
		{name: "duplicate limit", path: "/tasks/125/activity?limit=5&limit=10"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			service := newMockOwnedTaskService()
			handler, _ := newProtectedTestHandler(t, service, identity.RoleUser)

			request := httptest.NewRequest(http.MethodGet, tc.path, nil)
			addSessionCookie(request)

			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, request)

			if recorder.Code != http.StatusBadRequest {
				t.Fatalf("expected status 400, got %d: %s", recorder.Code, recorder.Body.String())
			}
			if service.activityUserCalls != 0 || service.activityAdminCalls != 0 {
				t.Error("activity service must not be called for an invalid request")
			}
		})
	}
}

func TestProtectedListTaskActivityRequiresAuthentication(t *testing.T) {
	service := newMockOwnedTaskService()
	handler, identityService := newProtectedTestHandler(t, service, identity.RoleUser)

	request := httptest.NewRequest(http.MethodGet, "/tasks/125/activity", nil)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("expected status 401, got %d: %s", recorder.Code, recorder.Body.String())
	}
	if identityService.authenticateCalls != 0 {
		t.Error("identity service must not authenticate without a session cookie")
	}
	if service.activityUserCalls != 0 || service.activityAdminCalls != 0 {
		t.Error("activity service must not be called without authentication")
	}
}

func TestProtectedListTaskActivityMapsServiceErrors(t *testing.T) {
	testCases := []struct {
		name           string
		serviceErr     error
		expectedStatus int
	}{
		{name: "not found", serviceErr: task.ErrNotFound, expectedStatus: http.StatusNotFound},
		{name: "unexpected error", serviceErr: errors.New("database unavailable"), expectedStatus: http.StatusInternalServerError},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			service := newMockOwnedTaskService()
			service.activityErr = tc.serviceErr
			handler, _ := newProtectedTestHandler(t, service, identity.RoleUser)

			request := httptest.NewRequest(http.MethodGet, "/tasks/125/activity", nil)
			addSessionCookie(request)

			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, request)

			if recorder.Code != tc.expectedStatus {
				t.Fatalf("expected status %d, got %d: %s",
					tc.expectedStatus, recorder.Code, recorder.Body.String())
			}
		})
	}
}

func TestProtectedListTaskActivityReturnsEmptyArray(t *testing.T) {
	service := newMockOwnedTaskService()
	handler, _ := newProtectedTestHandler(t, service, identity.RoleUser)

	request := httptest.NewRequest(http.MethodGet, "/tasks/125/activity", nil)
	addSessionCookie(request)

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", recorder.Code, recorder.Body.String())
	}
	if !strings.Contains(recorder.Body.String(), `"items":[]`) {
		t.Errorf("expected empty items array, got: %s", recorder.Body.String())
	}
}

type mockMoveTaskService struct {
	*mockOwnedTaskService
	moveUserCalls  int
	moveAdminCalls int
	moveUserID     uuid.UUID
	move           task.TaskMove
	moveErr        error
}

func (m *mockMoveTaskService) MoveUserBoardTask(ctx context.Context, userID uuid.UUID, move task.TaskMove) error {
	m.moveUserCalls++
	m.moveUserID = userID
	m.move = move
	return m.moveErr
}

func (m *mockMoveTaskService) MoveAnyBoardTask(ctx context.Context, actorID uuid.UUID, move task.TaskMove) error {
	m.moveAdminCalls++
	m.moveUserID = actorID
	m.move = move
	return m.moveErr
}

func newMoveTestHandler(t *testing.T, role string) (http.Handler, *mockMoveTaskService, *mockIdentityService) {
	t.Helper()

	service := &mockMoveTaskService{mockOwnedTaskService: newMockOwnedTaskService()}
	identityService := newMockIdentityService()
	identityService.user.Role = role

	identityHandler := newTestIdentityHandler(identityService, false)
	handler := NewHandler(service, &mockHealthChecker{})

	return handler.ProtectedRoutes(identityHandler), service, identityService
}

func newMoveRequest(path, body string) *http.Request {
	request := httptest.NewRequest(http.MethodPatch, path, strings.NewReader(body))
	request.Header.Set("Origin", "http://localhost:8080")
	addSessionCookie(request)
	return request
}

func TestProtectedMoveTaskUsesAuthenticatedUser(t *testing.T) {
	handler, service, identityService := newMoveTestHandler(t, identity.RoleUser)

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, newMoveRequest(
		"/boards/7/tasks/42/move",
		`{"status_id":4,"task_ids":[42,41]}`,
	))

	if recorder.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", recorder.Code, recorder.Body.String())
	}
	if service.moveUserCalls != 1 || service.moveAdminCalls != 0 {
		t.Fatalf("move calls: user=%d admin=%d, want user=1 admin=0", service.moveUserCalls, service.moveAdminCalls)
	}
	if service.moveUserID != identityService.user.ID {
		t.Errorf("move user ID = %s, want %s", service.moveUserID, identityService.user.ID)
	}
	want := task.TaskMove{BoardID: 7, TaskID: 42, StatusID: 4, TaskIDs: []int64{42, 41}}
	if service.move.BoardID != want.BoardID || service.move.TaskID != want.TaskID ||
		service.move.StatusID != want.StatusID || len(service.move.TaskIDs) != 2 ||
		service.move.TaskIDs[0] != 42 || service.move.TaskIDs[1] != 41 {
		t.Errorf("move = %+v, want %+v", service.move, want)
	}
}

func TestProtectedAdminMoveTaskRecordsAdminAsActor(t *testing.T) {
	handler, service, identityService := newMoveTestHandler(t, identity.RoleAdmin)

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, newMoveRequest("/boards/7/tasks/42/move", `{"status_id":5,"task_ids":[42]}`))

	if recorder.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", recorder.Code, recorder.Body.String())
	}
	if service.moveAdminCalls != 1 || service.moveUserCalls != 0 {
		t.Fatalf("move calls: user=%d admin=%d, want user=0 admin=1", service.moveUserCalls, service.moveAdminCalls)
	}
	if service.moveUserID != identityService.user.ID {
		t.Errorf("move actor ID = %s, want %s", service.moveUserID, identityService.user.ID)
	}
}

func TestProtectedMoveTaskRejectsInvalidRequests(t *testing.T) {
	tests := []struct {
		name string
		path string
		body string
	}{
		{name: "invalid board ID", path: "/boards/abc/tasks/42/move", body: `{"status_id":3,"task_ids":[42]}`},
		{name: "invalid task ID", path: "/boards/7/tasks/0/move", body: `{"status_id":3,"task_ids":[42]}`},
		{name: "missing status", path: "/boards/7/tasks/42/move", body: `{"task_ids":[42]}`},
		{name: "missing task IDs", path: "/boards/7/tasks/42/move", body: `{"status_id":3}`},
		{name: "unknown field", path: "/boards/7/tasks/42/move", body: `{"status_id":3,"task_ids":[42],"position":1}`},
		{name: "invalid JSON", path: "/boards/7/tasks/42/move", body: `{"status_id":`},
		{name: "multiple JSON values", path: "/boards/7/tasks/42/move", body: `{"status_id":3,"task_ids":[42]} {}`},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			handler, service, _ := newMoveTestHandler(t, identity.RoleUser)

			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, newMoveRequest(test.path, test.body))

			if recorder.Code != http.StatusBadRequest {
				t.Fatalf("expected status 400, got %d: %s", recorder.Code, recorder.Body.String())
			}
			if service.moveUserCalls != 0 || service.moveAdminCalls != 0 {
				t.Error("move service must not be called for an invalid request")
			}
		})
	}
}

func TestProtectedMoveTaskMapsServiceErrors(t *testing.T) {
	tests := []struct {
		name string
		err  error
		code int
	}{
		{name: "board not found", err: task.ErrBoardNotFound, code: http.StatusNotFound},
		{name: "task not found", err: task.ErrNotFound, code: http.StatusNotFound},
		{name: "stale order", err: task.ErrOrderConflict, code: http.StatusConflict},
		{name: "invalid move", err: task.ErrInvalidMove, code: http.StatusBadRequest},
		{name: "storage failure", err: errors.New("connection reset"), code: http.StatusInternalServerError},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			handler, service, _ := newMoveTestHandler(t, identity.RoleUser)
			service.moveErr = fmt.Errorf("move task: %w", test.err)

			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, newMoveRequest("/boards/7/tasks/42/move", `{"status_id":3,"task_ids":[42]}`))

			if recorder.Code != test.code {
				t.Fatalf("expected status %d, got %d: %s", test.code, recorder.Code, recorder.Body.String())
			}
		})
	}
}

func TestProtectedMoveTaskRequiresAllowedOrigin(t *testing.T) {
	handler, service, _ := newMoveTestHandler(t, identity.RoleUser)

	request := newMoveRequest("/boards/7/tasks/42/move", `{"status_id":3,"task_ids":[42]}`)
	request.Header.Set("Origin", "https://evil.example")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusForbidden {
		t.Fatalf("expected status 403, got %d: %s", recorder.Code, recorder.Body.String())
	}
	if service.moveUserCalls != 0 {
		t.Error("move service must not be called for a foreign origin")
	}
}

func TestProtectedCreateTaskInStatusWithPriority(t *testing.T) {
	serve := func(service *mockOwnedTaskService, body string) *httptest.ResponseRecorder {
		handler, _ := newProtectedTestHandler(t, service, identity.RoleUser)
		request := httptest.NewRequest(http.MethodPost, "/tasks", strings.NewReader(body))
		request.Header.Set("Origin", "http://localhost:8080")
		addSessionCookie(request)
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		return recorder
	}

	service := newMockOwnedTaskService()
	recorder := serve(service, `{"name":"t","board_id":42,"status_id":7,"priority":"highest","description":"<p>x</p>"}`)
	if recorder.Code != http.StatusCreated {
		t.Fatalf("status = %d: %s", recorder.Code, recorder.Body.String())
	}
	draft := service.createdDraft
	if draft.StatusID != 7 || draft.Priority != task.PriorityHighest || draft.Description != "<p>x</p>" {
		t.Errorf("draft = %+v", draft)
	}

	for _, body := range []string{
		`{"name":"t","status_id":7}`,
		`{"name":"t","board_id":42,"status_id":0}`,
	} {
		service := newMockOwnedTaskService()
		if recorder := serve(service, body); recorder.Code != http.StatusBadRequest || service.createdUserID != uuid.Nil {
			t.Errorf("%s: status = %d, service called = %v", body, recorder.Code, service.createdUserID != uuid.Nil)
		}
	}

	service = newMockOwnedTaskService()
	service.createErr = fmt.Errorf("submit: priority \"urgent\": %w", task.ErrInvalidTask)
	recorder = serve(service, `{"name":"t","priority":"urgent"}`)
	if recorder.Code != http.StatusBadRequest || !strings.Contains(recorder.Body.String(), "urgent") {
		t.Errorf("invalid task: status = %d: %s", recorder.Code, recorder.Body.String())
	}

	service = newMockOwnedTaskService()
	service.createErr = task.ErrStatusNotFound
	if recorder := serve(service, `{"name":"t","board_id":42,"status_id":7}`); recorder.Code != http.StatusNotFound {
		t.Errorf("missing status: status = %d", recorder.Code)
	}
}

func TestProtectedUpdateTaskAssignee(t *testing.T) {
	assignee := uuid.New()
	serve := func(service *mockOwnedTaskService, body string) *httptest.ResponseRecorder {
		handler, _ := newProtectedTestHandler(t, service, identity.RoleUser)
		request := httptest.NewRequest(http.MethodPatch, "/tasks/125", strings.NewReader(body))
		request.Header.Set("Origin", "http://localhost:8080")
		addSessionCookie(request)
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		return recorder
	}

	tests := []struct {
		name    string
		body    string
		wantSet bool
		wantID  *uuid.UUID
	}{
		{"omitted keeps the assignee", `{"name":"t"}`, false, nil},
		{"null unassigns", `{"name":"t","assignee_id":null}`, true, nil},
		{"id assigns", `{"name":"t","assignee_id":"` + assignee.String() + `"}`, true, &assignee},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			service := newMockOwnedTaskService()
			if recorder := serve(service, test.body); recorder.Code != http.StatusNoContent {
				t.Fatalf("status = %d: %s", recorder.Code, recorder.Body.String())
			}
			edit := service.updatedEdit
			if edit.SetAssignee != test.wantSet || (edit.AssigneeID == nil) != (test.wantID == nil) ||
				(test.wantID != nil && *edit.AssigneeID != *test.wantID) {
				t.Errorf("edit = %+v", edit)
			}
		})
	}

	service := newMockOwnedTaskService()
	if recorder := serve(service, `{"name":"t","assignee_id":"not-a-uuid"}`); recorder.Code != http.StatusBadRequest {
		t.Errorf("invalid UUID: status = %d", recorder.Code)
	}

	service = newMockOwnedTaskService()
	service.updateErr = fmt.Errorf("update: %w", task.ErrInvalidAssignee)
	if recorder := serve(service, `{"name":"t","assignee_id":"`+assignee.String()+`"}`); recorder.Code != http.StatusBadRequest {
		t.Errorf("invalid assignee: status = %d", recorder.Code)
	}
}

func TestProtectedCreateTaskWithAssignee(t *testing.T) {
	assignee := uuid.New()
	service := newMockOwnedTaskService()
	handler, _ := newProtectedTestHandler(t, service, identity.RoleUser)

	request := httptest.NewRequest(http.MethodPost, "/tasks",
		strings.NewReader(`{"name":"t","board_id":4,"assignee_id":"`+assignee.String()+`"}`))
	request.Header.Set("Origin", "http://localhost:8080")
	addSessionCookie(request)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusCreated {
		t.Fatalf("status = %d: %s", recorder.Code, recorder.Body.String())
	}
	if got := service.createdDraft.AssigneeID; got == nil || *got != assignee {
		t.Errorf("assignee = %v, want %s", got, assignee)
	}
}

func TestProtectedTaskDueDate(t *testing.T) {
	serve := func(service *mockOwnedTaskService, method, path, body string) *httptest.ResponseRecorder {
		handler, _ := newProtectedTestHandler(t, service, identity.RoleUser)
		request := httptest.NewRequest(method, path, strings.NewReader(body))
		request.Header.Set("Origin", "http://localhost:8080")
		addSessionCookie(request)
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		return recorder
	}

	service := newMockOwnedTaskService()
	if recorder := serve(service, http.MethodPost, "/tasks", `{"name":"t","due_date":"2027-03-05"}`); recorder.Code != http.StatusCreated {
		t.Fatalf("create: status = %d: %s", recorder.Code, recorder.Body.String())
	}
	if got := service.createdDraft.DueDate; got == nil || got.Format("2006-01-02") != "2027-03-05" {
		t.Errorf("created due date = %v", got)
	}
	service = newMockOwnedTaskService()
	if recorder := serve(service, http.MethodPost, "/tasks", `{"name":"t","due_date":"05.03.2027"}`); recorder.Code != http.StatusBadRequest {
		t.Errorf("invalid create due date: status = %d", recorder.Code)
	}

	for body, want := range map[string]struct {
		set   bool
		value string
	}{
		`{"name":"t"}`:                         {false, ""},
		`{"name":"t","due_date":null}`:         {true, ""},
		`{"name":"t","due_date":"2027-12-31"}`: {true, "2027-12-31"},
	} {
		service := newMockOwnedTaskService()
		if recorder := serve(service, http.MethodPatch, "/tasks/125", body); recorder.Code != http.StatusNoContent {
			t.Fatalf("%s: status = %d", body, recorder.Code)
		}
		edit := service.updatedEdit
		got := ""
		if edit.DueDate != nil {
			got = edit.DueDate.Format("2006-01-02")
		}
		if edit.SetDueDate != want.set || got != want.value {
			t.Errorf("%s: edit = %+v", body, edit)
		}
	}
	service = newMockOwnedTaskService()
	if recorder := serve(service, http.MethodPatch, "/tasks/125", `{"name":"t","due_date":"tomorrow"}`); recorder.Code != http.StatusBadRequest {
		t.Errorf("invalid update due date: status = %d", recorder.Code)
	}
}

func TestProtectedTaskLabels(t *testing.T) {
	serve := func(service *mockOwnedTaskService, method, path, body string) *httptest.ResponseRecorder {
		handler, _ := newProtectedTestHandler(t, service, identity.RoleUser)
		request := httptest.NewRequest(method, path, strings.NewReader(body))
		request.Header.Set("Origin", "http://localhost:8080")
		addSessionCookie(request)
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		return recorder
	}

	for body, want := range map[string]struct {
		set bool
		ids string
	}{
		`{"name":"t"}`:                   {false, "[]"},
		`{"name":"t","label_ids":null}`:  {false, "[]"},
		`{"name":"t","label_ids":[]}`:    {true, "[]"},
		`{"name":"t","label_ids":[2,1]}`: {true, "[2 1]"},
	} {
		service := newMockOwnedTaskService()
		if recorder := serve(service, http.MethodPatch, "/tasks/125", body); recorder.Code != http.StatusNoContent {
			t.Fatalf("%s: status = %d", body, recorder.Code)
		}
		edit := service.updatedEdit
		if edit.SetLabels != want.set || fmt.Sprint(append([]int64{}, edit.LabelIDs...)) != want.ids {
			t.Errorf("%s: edit = set %v, ids %v; want %+v", body, edit.SetLabels, edit.LabelIDs, want)
		}
	}

	for _, err := range []error{task.ErrLabelNotFound, fmt.Errorf("too many: %w", task.ErrInvalidLabel)} {
		service := newMockOwnedTaskService()
		service.createErr = fmt.Errorf("create: %w", err)
		if recorder := serve(service, http.MethodPost, "/tasks", `{"name":"t","board_id":1,"label_ids":[9]}`); recorder.Code != http.StatusBadRequest {
			t.Errorf("create with %v: status = %d, want 400", err, recorder.Code)
		}
	}
}
