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
		Role:         identity.RoleUser,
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

func newTestIdentityHandler(service IdentityService, cookieSecure bool) *IdentityHandler {
	handler := NewIdentityHandler(service, cookieSecure)
	handler.SetAllowedOrigin("http://localhost:8080")
	handler.SetRateLimitStore(&mockRateLimitStore{
		count: 0,
		ttl:   time.Minute,
	})
	return handler
}

func newTestRequest(method, target string, body io.Reader) *http.Request {
	request := httptest.NewRequest(method, target, body)
	if method == http.MethodPost {
		request.Header.Set("Origin", "http://localhost:8080")
	}
	return request
}

func TestIdentityRegister(t *testing.T) {
	service := newMockIdentityService()
	handler := newTestIdentityHandler(service, true)

	request := newTestRequest(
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
	if cookie.Path != "/" {
		t.Errorf("expected cookie Path=/, got %q", cookie.Path)
	}
	if cookie.Expires.IsZero() {
		t.Error("session cookie must have an expiration time")
	}
	if cookie.MaxAge <= 0 {
		t.Errorf("expected positive cookie MaxAge, got %d", cookie.MaxAge)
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
	if response.User.Role != identity.RoleUser {
		t.Errorf("unexpected user role: %q, want %q", response.User.Role, identity.RoleUser)
	}
}

func TestIdentityRegisterInvalidData(t *testing.T) {
	service := newMockIdentityService()
	service.registerErr = identity.ErrInvalidRegistration
	handler := newTestIdentityHandler(service, false)

	request := newTestRequest(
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
	handler := newTestIdentityHandler(service, false)

	request := newTestRequest(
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
	handler := newTestIdentityHandler(service, false)

	request := newTestRequest(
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
	handler := newTestIdentityHandler(service, false)

	request := newTestRequest(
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

	cookies := recorder.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("expected 1 session cookie, got %d", len(cookies))
	}
	cookie := cookies[0]
	if cookie.Value != service.authResult.Token {
		t.Error("unexpected session cookie value")
	}
	if !cookie.HttpOnly {
		t.Error("session cookie must be HttpOnly")
	}
	if cookie.Secure {
		t.Error("cookie must not be Secure when disabled in configuration")
	}
	if cookie.Path != "/" {
		t.Errorf("expected cookie Path=/, got %q", cookie.Path)
	}
	if cookie.SameSite != http.SameSiteLaxMode {
		t.Errorf("expected SameSite=Lax, got %v", cookie.SameSite)
	}
}

func TestIdentityLoginInvalidCredentials(t *testing.T) {
	service := newMockIdentityService()
	service.loginErr = identity.ErrInvalidCredentials
	handler := newTestIdentityHandler(service, false)

	request := newTestRequest(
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

func TestIdentityLoginDoesNotRevealAccountExistence(t *testing.T) {
	tests := []struct {
		name  string
		email string
	}{
		{name: "wrong password", email: "user@example.com"},
		{name: "unknown email", email: "unknown@example.com"},
	}

	var expectedBody string

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			service := newMockIdentityService()
			service.loginErr = identity.ErrInvalidCredentials
			handler := newTestIdentityHandler(service, false)

			request := newTestRequest(
				http.MethodPost,
				"/auth/login",
				strings.NewReader(`{"email":"`+tt.email+`","password":"wrong-password"}`),
			)
			recorder := httptest.NewRecorder()

			handler.Routes().ServeHTTP(recorder, request)

			if recorder.Code != http.StatusUnauthorized {
				t.Fatalf("expected status 401, got %d", recorder.Code)
			}

			if len(recorder.Result().Cookies()) != 0 {
				t.Error("failed login must not set a session cookie")
			}

			if expectedBody == "" {
				expectedBody = recorder.Body.String()
			} else if recorder.Body.String() != expectedBody {
				t.Errorf("login responses differ and may reveal account existence:\nfirst: %s\ncurrent: %s",
					expectedBody, recorder.Body.String())
			}

			if !strings.Contains(recorder.Body.String(), "invalid email or password") {
				t.Errorf("unexpected login error response: %s", recorder.Body.String())
			}
		})
	}
}

func TestIdentityLoginHidesInternalError(t *testing.T) {
	service := newMockIdentityService()
	service.loginErr = errors.New("database connection password leaked")
	handler := newTestIdentityHandler(service, false)

	request := newTestRequest(
		http.MethodPost,
		"/auth/login",
		strings.NewReader(`{"email":"user@example.com","password":"password"}`),
	)
	recorder := httptest.NewRecorder()

	handler.Routes().ServeHTTP(recorder, request)

	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("expected status 500, got %d", recorder.Code)
	}

	if strings.Contains(recorder.Body.String(), "database connection password leaked") {
		t.Error("internal error details must not be exposed")
	}

	if !strings.Contains(recorder.Body.String(), "failed to log in") {
		t.Errorf("expected generic login error, got: %s", recorder.Body.String())
	}

	if len(recorder.Result().Cookies()) != 0 {
		t.Error("failed login must not set a session cookie")
	}
}

func TestIdentityMe(t *testing.T) {
	service := newMockIdentityService()
	handler := newTestIdentityHandler(service, false)

	request := newTestRequest(http.MethodGet, "/auth/me", nil)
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
	handler := newTestIdentityHandler(service, false)

	request := newTestRequest(http.MethodGet, "/auth/me", nil)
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
	handler := newTestIdentityHandler(service, false)

	request := newTestRequest(http.MethodGet, "/auth/me", nil)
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
	if len(cookies) != 1 {
		t.Fatalf("expected 1 clearing cookie, got %d", len(cookies))
	}
	cookie := cookies[0]
	if cookie.MaxAge != -1 {
		t.Errorf("expected MaxAge=-1, got %d", cookie.MaxAge)
	}
	if cookie.Value != "" || cookie.Path != "/" {
		t.Error("clearing cookie must have an empty value and Path=/")
	}
	if !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode {
		t.Error("clearing cookie must preserve HttpOnly and SameSite=Lax")
	}
}

func TestIdentityLogout(t *testing.T) {
	service := newMockIdentityService()
	handler := newTestIdentityHandler(service, false)

	request := newTestRequest(http.MethodPost, "/auth/logout", nil)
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
	if len(cookies) != 1 {
		t.Fatalf("expected 1 clearing cookie, got %d", len(cookies))
	}
	if cookies[0].MaxAge != -1 || cookies[0].Value != "" {
		t.Error("expected session cookie to be cleared")
	}
}

func TestIdentityLogoutWithoutCookie(t *testing.T) {
	service := newMockIdentityService()
	handler := newTestIdentityHandler(service, false)

	request := newTestRequest(http.MethodPost, "/auth/logout", nil)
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
			handler := newTestIdentityHandler(service, false)

			request := newTestRequest(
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
	handler := newTestIdentityHandler(service, false)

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

	request := newTestRequest(http.MethodGet, "/protected", nil)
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
	handler := newTestIdentityHandler(service, false)

	protected := handler.RequireAuthentication(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("protected handler must not be called")
	}))

	request := newTestRequest(http.MethodGet, "/protected", nil)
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
	handler := newTestIdentityHandler(service, false)

	protected := handler.RequireAuthentication(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("protected handler must not be called")
	}))

	request := newTestRequest(http.MethodGet, "/protected", nil)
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

func TestIdentityMutationsRejectInvalidOrigin(t *testing.T) {
	tests := []struct {
		name   string
		method string
		path   string
		origin string
		remove bool
	}{
		{name: "register foreign origin", method: http.MethodPost, path: "/auth/register", origin: "https://attacker.example"},
		{name: "register missing origin", method: http.MethodPost, path: "/auth/register", remove: true},
		{name: "login foreign origin", method: http.MethodPost, path: "/auth/login", origin: "https://attacker.example"},
		{name: "login missing origin", method: http.MethodPost, path: "/auth/login", remove: true},
		{name: "logout foreign origin", method: http.MethodPost, path: "/auth/logout", origin: "https://attacker.example"},
		{name: "logout missing origin", method: http.MethodPost, path: "/auth/logout", remove: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			service := newMockIdentityService()
			handler := newTestIdentityHandler(service, false)

			request := newTestRequest(tt.method, tt.path, nil)
			if tt.remove {
				request.Header.Del("Origin")
			} else {
				request.Header.Set("Origin", tt.origin)
			}
			if tt.path == "/auth/logout" {
				request.AddCookie(&http.Cookie{
					Name:  sessionCookieName,
					Value: "valid-session-token",
				})
			}

			recorder := httptest.NewRecorder()
			handler.Routes().ServeHTTP(recorder, request)

			if recorder.Code != http.StatusForbidden {
				t.Fatalf("expected status 403, got %d: %s", recorder.Code, recorder.Body.String())
			}
			if service.registerCalls != 0 || service.loginCalls != 0 || service.logoutCalls != 0 {
				t.Errorf(
					"identity service must not be called: register=%d login=%d logout=%d",
					service.registerCalls,
					service.loginCalls,
					service.logoutCalls,
				)
			}
		})
	}
}

