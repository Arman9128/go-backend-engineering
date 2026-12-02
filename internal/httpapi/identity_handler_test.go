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

	"github.com/google/uuid"

	"github.com/Arman9128/go-backend-engineering/internal/identity"
)

type mockIdentityService struct {
	authResult        identity.AuthResult
	user              identity.User
	registerErr       error
	loginErr          error
	authenticateErr   error
	logoutErr         error
	registerCalls     int
	loginCalls        int
	authenticateCalls int
	logoutCalls       int
	receivedToken     string
}

func (m *mockIdentityService) Register(
	ctx context.Context,
	email, name, password string,
) (identity.AuthResult, error) {
	m.registerCalls++
	return m.authResult, m.registerErr
}

func (m *mockIdentityService) Login(
	ctx context.Context,
	email, password string,
) (identity.AuthResult, error) {
	m.loginCalls++
	return m.authResult, m.loginErr
}

func (m *mockIdentityService) Authenticate(
	ctx context.Context,
	token string,
) (identity.User, error) {
	m.authenticateCalls++
	m.receivedToken = token
	return m.user, m.authenticateErr
}

func (m *mockIdentityService) Logout(ctx context.Context, token string) error {
	m.logoutCalls++
	m.receivedToken = token
	return m.logoutErr
}

func newMockIdentityService() *mockIdentityService {
	user := identity.User{
		ID:           uuid.New(),
		Email:        "user@example.com",
		Name:         "Test User",
		PasswordHash: "sensitive-password-hash",
	}

	return &mockIdentityService{
		user: user,
		authResult: identity.AuthResult{
			User:      user,
			Token:     "test-session-token",
			ExpiresAt: time.Now().Add(24 * time.Hour).UTC(),
		},
	}
}

func TestIdentityRegister(t *testing.T) {
	service := newMockIdentityService()
	handler := NewIdentityHandler(service, true)

	request := httptest.NewRequest(
		http.MethodPost,
		"/auth/register",
		strings.NewReader(`{
			"email":"user@example.com",
			"name":"Test User",
			"password":"strong-password"
		}`),
	)
	recorder := httptest.NewRecorder()

	handler.Routes().ServeHTTP(recorder, request)

	if recorder.Code != http.StatusCreated {
		t.Fatalf("expected status 201, got %d: %s", recorder.Code, recorder.Body.String())
	}

	if service.registerCalls != 1 {
		t.Fatalf("expected 1 register call, got %d", service.registerCalls)
	}

	cookies := recorder.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("expected 1 cookie, got %d", len(cookies))
	}

	cookie := cookies[0]
	if cookie.Name != sessionCookieName {
		t.Errorf("expected cookie name %q, got %q", sessionCookieName, cookie.Name)
	}
	if cookie.Value != service.authResult.Token {
		t.Errorf("unexpected session cookie value")
	}
	if !cookie.HttpOnly {
		t.Error("session cookie must be HttpOnly")
	}
	if !cookie.Secure {
		t.Error("session cookie must be Secure when configured")
	}
	if cookie.SameSite != http.SameSiteLaxMode {
		t.Errorf("expected SameSite=Lax, got %v", cookie.SameSite)
	}

	body := recorder.Body.String()
	if strings.Contains(body, service.authResult.Token) {
		t.Error("session token must not appear in JSON response")
	}
	if strings.Contains(body, service.user.PasswordHash) {
		t.Error("password hash must not appear in JSON response")
	}

	var response identityAuthResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}

	if response.User.ID != service.user.ID.String() {
		t.Errorf("unexpected user ID: %q", response.User.ID)
	}
	if response.User.Email != service.user.Email {
		t.Errorf("unexpected email: %q", response.User.Email)
	}
}

func TestIdentityRegisterInvalidData(t *testing.T) {
	service := newMockIdentityService()
	service.registerErr = identity.ErrInvalidRegistration
	handler := NewIdentityHandler(service, false)

	request := httptest.NewRequest(
		http.MethodPost,
		"/auth/register",
		strings.NewReader(`{"email":"invalid"}`),
	)
	recorder := httptest.NewRecorder()

	handler.Routes().ServeHTTP(recorder, request)

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("expected status 400, got %d", recorder.Code)
	}
}

func TestIdentityRegisterInternalError(t *testing.T) {
	service := newMockIdentityService()
	service.registerErr = errors.New("database email connection failed")
	handler := NewIdentityHandler(service, false)

	request := httptest.NewRequest(
		http.MethodPost,
		"/auth/register",
		strings.NewReader(`{"email":"user@example.com","name":"Test User","password":"strong-password"}`),
	)
	recorder := httptest.NewRecorder()

	handler.Routes().ServeHTTP(recorder, request)

	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("expected status 500, got %d", recorder.Code)
	}
}

