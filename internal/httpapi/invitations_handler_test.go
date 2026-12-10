package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Arman9128/go-backend-engineering/internal/identity"
	"github.com/Arman9128/go-backend-engineering/internal/task"
)

var _ BoardInvitationService = (*task.Service)(nil)
var _ InvitationIdentityService = (*identity.Service)(nil)

type mockInvitationService struct {
	*mockBoardMemberService
	addition    task.MemberAddition
	addErr      error
	enabled     bool
	resendID    int64
	revokeID    int64
	invitations []task.BoardInvitation
}

func (m *mockInvitationService) AddBoardMemberOrInvite(_ context.Context, actor task.Actor, boardID int64, email, role string) (task.MemberAddition, error) {
	m.record(actor, boardID)
	m.email, m.role = email, role
	return m.addition, m.addErr
}

func (m *mockInvitationService) InvitationsEnabled() bool { return m.enabled }

func (m *mockInvitationService) ListBoardInvitations(_ context.Context, actor task.Actor, boardID int64) ([]task.BoardInvitation, error) {
	m.record(actor, boardID)
	return m.invitations, m.err
}

func (m *mockInvitationService) ResendBoardInvitation(_ context.Context, actor task.Actor, boardID, invitationID int64) (task.BoardInvitation, error) {
	m.record(actor, boardID)
	m.resendID = invitationID
	return task.BoardInvitation{ID: invitationID, Email: "new@example.com"}, m.err
}

func (m *mockInvitationService) RevokeBoardInvitation(_ context.Context, actor task.Actor, boardID, invitationID int64) error {
	m.record(actor, boardID)
	m.revokeID = invitationID
	return m.err
}

func newInvitationTestHandler(t *testing.T) (http.Handler, *mockInvitationService) {
	t.Helper()
	service := &mockInvitationService{
		mockBoardMemberService: &mockBoardMemberService{mockOwnedTaskService: newMockOwnedTaskService()},
		enabled:                true,
	}
	identityHandler := newTestIdentityHandler(newMockIdentityService(), false)
	return NewHandler(service, &mockHealthChecker{}).ProtectedRoutes(identityHandler), service
}

func TestAddBoardMemberInvites(t *testing.T) {
	expires := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)

	t.Run("an unknown email is invited with 202", func(t *testing.T) {
		handler, service := newInvitationTestHandler(t)
		service.addition = task.MemberAddition{Invitation: &task.BoardInvitation{ID: 4, Email: "new@example.com", Role: "viewer", ExpiresAt: expires}}
		recorder := serveMemberRequest(handler, http.MethodPost, "/boards/3/members", `{"email":"new@example.com","role":"viewer"}`, testOrigin)
		var response invitationEnvelope
		if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil || recorder.Code != http.StatusAccepted ||
			response.Invitation.ID != 4 || !response.Invitation.ExpiresAt.Equal(expires) || service.email != "new@example.com" {
			t.Fatalf("status = %d, response = %+v, %v", recorder.Code, response, err)
		}
	})

	t.Run("a registered user is added with 201", func(t *testing.T) {
		handler, service := newInvitationTestHandler(t)
		service.addition = task.MemberAddition{Member: &task.BoardMember{Email: "known@example.com", Role: "editor"}}
		recorder := serveMemberRequest(handler, http.MethodPost, "/boards/3/members", `{"email":"known@example.com","role":"editor"}`, testOrigin)
		if recorder.Code != http.StatusCreated || !strings.Contains(recorder.Body.String(), `"known@example.com"`) {
			t.Fatalf("status = %d: %s", recorder.Code, recorder.Body.String())
		}
	})

	t.Run("an unsent email is 502", func(t *testing.T) {
		handler, service := newInvitationTestHandler(t)
		service.addErr = task.ErrInvitationNotSent
		recorder := serveMemberRequest(handler, http.MethodPost, "/boards/3/members", `{"email":"new@example.com","role":"viewer"}`, testOrigin)
		if recorder.Code != http.StatusBadGateway {
			t.Fatalf("status = %d", recorder.Code)
		}
	})

	t.Run("without email the unknown user is 404 and says why", func(t *testing.T) {
		handler, service := newInvitationTestHandler(t)
		service.enabled = false
		service.addErr = task.ErrUserNotFound
		recorder := serveMemberRequest(handler, http.MethodPost, "/boards/3/members", `{"email":"new@example.com","role":"viewer"}`, testOrigin)
		if recorder.Code != http.StatusNotFound || !strings.Contains(recorder.Body.String(), "not configured") {
			t.Fatalf("status = %d: %s", recorder.Code, recorder.Body.String())
		}
	})
}

