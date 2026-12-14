package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Arman9128/go-backend-engineering/internal/identity"
	"github.com/Arman9128/go-backend-engineering/internal/task"
)

// mockArchiveService serves the archive routes, and moves and comments,
// whose refusals of archived tasks it also checks.
type mockArchiveService struct {
	*mockCommentService
	archiveCalls  int
	actor         task.Actor
	taskID        int64
	boardID       int64
	search        string
	limit, offset int
	archiveErr    error
	moveErr       error
	archivedBy    *task.UserRef
}

func (m *mockArchiveService) ArchiveTask(_ context.Context, actor task.Actor, taskID int64) (task.Task, error) {
	m.archiveCalls++
	m.actor, m.taskID = actor, taskID
	at := time.Date(2026, time.December, 14, 10, 0, 0, 0, time.UTC)
	return task.Task{
		ID: taskID, BoardID: 3, Name: "archived", Status: task.StatusRef{ID: 2, Name: "Done"},
		ArchivedAt: &at, ArchivedBy: m.archivedBy,
	}, m.archiveErr
}

func (m *mockArchiveService) RestoreTask(_ context.Context, actor task.Actor, taskID int64) (task.Task, error) {
	m.archiveCalls++
	m.actor, m.taskID = actor, taskID
	return task.Task{ID: taskID, BoardID: 3, Name: "restored", Status: task.StatusRef{ID: 2, Name: "Done"}, Position: 4}, m.archiveErr
}

func (m *mockArchiveService) ListArchivedTasks(
	_ context.Context, actor task.Actor, boardID int64, search string, limit, offset int,
) ([]task.Task, int, error) {
	m.archiveCalls++
	m.actor, m.boardID, m.search, m.limit, m.offset = actor, boardID, search, limit, offset
	at := time.Date(2026, time.December, 14, 10, 0, 0, 0, time.UTC)
	return []task.Task{{ID: 8, BoardID: boardID, Name: "old", ArchivedAt: &at}}, 31, m.archiveErr
}

func (m *mockArchiveService) MoveUserBoardTask(context.Context, uuid.UUID, task.TaskMove) error {
	return m.moveErr
}

func (m *mockArchiveService) MoveAnyBoardTask(context.Context, uuid.UUID, task.TaskMove) error {
	return m.moveErr
}

func newArchiveTestHandler(t *testing.T, role string) (http.Handler, *mockArchiveService, *mockIdentityService) {
	t.Helper()

	service := &mockArchiveService{mockCommentService: &mockCommentService{mockOwnedTaskService: newMockOwnedTaskService()}}
	identityService := newMockIdentityService()
	identityService.user.Role = role
	identityHandler := newTestIdentityHandler(identityService, false)
	return NewHandler(service, &mockHealthChecker{}).ProtectedRoutes(identityHandler), service, identityService
}

// decodeObject decodes a JSON object response into raw fields.
func decodeObject(t *testing.T, body []byte) map[string]json.RawMessage {
	t.Helper()
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(body, &fields); err != nil {
		t.Fatalf("decode response: %v: %s", err, body)
	}
	return fields
}