func TestIdentityRegisterDuplicateEmail(t *testing.T) {
	service := newMockIdentityService()
	service.registerErr = identity.ErrEmailAlreadyUsed
	handler := NewIdentityHandler(service, false)

	request := httptest.NewRequest(
		http.MethodPost,
		"/auth/register",
		strings.NewReader(`{
			"email":"user@example.com",
			"name":"Test User",
			"password":"strong-password"
		}`),
	)
	recorder := httptest.NewRecorder()

	handler.Routes().ServeHTTP(recorder, request)

	if recorder.Code != http.StatusConflict {
		t.Errorf("expected status 409, got %d", recorder.Code)
	}
}

func TestIdentityLogin(t *testing.T) {
	service := newMockIdentityService()
	handler := NewIdentityHandler(service, false)

	request := httptest.NewRequest(
		http.MethodPost,
		"/auth/login",
		strings.NewReader(`{
			"email":"user@example.com",
			"password":"strong-password"
		}`),
	)
	recorder := httptest.NewRecorder()

	handler.Routes().ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", recorder.Code, recorder.Body.String())
	}

	if service.loginCalls != 1 {
		t.Errorf("expected 1 login call, got %d", service.loginCalls)
	}

	cookie := recorder.Result().Cookies()
	if len(cookie) != 1 || cookie[0].Value != service.authResult.Token {
		t.Error("expected session cookie to be set")
	}
	if cookie[0].Secure {
		t.Error("cookie must not be Secure when disabled in configuration")
	}
}

func TestIdentityLoginInvalidCredentials(t *testing.T) {
	service := newMockIdentityService()
	service.loginErr = identity.ErrInvalidCredentials
	handler := NewIdentityHandler(service, false)

	request := httptest.NewRequest(
		http.MethodPost,
		"/auth/login",
		strings.NewReader(`{
			"email":"user@example.com",
			"password":"wrong-password"
		}`),
	)
	recorder := httptest.NewRecorder()

	handler.Routes().ServeHTTP(recorder, request)

	if recorder.Code != http.StatusUnauthorized {
		t.Errorf("expected status 401, got %d", recorder.Code)
	}
}

func TestIdentityMe(t *testing.T) {
	service := newMockIdentityService()
	handler := NewIdentityHandler(service, false)

	request := httptest.NewRequest(http.MethodGet, "/auth/me", nil)
	request.AddCookie(&http.Cookie{
		Name:  sessionCookieName,
		Value: "valid-session-token",
	})
	recorder := httptest.NewRecorder()

	handler.Routes().ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", recorder.Code, recorder.Body.String())
	}

	if service.authenticateCalls != 1 {
		t.Errorf("expected 1 authenticate call, got %d", service.authenticateCalls)
	}
	if service.receivedToken != "valid-session-token" {
		t.Errorf("unexpected token passed to service: %q", service.receivedToken)
	}

	if strings.Contains(recorder.Body.String(), service.user.PasswordHash) {
		t.Error("password hash must not appear in JSON response")
	}
}

func TestIdentityMeWithoutCookie(t *testing.T) {
	service := newMockIdentityService()
	handler := NewIdentityHandler(service, false)

	request := httptest.NewRequest(http.MethodGet, "/auth/me", nil)
	recorder := httptest.NewRecorder()

	handler.Routes().ServeHTTP(recorder, request)

	if recorder.Code != http.StatusUnauthorized {
		t.Errorf("expected status 401, got %d", recorder.Code)
	}
	if service.authenticateCalls != 0 {
		t.Errorf("service should not be called, got %d calls", service.authenticateCalls)
	}
}

func TestIdentityMeInvalidSession(t *testing.T) {
	service := newMockIdentityService()
	service.authenticateErr = identity.ErrInvalidSession
	handler := NewIdentityHandler(service, false)

	request := httptest.NewRequest(http.MethodGet, "/auth/me", nil)
	request.AddCookie(&http.Cookie{
		Name:  sessionCookieName,
		Value: "expired-session-token",
	})
	recorder := httptest.NewRecorder()

	handler.Routes().ServeHTTP(recorder, request)

	if recorder.Code != http.StatusUnauthorized {
		t.Errorf("expected status 401, got %d", recorder.Code)
	}

	cookies := recorder.Result().Cookies()
	if len(cookies) != 1 || cookies[0].MaxAge != -1 {
		t.Error("expected invalid session cookie to be cleared")
	}
}