func TestBoardInvitationRoutes(t *testing.T) {
	handler, service := newInvitationTestHandler(t)
	service.invitations = []task.BoardInvitation{{ID: 4, Email: "new@example.com"}}

	recorder := serveMemberRequest(handler, http.MethodGet, "/boards/3/invitations", "", "")
	var list boardInvitationListResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &list); err != nil || recorder.Code != http.StatusOK ||
		len(list.Items) != 1 || !list.Enabled || service.boardID != 3 {
		t.Fatalf("list status = %d, response = %+v, %v", recorder.Code, list, err)
	}

	recorder = serveMemberRequest(handler, http.MethodPost, "/boards/3/invitations/4/resend", "", testOrigin)
	if recorder.Code != http.StatusOK || service.resendID != 4 {
		t.Fatalf("resend status = %d, id = %d", recorder.Code, service.resendID)
	}

	recorder = serveMemberRequest(handler, http.MethodDelete, "/boards/3/invitations/4", "", testOrigin)
	if recorder.Code != http.StatusNoContent || service.revokeID != 4 {
		t.Fatalf("revoke status = %d, id = %d", recorder.Code, service.revokeID)
	}

	recorder = serveMemberRequest(handler, http.MethodDelete, "/boards/3/invitations/x", "", testOrigin)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("bad id status = %d", recorder.Code)
	}

	service.err = task.ErrInvitationNotFound
	recorder = serveMemberRequest(handler, http.MethodDelete, "/boards/3/invitations/4", "", testOrigin)
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("missing status = %d", recorder.Code)
	}
}

type mockInvitationIdentity struct {
	*mockIdentityService
	invitation   identity.Invitation
	err          error
	acceptedName string
	token        string
}

func (m *mockInvitationIdentity) GetInvitation(_ context.Context, token string) (identity.Invitation, error) {
	m.token = token
	return m.invitation, m.err
}

func (m *mockInvitationIdentity) AcceptInvitation(_ context.Context, token, name, _ string) (identity.AuthResult, identity.Invitation, error) {
	m.token, m.acceptedName = token, name
	return m.authResult, m.invitation, m.err
}

func TestInvitationLinkRoutes(t *testing.T) {
	newHandler := func(err error) (http.Handler, *mockInvitationIdentity) {
		service := &mockInvitationIdentity{
			mockIdentityService: newMockIdentityService(),
			invitation:          identity.Invitation{BoardID: 9, BoardName: "Roadmap", Email: "new@example.com", Role: "viewer"},
			err:                 err,
		}
		return newTestIdentityHandler(service, false).Routes(), service
	}

	t.Run("details", func(t *testing.T) {
		handler, service := newHandler(nil)
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/auth/invitations/abc", nil))
		var response invitationDetailsResponse
		if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil || recorder.Code != http.StatusOK ||
			response.BoardName != "Roadmap" || service.token != "abc" {
			t.Fatalf("status = %d, response = %+v, %v", recorder.Code, response, err)
		}
	})

	t.Run("accept signs in", func(t *testing.T) {
		handler, service := newHandler(nil)
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, newTestRequest(http.MethodPost, "/auth/invitations/abc/accept",
			strings.NewReader(`{"name":"Anna","password":"a-long-enough-password"}`)))
		var response acceptInvitationResponse
		if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil || recorder.Code != http.StatusCreated ||
			response.BoardID != 9 || service.acceptedName != "Anna" {
			t.Fatalf("status = %d, response = %+v, %v", recorder.Code, response, err)
		}
		if cookie := recorder.Result().Cookies(); len(cookie) != 1 || cookie[0].Name != sessionCookieName || !cookie[0].HttpOnly {
			t.Fatalf("cookies = %+v", cookie)
		}
	})

	t.Run("accept needs the app origin", func(t *testing.T) {
		handler, service := newHandler(nil)
		request := httptest.NewRequest(http.MethodPost, "/auth/invitations/abc/accept", strings.NewReader(`{"name":"Anna","password":"x"}`))
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusForbidden || service.acceptedName != "" {
			t.Fatalf("status = %d", recorder.Code)
		}
	})

	for name, tc := range map[string]struct {
		err    error
		status int
	}{
		"spent link":       {identity.ErrInvitationNotFound, http.StatusNotFound},
		"email registered": {identity.ErrEmailAlreadyUsed, http.StatusConflict},
		"weak password":    {errors.Join(identity.ErrInvalidRegistration, errors.New("password too short")), http.StatusBadRequest},
		"database down":    {errors.New("boom"), http.StatusInternalServerError},
	} {
		t.Run(name, func(t *testing.T) {
			handler, _ := newHandler(tc.err)
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, newTestRequest(http.MethodPost, "/auth/invitations/abc/accept",
				strings.NewReader(`{"name":"Anna","password":"a-long-enough-password"}`)))
			if recorder.Code != tc.status || len(recorder.Result().Cookies()) != 0 {
				t.Fatalf("status = %d, want %d", recorder.Code, tc.status)
			}
		})
	}
}
