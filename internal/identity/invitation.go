package identity

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

const invitationTokenLength = 32

var (
	// ErrInvitationNotFound covers unknown, expired and already accepted
	// invitations alike, so a token reveals nothing about others.
	ErrInvitationNotFound = errors.New("invitation not found or expired")
)

// NewInvitationToken returns a random token for an invitation link and the
// hash to store; only the hash is kept, like session tokens.
func NewInvitationToken() (token string, hash []byte, err error) {
	tokenBytes := make([]byte, invitationTokenLength)
	if _, err := rand.Read(tokenBytes); err != nil {
		return "", nil, fmt.Errorf("generate invitation token: %w", err)
	}
	sum := sha256.Sum256(tokenBytes)
	return base64.RawURLEncoding.EncodeToString(tokenBytes), sum[:], nil
}

// HashInvitationToken hashes a token from an invitation link.
func HashInvitationToken(token string) ([]byte, error) {
	tokenBytes, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(tokenBytes) != invitationTokenLength {
		return nil, ErrInvitationNotFound
	}
	sum := sha256.Sum256(tokenBytes)
	return sum[:], nil
}

// Invitation is a pending invitation to join a board, as its link shows it.
type Invitation struct {
	ID          int64
	BoardID     int64
	BoardName   string
	Email       string
	Role        string
	InviterName string
	ExpiresAt   time.Time
}

// InvitationRepository reads invitations and accepts them by creating the
// invited user's account.
type InvitationRepository interface {
	// GetPendingInvitation returns the invitation if it is neither
	// accepted nor expired at now.
	GetPendingInvitation(ctx context.Context, tokenHash []byte, now time.Time) (Invitation, error)
	// AcceptInvitation creates the user with a default board and a session
	// and adds them to the invitation's board, in one transaction. It
	// returns ErrInvitationNotFound if the invitation is no longer pending
	// and ErrEmailAlreadyUsed if the email was registered meanwhile.
	AcceptInvitation(ctx context.Context, tokenHash []byte, user User, session Session) (Invitation, error)
}

func (s *Service) invitationRepository() (InvitationRepository, error) {
	repository, ok := s.repository.(InvitationRepository)
	if !ok {
		return nil, errors.New("identity repository does not support invitations")
	}
	return repository, nil
}

// GetInvitation returns the pending invitation of a link's token.
func (s *Service) GetInvitation(ctx context.Context, token string) (Invitation, error) {
	repository, err := s.invitationRepository()
	if err != nil {
		return Invitation{}, err
	}
	tokenHash, err := HashInvitationToken(token)
	if err != nil {
		return Invitation{}, err
	}
	return repository.GetPendingInvitation(ctx, tokenHash, s.now().UTC())
}

// AcceptInvitation registers the invited person with the invitation's
// email, which the link proves they read, and signs them in. They become
// an ordinary user and a member of the board with the invited role.
func (s *Service) AcceptInvitation(ctx context.Context, token, name, password string) (AuthResult, Invitation, error) {
	repository, err := s.invitationRepository()
	if err != nil {
		return AuthResult{}, Invitation{}, err
	}
	tokenHash, err := HashInvitationToken(token)
	if err != nil {
		return AuthResult{}, Invitation{}, err
	}

	now := s.now().UTC()
	invitation, err := repository.GetPendingInvitation(ctx, tokenHash, now)
	if err != nil {
		return AuthResult{}, Invitation{}, err
	}

	email := strings.ToLower(strings.TrimSpace(invitation.Email))
	name = strings.TrimSpace(name)
	if err := validateRegistration(email, name, password); err != nil {
		return AuthResult{}, Invitation{}, fmt.Errorf("%w: %v", ErrInvalidRegistration, err)
	}

	passwordHash, err := s.hashPassword(ctx, password)
	if err != nil {
		return AuthResult{}, Invitation{}, fmt.Errorf("hash invitation password: %w", err)
	}

	verifiedAt := now
	user := User{
		ID:              uuid.New(),
		Role:            RoleUser,
		Email:           email,
		Name:            name,
		PasswordHash:    passwordHash,
		EmailVerifiedAt: &verifiedAt,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	session, sessionToken, err := NewSession(user.ID, now)
	if err != nil {
		return AuthResult{}, Invitation{}, err
	}

	accepted, err := repository.AcceptInvitation(ctx, tokenHash, user, session)
	if err != nil {
		return AuthResult{}, Invitation{}, err
	}
	return AuthResult{User: user, Token: sessionToken, ExpiresAt: session.ExpiresAt}, accepted, nil
}
