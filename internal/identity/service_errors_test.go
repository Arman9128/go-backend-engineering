package identity

import (
	"context"
	"errors"
	"testing"
)

// TestServiceLoginStorageFailures checks that repository failures surface
// as errors, not as wrong credentials, and that broken accounts cannot
// sign in.
func TestServiceLoginStorageFailures(t *testing.T) {
	errStorage := errors.New("storage down")
	const password = "correct-horse-battery"

	tests := []struct {
		name    string
		prepare func(*mockRepository)
		want    error
		// credentials means the error must read as wrong credentials.
		credentials bool
	}{
		{"lookup fails", func(r *mockRepository) { r.getUserByEmailErr = errStorage }, errStorage, false},
		{"account without password", func(r *mockRepository) {
			user := r.users["user@example.com"]
			user.PasswordHash = ""
			r.users["user@example.com"] = user
		}, ErrInvalidCredentials, true},
		{"corrupt password hash", func(r *mockRepository) {
			user := r.users["user@example.com"]
			user.PasswordHash = "$argon2id$garbage"
			r.users["user@example.com"] = user
		}, nil, false},
		{"session not stored", func(r *mockRepository) { r.createSessionErr = errStorage }, errStorage, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repository := newMockRepository()
			service := NewService(repository)
			if _, err := service.Register(context.Background(), "user@example.com", "Test User", password); err != nil {
				t.Fatalf("register: %v", err)
			}
			tt.prepare(repository)

			result, err := service.Login(context.Background(), "user@example.com", password)
			if err == nil || result.Token != "" {
				t.Fatalf("login = %+v, %v; want an error and no session", result, err)
			}
			if tt.want != nil && !errors.Is(err, tt.want) {
				t.Errorf("error = %v, want %v", err, tt.want)
			}
			if !tt.credentials && errors.Is(err, ErrInvalidCredentials) {
				t.Errorf("error = %v, want a failure rather than wrong credentials", err)
			}
		})
	}
}

func TestServiceSessionStorageFailures(t *testing.T) {
	errStorage := errors.New("storage down")
	repository := newMockRepository()
	service := NewService(repository)
	registered, err := service.Register(context.Background(), "user@example.com", "Test User", "correct-horse-battery")
	if err != nil {
		t.Fatalf("register: %v", err)
	}

	repository.getUserBySessionErr = errStorage
	if _, err := service.Authenticate(context.Background(), registered.Token); !errors.Is(err, errStorage) || errors.Is(err, ErrInvalidSession) {
		t.Errorf("authenticate error = %v, want the storage error, not an invalid session", err)
	}

	if err := service.Logout(context.Background(), "invalid-token"); !errors.Is(err, ErrInvalidSession) {
		t.Errorf("logout with a malformed token error = %v, want ErrInvalidSession", err)
	}
	if repository.revokedHash != nil {
		t.Error("a malformed token reached the repository")
	}

	repository.revokeSessionErr = errStorage
	if err := service.Logout(context.Background(), registered.Token); !errors.Is(err, errStorage) {
		t.Errorf("logout error = %v, want the storage error", err)
	}
}
