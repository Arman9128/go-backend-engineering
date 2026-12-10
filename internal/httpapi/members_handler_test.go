package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Arman9128/go-backend-engineering/internal/identity"
	"github.com/Arman9128/go-backend-engineering/internal/task"
)

type mockBoardMemberService struct {
	*mockOwnedTaskService
	actor   task.Actor
	boardID int64
	userID  uuid.UUID
	email   string
	role    string
	calls   int
	members []task.BoardMember
	err     error
}

func (m *mockBoardMemberService) record(actor task.Actor, boardID int64) {
	m.calls++
	m.actor = actor
	m.boardID = boardID
}

func (m *mockBoardMemberService) ListBoardMembers(_ context.Context, actor task.Actor, boardID int64) ([]task.BoardMember, error) {
	m.record(actor, boardID)
	return m.members, m.err
}

func (m *mockBoardMemberService) AddBoardMember(
	_ context.Context, actor task.Actor, boardID int64, email, role string,
) (task.BoardMember, error) {
	m.record(actor, boardID)
	m.email, m.role = email, role
	return task.BoardMember{BoardID: boardID, UserID: uuid.New(), Email: email, Role: role}, m.err
}

func (m *mockBoardMemberService) UpdateBoardMemberRole(
	_ context.Context, actor task.Actor, boardID int64, userID uuid.UUID, role string,
) (task.BoardMember, error) {
	m.record(actor, boardID)
	m.userID, m.role = userID, role
	return task.BoardMember{BoardID: boardID, UserID: userID, Role: role}, m.err
}

func (m *mockBoardMemberService) RemoveBoardMember(_ context.Context, actor task.Actor, boardID int64, userID uuid.UUID) error {
	m.record(actor, boardID)
	m.userID = userID
	return m.err
}

func newMemberTestHandler(t *testing.T, role string) (http.Handler, *mockBoardMemberService, *mockIdentityService) {
	t.Helper()

	service := &mockBoardMemberService{mockOwnedTaskService: newMockOwnedTaskService()}
	identityService := newMockIdentityService()
	identityService.user.Role = role
	identityHandler := newTestIdentityHandler(identityService, false)
	return NewHandler(service, &mockHealthChecker{}).ProtectedRoutes(identityHandler), service, identityService
}

func serveMemberRequest(handler http.Handler, method, path, body, origin string) *httptest.ResponseRecorder {
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	request := httptest.NewRequest(method, path, reader)
	if origin != "" {
		request.Header.Set("Origin", origin)
	}
	addSessionCookie(request)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

func TestBoardMemberRoutesPassActorAndArguments(t *testing.T) {
	memberID := uuid.New()

	t.Run("list", func(t *testing.T) {
		handler, service, identityService := newMemberTestHandler(t, identity.RoleUser)
		service.members = []task.BoardMember{{UserID: memberID, Email: "a@example.com", Role: task.BoardRoleViewer}}

		recorder := serveMemberRequest(handler, http.MethodGet, "/boards/7/members", "", "")
		if recorder.Code != http.StatusOK {
			t.Fatalf("status = %d: %s", recorder.Code, recorder.Body.String())
		}
		if service.actor != (task.Actor{ID: identityService.user.ID}) || service.boardID != 7 {
			t.Errorf("actor = %+v, board = %d", service.actor, service.boardID)
		}
		var response boardMemberListResponse
		if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
			t.Fatalf("decode response: %v", err)
		}
		if len(response.Items) != 1 || response.Items[0].UserID != memberID {
			t.Errorf("items = %+v", response.Items)
		}
	})

	t.Run("add as admin", func(t *testing.T) {
		handler, service, identityService := newMemberTestHandler(t, identity.RoleAdmin)

		recorder := serveMemberRequest(handler, http.MethodPost, "/boards/7/members",
			`{"email":" new@example.com ","role":"editor"}`, "http://localhost:8080")
		if recorder.Code != http.StatusCreated {
			t.Fatalf("status = %d: %s", recorder.Code, recorder.Body.String())
		}
		if service.actor != (task.Actor{ID: identityService.user.ID, Admin: true}) {
			t.Errorf("actor = %+v, want an admin actor", service.actor)
		}
		if service.email != "new@example.com" || service.role != task.BoardRoleEditor {
			t.Errorf("email = %q, role = %q", service.email, service.role)
		}
	})

	t.Run("update", func(t *testing.T) {
		handler, service, _ := newMemberTestHandler(t, identity.RoleUser)

		recorder := serveMemberRequest(handler, http.MethodPatch, "/boards/7/members/"+memberID.String(),
			`{"role":"viewer"}`, "http://localhost:8080")
		if recorder.Code != http.StatusOK {
			t.Fatalf("status = %d: %s", recorder.Code, recorder.Body.String())
		}
		if service.userID != memberID || service.role != task.BoardRoleViewer {
			t.Errorf("user = %s, role = %q", service.userID, service.role)
		}
	})

	t.Run("remove", func(t *testing.T) {
		handler, service, _ := newMemberTestHandler(t, identity.RoleUser)

		recorder := serveMemberRequest(handler, http.MethodDelete, "/boards/7/members/"+memberID.String(), "", "http://localhost:8080")
		if recorder.Code != http.StatusNoContent {
			t.Fatalf("status = %d: %s", recorder.Code, recorder.Body.String())
		}
		if service.userID != memberID {
			t.Errorf("user = %s, want %s", service.userID, memberID)
		}
	})
}