func TestArchiveRoutesPassArgumentsAndShapeResponses(t *testing.T) {
	t.Run("archive", func(t *testing.T) {
		handler, service, identityService := newArchiveTestHandler(t, identity.RoleUser)
		archiver := uuid.New()
		service.archivedBy = &task.UserRef{ID: archiver, Name: "Ann", Email: "ann@example.com"}

		recorder := serveMemberRequest(handler, http.MethodPost, "/tasks/4/archive", "", testOrigin)
		if recorder.Code != http.StatusOK {
			t.Fatalf("status = %d: %s", recorder.Code, recorder.Body.String())
		}
		if service.actor != (task.Actor{ID: identityService.user.ID}) || service.taskID != 4 {
			t.Errorf("actor = %+v, task = %d", service.actor, service.taskID)
		}
		var response taskResponse
		if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if response.ID != 4 || response.ArchivedAt == nil || !response.ArchivedAt.Equal(time.Date(2026, time.December, 14, 10, 0, 0, 0, time.UTC)) {
			t.Errorf("response = %+v", response)
		}
		if response.ArchivedBy == nil || response.ArchivedBy.ID != archiver || response.ArchivedBy.Name != "Ann" ||
			response.ArchivedBy.Email != "ann@example.com" {
			t.Errorf("archived_by = %+v", response.ArchivedBy)
		}
	})

	t.Run("archived by a deleted user", func(t *testing.T) {
		handler, _, _ := newArchiveTestHandler(t, identity.RoleUser)
		recorder := serveMemberRequest(handler, http.MethodPost, "/tasks/4/archive", "", testOrigin)
		fields := decodeObject(t, recorder.Body.Bytes())
		if string(fields["archived_by"]) != "null" || string(fields["archived_at"]) == "null" {
			t.Errorf("archived_at = %s, archived_by = %s", fields["archived_at"], fields["archived_by"])
		}
	})

	t.Run("restore as admin", func(t *testing.T) {
		handler, service, identityService := newArchiveTestHandler(t, identity.RoleAdmin)
		recorder := serveMemberRequest(handler, http.MethodPost, "/tasks/9/restore", "", testOrigin)
		if recorder.Code != http.StatusOK {
			t.Fatalf("status = %d: %s", recorder.Code, recorder.Body.String())
		}
		if service.actor != (task.Actor{ID: identityService.user.ID, Admin: true}) || service.taskID != 9 {
			t.Errorf("actor = %+v, task = %d", service.actor, service.taskID)
		}
		fields := decodeObject(t, recorder.Body.Bytes())
		if string(fields["archived_at"]) != "null" || string(fields["archived_by"]) != "null" ||
			string(fields["id"]) != "9" || string(fields["position"]) != "4" {
			t.Errorf("response = %s", recorder.Body.String())
		}
	})

	t.Run("list", func(t *testing.T) {
		handler, service, identityService := newArchiveTestHandler(t, identity.RoleUser)
		query := url.Values{"q": {"  50%_off  "}, "limit": {"5"}, "offset": {"10"}}
		recorder := serveMemberRequest(handler, http.MethodGet, "/boards/3/archived-tasks?"+query.Encode(), "", "")
		if recorder.Code != http.StatusOK {
			t.Fatalf("status = %d: %s", recorder.Code, recorder.Body.String())
		}
		if service.actor != (task.Actor{ID: identityService.user.ID}) || service.boardID != 3 ||
			service.search != "50%_off" || service.limit != 5 || service.offset != 10 {
			t.Errorf("service = %+v", service)
		}
		var response taskListResponse
		if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if response.Total != 31 || response.Limit != 5 || response.Offset != 10 ||
			len(response.Items) != 1 || response.Items[0].ID != 8 || response.Items[0].ArchivedAt == nil {
			t.Errorf("response = %+v", response)
		}
	})

	t.Run("list defaults", func(t *testing.T) {
		handler, service, _ := newArchiveTestHandler(t, identity.RoleAdmin)
		recorder := serveMemberRequest(handler, http.MethodGet, "/boards/3/archived-tasks", "", "")
		if recorder.Code != http.StatusOK || service.search != "" || service.limit != 20 || service.offset != 0 || !service.actor.Admin {
			t.Fatalf("status = %d, service = %+v: %s", recorder.Code, service, recorder.Body.String())
		}
	})
}

func TestTaskResponseOfActiveTaskHasNullArchiveFields(t *testing.T) {
	body, err := json.Marshal(newTaskResponse(&task.Task{ID: 1, Name: "active"}))
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	fields := decodeObject(t, body)
	for _, name := range []string{"archived_at", "archived_by"} {
		if value, ok := fields[name]; !ok || string(value) != "null" {
			t.Errorf("%s = %s (present %t), want null", name, value, ok)
		}
	}
}

func TestArchiveRoutesRejectInvalidRequests(t *testing.T) {
	tooLong := url.QueryEscape(strings.Repeat("x", task.MaxArchiveSearchLength+1))
	tests := []struct {
		name, method, path, origin string
		want                       int
	}{
		{"bad task ID", http.MethodPost, "/tasks/x/archive", testOrigin, http.StatusBadRequest},
		{"zero task ID", http.MethodPost, "/tasks/0/restore", testOrigin, http.StatusBadRequest},
		{"bad board ID", http.MethodGet, "/boards/abc/archived-tasks", "", http.StatusBadRequest},
		{"zero limit", http.MethodGet, "/boards/3/archived-tasks?limit=0", "", http.StatusBadRequest},
		{"limit over 100", http.MethodGet, "/boards/3/archived-tasks?limit=101", "", http.StatusBadRequest},
		{"negative offset", http.MethodGet, "/boards/3/archived-tasks?offset=-1", "", http.StatusBadRequest},
		{"search too long", http.MethodGet, "/boards/3/archived-tasks?q=" + tooLong, "", http.StatusBadRequest},
		{"search twice", http.MethodGet, "/boards/3/archived-tasks?q=a&q=b", "", http.StatusBadRequest},
		{"search not UTF-8", http.MethodGet, "/boards/3/archived-tasks?q=%ff", "", http.StatusBadRequest},
		{"search with NUL", http.MethodGet, "/boards/3/archived-tasks?q=a%00b", "", http.StatusBadRequest},
		{"search of only NUL", http.MethodGet, "/boards/3/archived-tasks?q=%00", "", http.StatusBadRequest},
		{"foreign origin", http.MethodPost, "/tasks/4/archive", "https://attacker.example", http.StatusForbidden},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			handler, service, _ := newArchiveTestHandler(t, identity.RoleUser)
			recorder := serveMemberRequest(handler, test.method, test.path, "", test.origin)
			if recorder.Code != test.want || service.archiveCalls != 0 {
				t.Fatalf("status = %d, calls = %d, want %d and no calls: %s",
					recorder.Code, service.archiveCalls, test.want, recorder.Body.String())
			}
		})
	}

	// Two hundred characters, trimmed, are accepted.
	handler, service, _ := newArchiveTestHandler(t, identity.RoleUser)
	atLimit := url.QueryEscape("  " + strings.Repeat("я", task.MaxArchiveSearchLength) + "  ")
	if recorder := serveMemberRequest(handler, http.MethodGet, "/boards/3/archived-tasks?q="+atLimit, "", ""); recorder.Code != http.StatusOK {
		t.Fatalf("search at the limit: status = %d: %s", recorder.Code, recorder.Body.String())
	}
	if service.search != strings.Repeat("я", task.MaxArchiveSearchLength) {
		t.Errorf("search = %q", service.search)
	}
}

