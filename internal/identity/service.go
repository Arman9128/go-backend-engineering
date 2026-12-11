package identity

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

const (
	minPasswordLength = 12
	maxPasswordLength = 128
	maxEmailLength    = 320
	maxNameLength     = 120
)

var (
	dummyPasswordHashOnce sync.Once
	dummyPasswordHash     string
	dummyPasswordHashErr  error
)

type Service struct {
	repository Repository
	now        func() time.Time
	hasher     *passwordHasher
}

func NewService(repository Repository) *Service {
	dummyPasswordHashOnce.Do(func() {
		dummyPasswordHash, dummyPasswordHashErr = HashPassword(
			"dummy-password-used-only-for-timing-protection",
		)
	})

	return &Service{
		repository: repository,
		now:        time.Now,
		hasher:     newPasswordHasher(0, defaultHashWait),
	}
}

func (s *Service) Register(
	ctx context.Context,
	email string,
	name string,
	password string,
) (AuthResult, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	name = strings.TrimSpace(name)

	if err := validateRegistration(email, name, password); err != nil {
		return AuthResult{}, fmt.Errorf("%w: %v", ErrInvalidRegistration, err)
	}

	passwordHash, err := s.hashPassword(ctx, password)
	if err != nil {
		return AuthResult{}, fmt.Errorf("hash registration password: %w", err)
	}

	now := s.now().UTC()

	user := User{
		ID:           uuid.New(),
		Role:         RoleUser,
		Email:        email,
		Name:         name,
		PasswordHash: passwordHash,
		CreatedAt:    now,
		UpdatedAt:    now,
	}

	session, token, err := NewSession(user.ID, now)
	if err != nil {
		return AuthResult{}, err
	}

	if err := s.repository.CreateUserAndSession(ctx, user, session); err != nil {
		return AuthResult{}, fmt.Errorf("create user and session: %w", err)
	}

	return AuthResult{
		User:      user,
		Token:     token,
		ExpiresAt: session.ExpiresAt,
	}, nil
}

func (s *Service) Login(
	ctx context.Context,
	email string,
	password string,
) (AuthResult, error) {
	email = strings.ToLower(strings.TrimSpace(email))

	if email == "" || len(email) > maxEmailLength || password == "" || len(password) > maxPasswordLength {
		return AuthResult{}, ErrInvalidCredentials
	}

	user, err := s.repository.GetUserByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, ErrUserNotFound) {
			if dummyPasswordHashErr != nil {
				return AuthResult{}, fmt.Errorf(
					"initialize dummy password hash: %w",
					dummyPasswordHashErr,
				)
			}

			if _, verifyErr := s.verifyPassword(ctx, password, dummyPasswordHash); verifyErr != nil {
				return AuthResult{}, fmt.Errorf(
					"verify dummy login password: %w",
					verifyErr,
				)
			}

			return AuthResult{}, ErrInvalidCredentials
		}

		return AuthResult{}, fmt.Errorf("get user by email: %w", err)
	}

	if user.PasswordHash == "" {
		return AuthResult{}, ErrInvalidCredentials
	}

	valid, err := s.verifyPassword(ctx, password, user.PasswordHash)
	if err != nil {
		return AuthResult{}, fmt.Errorf("verify login password: %w", err)
	}

	if !valid {
		return AuthResult{}, ErrInvalidCredentials
	}

	now := s.now().UTC()

	session, token, err := NewSession(user.ID, now)
	if err != nil {
		return AuthResult{}, err
	}

	if err := s.repository.CreateSession(ctx, session); err != nil {
		return AuthResult{}, fmt.Errorf("create login session: %w", err)
	}

	return AuthResult{
		User:      user,
		Token:     token,
		ExpiresAt: session.ExpiresAt,
	}, nil
}

func (s *Service) Authenticate(
	ctx context.Context,
	token string,
) (User, error) {
	tokenHash, err := HashSessionToken(token)
	if err != nil {
		return User{}, err
	}

	user, err := s.repository.GetUserBySessionTokenHash(ctx, tokenHash)
	if err != nil {
		if errors.Is(err, ErrUserNotFound) {
			return User{}, ErrInvalidSession
		}

		return User{}, fmt.Errorf("get user by session: %w", err)
	}

	return user, nil
}

func (s *Service) Logout(ctx context.Context, token string) error {
	tokenHash, err := HashSessionToken(token)
	if err != nil {
		return err
	}

	if err := s.repository.RevokeSession(ctx, tokenHash); err != nil {
		return fmt.Errorf("revoke session: %w", err)
	}

	return nil
}

func validateRegistration(email, name, password string) error {
	if email == "" || len(email) > maxEmailLength {
		return fmt.Errorf("email must contain between 1 and %d bytes", maxEmailLength)
	}

	parsedEmail, err := mail.ParseAddress(email)
	if err != nil || parsedEmail.Address != email {
		return fmt.Errorf("invalid email address")
	}

	if name == "" || utf8.RuneCountInString(name) > maxNameLength {
		return fmt.Errorf("name must contain between 1 and %d characters", maxNameLength)
	}

	if len(password) < minPasswordLength || len(password) > maxPasswordLength {
		return fmt.Errorf(
			"password must contain between %d and %d bytes",
			minPasswordLength,
			maxPasswordLength,
		)
	}

	return nil
}