func TestBoardMemberRoutesRejectInvalidRequests(t *testing.T) {
	tests := []struct {
		name, method, path, body, origin string
		want                             int
	}{
		{"bad board ID", http.MethodGet, "/boards/abc/members", "", "", http.StatusBadRequest},
		{"bad user ID", http.MethodDelete, "/boards/7/members/not-a-uuid", "", "http://localhost:8080", http.StatusBadRequest},
		{"missing email", http.MethodPost, "/boards/7/members", `{"role":"viewer"}`, "http://localhost:8080", http.StatusBadRequest},
		{"unknown field", http.MethodPost, "/boards/7/members", `{"email":"a@example.com","user_id":"x"}`, "http://localhost:8080", http.StatusBadRequest},
		{"foreign origin", http.MethodPost, "/boards/7/members", `{"email":"a@example.com","role":"viewer"}`, "https://attacker.example", http.StatusForbidden},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			handler, service, _ := newMemberTestHandler(t, identity.RoleUser)

			recorder := serveMemberRequest(handler, test.method, test.path, test.body, test.origin)
			if recorder.Code != test.want {
				t.Fatalf("status = %d, want %d: %s", recorder.Code, test.want, recorder.Body.String())
			}
			if service.calls != 0 {
				t.Error("member service must not be called for an invalid request")
			}
		})
	}
}

func TestBoardMemberRoutesMapServiceErrors(t *testing.T) {
	tests := []struct {
		err  error
		want int
	}{
		{task.ErrBoardNotFound, http.StatusNotFound},
		{task.ErrForbidden, http.StatusForbidden},
		{task.ErrUserNotFound, http.StatusNotFound},
		{task.ErrMemberNotFound, http.StatusNotFound},
		{task.ErrMemberExists, http.StatusConflict},
		{task.ErrInvalidBoardRole, http.StatusBadRequest},
		{errors.New("database unavailable"), http.StatusInternalServerError},
	}

	for _, test := range tests {
		t.Run(test.err.Error(), func(t *testing.T) {
			handler, service, _ := newMemberTestHandler(t, identity.RoleUser)
			service.err = test.err

			recorder := serveMemberRequest(handler, http.MethodPost, "/boards/7/members",
				`{"email":"a@example.com","role":"viewer"}`, "http://localhost:8080")
			if recorder.Code != test.want {
				t.Fatalf("status = %d, want %d: %s", recorder.Code, test.want, recorder.Body.String())
			}
		})
	}
}

func TestBoardResponseReportsRole(t *testing.T) {
	if role := newBoardResponse(&task.Board{Role: task.BoardRoleViewer}).Role; role != task.BoardRoleViewer {
		t.Errorf("member role = %q, want viewer", role)
	}
	if role := newBoardResponse(&task.Board{}).Role; role != boardAdminRole {
		t.Errorf("role without membership = %q, want %q", role, boardAdminRole)
	}
}