func TestIdentityLogout(t *testing.T) {
	service := newMockIdentityService()
	handler := NewIdentityHandler(service, false)

	request := httptest.NewRequest(http.MethodPost, "/auth/logout", nil)
	request.AddCookie(&http.Cookie{
		Name:  sessionCookieName,
		Value: "valid-session-token",
	})
	recorder := httptest.NewRecorder()

	handler.Routes().ServeHTTP(recorder, request)

	if recorder.Code != http.StatusNoContent {
		t.Errorf("expected status 204, got %d", recorder.Code)
	}
	if service.logoutCalls != 1 {
		t.Errorf("expected 1 logout call, got %d", service.logoutCalls)
	}
	if service.receivedToken != "valid-session-token" {
		t.Errorf("unexpected token passed to service: %q", service.receivedToken)
	}

	cookies := recorder.Result().Cookies()
	if len(cookies) != 1 || cookies[0].MaxAge != -1 {
		t.Error("expected session cookie to be cleared")
	}
}

func TestIdentityLogoutWithoutCookie(t *testing.T) {
	service := newMockIdentityService()
	handler := NewIdentityHandler(service, false)

	request := httptest.NewRequest(http.MethodPost, "/auth/logout", nil)
	recorder := httptest.NewRecorder()

	handler.Routes().ServeHTTP(recorder, request)

	if recorder.Code != http.StatusNoContent {
		t.Errorf("expected status 204, got %d", recorder.Code)
	}
	if service.logoutCalls != 0 {
		t.Errorf("service should not be called, got %d calls", service.logoutCalls)
	}
}

func TestIdentityInvalidJSON(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{name: "malformed JSON", body: `{"email":`},
		{name: "unknown field", body: `{"email":"user@example.com","password":"secret","extra":true}`},
		{name: "multiple JSON values", body: `{"email":"user@example.com","password":"secret"} {}`},
		{name: "JSON array", body: `[]`},
		{name: "JSON null", body: `null`},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			service := newMockIdentityService()
			handler := NewIdentityHandler(service, false)

			request := httptest.NewRequest(
				http.MethodPost,
				"/auth/login",
				strings.NewReader(test.body),
			)
			recorder := httptest.NewRecorder()

			handler.Routes().ServeHTTP(recorder, request)

			if recorder.Code != http.StatusBadRequest {
				t.Errorf("expected status 400, got %d", recorder.Code)
			}
			if service.loginCalls != 0 {
				t.Errorf("service should not be called, got %d calls", service.loginCalls)
			}
		})
	}
}

func TestRequireAuthentication(t *testing.T) {
	service := newMockIdentityService()
	handler := NewIdentityHandler(service, false)

	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, ok := AuthenticatedUser(r.Context())
		if !ok {
			t.Error("expected authenticated user in request context")
			w.WriteHeader(http.StatusInternalServerError)
			return
		}

		if user.ID != service.user.ID {
			t.Errorf("unexpected user in context: %s", user.ID)
		}

		w.WriteHeader(http.StatusNoContent)
	})

	protected := handler.RequireAuthentication(next)

	request := httptest.NewRequest(http.MethodGet, "/protected", nil)
	request.AddCookie(&http.Cookie{
		Name:  sessionCookieName,
		Value: "valid-session-token",
	})
	recorder := httptest.NewRecorder()

	protected.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusNoContent {
		t.Errorf("expected status 204, got %d", recorder.Code)
	}
}

func TestRequireAuthenticationWithoutCookie(t *testing.T) {
	service := newMockIdentityService()
	handler := NewIdentityHandler(service, false)

	protected := handler.RequireAuthentication(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("protected handler must not be called")
	}))

	request := httptest.NewRequest(http.MethodGet, "/protected", nil)
	recorder := httptest.NewRecorder()

	protected.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusUnauthorized {
		t.Errorf("expected status 401, got %d", recorder.Code)
	}
	if service.authenticateCalls != 0 {
		t.Errorf("service should not be called, got %d calls", service.authenticateCalls)
	}
}

func TestRequireAuthenticationInternalError(t *testing.T) {
	service := newMockIdentityService()
	service.authenticateErr = errors.New("database unavailable")
	handler := NewIdentityHandler(service, false)

	protected := handler.RequireAuthentication(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("protected handler must not be called")
	}))

	request := httptest.NewRequest(http.MethodGet, "/protected", nil)
	request.AddCookie(&http.Cookie{
		Name:  sessionCookieName,
		Value: "valid-session-token",
	})
	recorder := httptest.NewRecorder()

	protected.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusInternalServerError {
		t.Errorf("expected status 500, got %d", recorder.Code)
	}
}