func TestIdentityMutationsRejectDuplicateOrigin(t *testing.T) {
	for _, route := range []string{"/auth/register", "/auth/login", "/auth/logout"} {
		t.Run(route, func(t *testing.T) {
			service := newMockIdentityService()
			handler := newTestIdentityHandler(service, false)

			request := newTestRequest(http.MethodPost, route, nil)
			request.Header.Add("Origin", "https://attacker.example")
			if route == "/auth/logout" {
				request.AddCookie(&http.Cookie{
					Name:  sessionCookieName,
					Value: "valid-session-token",
				})
			}

			recorder := httptest.NewRecorder()
			handler.Routes().ServeHTTP(recorder, request)

			if recorder.Code != http.StatusForbidden {
				t.Fatalf("expected status 403, got %d: %s", recorder.Code, recorder.Body.String())
			}
			if service.registerCalls != 0 || service.loginCalls != 0 || service.logoutCalls != 0 {
				t.Errorf("identity service was called: register=%d login=%d logout=%d",
					service.registerCalls, service.loginCalls, service.logoutCalls)
			}
		})
	}
}

// TestIdentityBusyHashing checks that sign-in and registration answer 503
// with Retry-After when the server has no turn to hash the password.
func TestIdentityBusyHashing(t *testing.T) {
	for _, path := range []string{"/auth/login", "/auth/register"} {
		service := newMockIdentityService()
		service.loginErr = identity.ErrBusy
		service.registerErr = identity.ErrBusy
		handler := newTestIdentityHandler(service, false)

		request := newTestRequest(http.MethodPost, path, strings.NewReader(`{
			"email":"user@example.com",
			"name":"User",
			"password":"correct-horse-battery"
		}`))
		recorder := httptest.NewRecorder()
		handler.Routes().ServeHTTP(recorder, request)

		if recorder.Code != http.StatusServiceUnavailable || recorder.Header().Get("Retry-After") == "" {
			t.Errorf("%s: status %d, Retry-After %q; want 503 with Retry-After", path, recorder.Code, recorder.Header().Get("Retry-After"))
		}
	}
}
