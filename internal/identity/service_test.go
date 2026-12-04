package identity

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

type mockRepository struct {
	users    map[string]User
	sessions map[string]User

	createdUser    User
	createdSession Session
	revokedHash    []byte

	createUserAndSessionErr error
	createSessionErr        error
	getUserByEmailErr       error
	getUserByEmailCalls     int
	getUserBySessionErr     error
	revokeSessionErr        error
}

func newMockRepository() *mockRepository {
	return &mockRepository{
		users:    make(map[string]User),
		sessions: make(map[string]User),
	}
}

func (m *mockRepository) CreateUserAndSession(
	_ context.Context,
	user User,
	session Session,
) error {
	if m.createUserAndSessionErr != nil {
		return m.createUserAndSessionErr
	}

	m.users[user.Email] = user
	m.sessions[string(session.TokenHash)] = user
	m.createdUser = user
	m.createdSession = session

	return nil
}

func (m *mockRepository) GetUserByEmail(
	_ context.Context,
	email string,
) (User, error) {
	m.getUserByEmailCalls++
	if m.getUserByEmailErr != nil {
		return User{}, m.getUserByEmailErr
	}

	user, exists := m.users[email]
	if !exists {
		return User{}, ErrUserNotFound
	}

	return user, nil
}

func (m *mockRepository) CreateSession(
	_ context.Context,
	session Session,
) error {
	if m.createSessionErr != nil {
		return m.createSessionErr
	}

	for _, user := range m.users {
		if user.ID == session.UserID {
			m.sessions[string(session.TokenHash)] = user
			m.createdSession = session
			return nil
		}
	}

	return ErrUserNotFound
}

func (m *mockRepository) GetUserBySessionTokenHash(
	_ context.Context,
	tokenHash []byte,
) (User, error) {
	if m.getUserBySessionErr != nil {
		return User{}, m.getUserBySessionErr
	}

	user, exists := m.sessions[string(tokenHash)]
	if !exists {
		return User{}, ErrUserNotFound
	}

	return user, nil
}

func (m *mockRepository) RevokeSession(
	_ context.Context,
	tokenHash []byte,
) error {
	if m.revokeSessionErr != nil {
		return m.revokeSessionErr
	}

	m.revokedHash = append([]byte(nil), tokenHash...)
	delete(m.sessions, string(tokenHash))

	return nil
}

func TestServiceRegister(t *testing.T) {
	repository := newMockRepository()
	service := NewService(repository)

	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	service.now = func() time.Time {
		return now
	}

	result, err := service.Register(
		context.Background(),
		"  USER@Example.COM  ",
		"  Test User  ",
		"correct-horse-battery",
	)
	if err != nil {
		t.Fatalf("register user: %v", err)
	}

	if result.User.ID == uuid.Nil {
		t.Fatal("user ID must not be empty")
	}

	if result.User.Role != RoleUser {
		t.Fatalf("user role = %q, want %q", result.User.Role, RoleUser)
	}

	if result.User.Email != "user@example.com" {
		t.Fatalf("email = %q, want user@example.com", result.User.Email)
	}

	if result.User.Name != "Test User" {
		t.Fatalf("name = %q, want Test User", result.User.Name)
	}

	if result.User.PasswordHash == "" {
		t.Fatal("password hash must not be empty")
	}

	if result.User.PasswordHash == "correct-horse-battery" {
		t.Fatal("plain-text password must not be stored")
	}

	if !result.ExpiresAt.Equal(now.Add(sessionDuration)) {
		t.Fatalf("expiration = %v, want %v", result.ExpiresAt, now.Add(sessionDuration))
	}

	if repository.createdUser.ID != result.User.ID {
		t.Fatal("repository did not receive the registered user")
	}

	if repository.createdUser.Role != RoleUser {
		t.Fatalf("repository user role = %q, want %q", repository.createdUser.Role, RoleUser)
	}

	if repository.createdSession.UserID != result.User.ID {
		t.Fatal("session is not associated with the registered user")
	}

	if len(repository.createdSession.TokenHash) != 32 {
		t.Fatalf("session token hash length = %d, want 32", len(repository.createdSession.TokenHash))
	}

	if result.Token == "" {
		t.Fatal("session token must not be empty")
	}
}