func TestArchiveRoutesMapErrors(t *testing.T) {
	tests := []struct {
		err  error
		want int
	}{
		{fmt.Errorf("x: %w", task.ErrNotFound), http.StatusNotFound},
		{fmt.Errorf("x: %w", task.ErrBoardNotFound), http.StatusNotFound},
		{fmt.Errorf("x: %w", task.ErrForbidden), http.StatusForbidden},
		{fmt.Errorf("x: %w", task.ErrTaskArchived), http.StatusConflict},
		{fmt.Errorf("x: %w", task.ErrNotArchived), http.StatusConflict},
		{fmt.Errorf("x: %w", task.ErrInvalidArchiveQuery), http.StatusBadRequest},
		{fmt.Errorf("boom"), http.StatusInternalServerError},
	}
	routes := []struct{ method, path, origin string }{
		{http.MethodPost, "/tasks/4/archive", testOrigin},
		{http.MethodPost, "/tasks/4/restore", testOrigin},
		{http.MethodGet, "/boards/3/archived-tasks", ""},
	}
	for _, route := range routes {
		for _, test := range tests {
			t.Run(route.path+"/"+test.err.Error(), func(t *testing.T) {
				handler, service, _ := newArchiveTestHandler(t, identity.RoleUser)
				service.archiveErr = test.err
				recorder := serveMemberRequest(handler, route.method, route.path, "", route.origin)
				if recorder.Code != test.want {
					t.Fatalf("status = %d, want %d: %s", recorder.Code, test.want, recorder.Body.String())
				}
				var response errorResponse
				if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil || response.Error == "" {
					t.Errorf("error body = %s", recorder.Body.String())
				}
			})
		}
	}
}

// An archived task is read-only: edits, moves and comment changes get 409.
func TestChangesToArchivedTaskReturnConflict(t *testing.T) {
	archivedErr := fmt.Errorf("x: %w", task.ErrTaskArchived)
	tests := []struct {
		name, method, path, body string
		setup                    func(*mockArchiveService)
	}{
		{"edit", http.MethodPatch, "/tasks/4", `{"name":"renamed"}`,
			func(s *mockArchiveService) { s.updateErr = archivedErr }},
		{"move", http.MethodPatch, "/boards/3/tasks/4/move", `{"status_id":2,"task_ids":[4]}`,
			func(s *mockArchiveService) { s.moveErr = archivedErr }},
		{"add comment", http.MethodPost, "/tasks/4/comments", `{"body":"<p>hi</p>"}`,
			func(s *mockArchiveService) { s.mockCommentService.err = archivedErr }},
		{"edit comment", http.MethodPatch, "/tasks/4/comments/9", `{"body":"<p>hi</p>"}`,
			func(s *mockArchiveService) { s.mockCommentService.err = archivedErr }},
		{"delete comment", http.MethodDelete, "/tasks/4/comments/9", "",
			func(s *mockArchiveService) { s.mockCommentService.err = archivedErr }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			handler, service, _ := newArchiveTestHandler(t, identity.RoleUser)
			test.setup(service)
			recorder := serveMemberRequest(handler, test.method, test.path, test.body, testOrigin)
			if recorder.Code != http.StatusConflict {
				t.Fatalf("status = %d, want 409: %s", recorder.Code, recorder.Body.String())
			}
			var response errorResponse
			if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil || response.Error != task.ErrTaskArchived.Error() {
				t.Errorf("error = %q, want %q", response.Error, task.ErrTaskArchived.Error())
			}
		})
	}
}