func TestServiceRegisterRejectsInvalidInput(t *testing.T) {
	tests := []struct {
		name     string
		email    string
		username string
		password string
	}{
		{
			name:     "empty email",
			username: "Test User",
			password: "correct-horse-battery",
		},
		{
			name:     "invalid email",
			email:    "not-an-email",
			username: "Test User",
			password: "correct-horse-battery",
		},
		{
			name:     "empty name",
			email:    "user@example.com",
			password: "correct-horse-battery",
		},
		{
			name:     "short password",
			email:    "user@example.com",
			username: "Test User",
			password: "short",
		},
		{
			name:     "long password",
			email:    "user@example.com",
			username: "Test User",
			password: string(make([]byte, maxPasswordLength+1)),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			service := NewService(newMockRepository())

			_, err := service.Register(
				context.Background(),
				tt.email,
				tt.username,
				tt.password,
			)
			if err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func TestServiceRegisterReturnsRepositoryError(t *testing.T) {
	repository := newMockRepository()
	repository.createUserAndSessionErr = ErrEmailAlreadyUsed

	service := NewService(repository)

	_, err := service.Register(
		context.Background(),
		"user@example.com",
		"Test User",
		"correct-horse-battery",
	)
	if !errors.Is(err, ErrEmailAlreadyUsed) {
		t.Fatalf("error = %v, want ErrEmailAlreadyUsed", err)
	}
}

func TestServiceLogin(t *testing.T) {
	repository := newMockRepository()
	service := NewService(repository)

	registered, err := service.Register(
		context.Background(),
		"user@example.com",
		"Test User",
		"correct-horse-battery",
	)
	if err != nil {
		t.Fatalf("register user: %v", err)
	}

	loginResult, err := service.Login(
		context.Background(),
		" USER@EXAMPLE.COM ",
		"correct-horse-battery",
	)
	if err != nil {
		t.Fatalf("login: %v", err)
	}

	if loginResult.User.ID != registered.User.ID {
		t.Fatal("login returned a different user")
	}

	if loginResult.Token == "" {
		t.Fatal("login session token must not be empty")
	}

	if loginResult.Token == registered.Token {
		t.Fatal("login should create a new session token")
	}
}

func TestServiceLoginRejectsInvalidCredentials(t *testing.T) {
	repository := newMockRepository()
	service := NewService(repository)

	_, err := service.Register(
		context.Background(),
		"user@example.com",
		"Test User",
		"correct-horse-battery",
	)
	if err != nil {
		t.Fatalf("register user: %v", err)
	}

	tests := []struct {
		name     string
		email    string
		password string
	}{
		{
			name:     "wrong password",
			email:    "user@example.com",
			password: "incorrect-password",
		},
		{
			name:     "unknown user",
			email:    "unknown@example.com",
			password: "correct-horse-battery",
		},
		{
			name:     "empty password",
			email:    "user@example.com",
			password: "",
		},
		{
			name:     "password exceeds maximum length",
			email:    "user@example.com",
			password: strings.Repeat("a", maxPasswordLength+1),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := service.Login(context.Background(), tt.email, tt.password)
			if !errors.Is(err, ErrInvalidCredentials) {
				t.Fatalf("error = %v, want ErrInvalidCredentials", err)
			}
		})
	}
}

func TestDummyPasswordHashIsValid(t *testing.T) {
	NewService(newMockRepository())

	if dummyPasswordHash == "" {
		t.Fatal("dummy password hash was not initialized")
	}

	valid, err := VerifyPassword("arbitrary-password", dummyPasswordHash)
	if err != nil {
		t.Fatalf("verify dummy password hash: %v", err)
	}
	if valid {
		t.Fatal("arbitrary password unexpectedly matched dummy hash")
	}
}

func TestServiceAuthenticateAndLogout(t *testing.T) {
	repository := newMockRepository()
	service := NewService(repository)

	registered, err := service.Register(
		context.Background(),
		"user@example.com",
		"Test User",
		"correct-horse-battery",
	)
	if err != nil {
		t.Fatalf("register user: %v", err)
	}

	user, err := service.Authenticate(context.Background(), registered.Token)
	if err != nil {
		t.Fatalf("authenticate: %v", err)
	}

	if user.ID != registered.User.ID {
		t.Fatal("authenticated user ID does not match")
	}

	if err := service.Logout(context.Background(), registered.Token); err != nil {
		t.Fatalf("logout: %v", err)
	}

	if len(repository.revokedHash) != 32 {
		t.Fatalf("revoked token hash length = %d, want 32", len(repository.revokedHash))
	}

	_, err = service.Authenticate(context.Background(), registered.Token)
	if !errors.Is(err, ErrInvalidSession) {
		t.Fatalf("error after logout = %v, want ErrInvalidSession", err)
	}
}

func TestServiceAuthenticateRejectsInvalidToken(t *testing.T) {
	service := NewService(newMockRepository())

	_, err := service.Authenticate(context.Background(), "invalid-token")
	if !errors.Is(err, ErrInvalidSession) {
		t.Fatalf("error = %v, want ErrInvalidSession", err)
	}
}

func TestServiceLoginRejectsOversizedPasswordBeforeRepositoryLookup(t *testing.T) {
	repository := newMockRepository()
	service := NewService(repository)

	_, err := service.Login(
		context.Background(),
		"user@example.com",
		strings.Repeat("a", maxPasswordLength+1),
	)
	if !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("error = %v, want ErrInvalidCredentials", err)
	}

	if repository.getUserByEmailCalls != 0 {
		t.Fatalf("GetUserByEmail calls = %d, want 0", repository.getUserByEmailCalls)
	}
}
