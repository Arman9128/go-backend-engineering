package identity

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// invitationMockRepository adds invitations to the user mock.
type invitationMockRepository struct {
	*mockRepository

	pending    map[string]Invitation
	getNow     time.Time
	accepted   User
	session    Session
	acceptHash []byte
	acceptErr  error
}

func newInvitationMockRepository() *invitationMockRepository {
	return &invitationMockRepository{mockRepository: newMockRepository(), pending: make(map[string]Invitation)}
}

func (m *invitationMockRepository) GetPendingInvitation(_ context.Context, tokenHash []byte, now time.Time) (Invitation, error) {
	m.getNow = now
	invitation, ok := m.pending[string(tokenHash)]
	if !ok || !now.Before(invitation.ExpiresAt) {
		return Invitation{}, ErrInvitationNotFound
	}
	return invitation, nil
}

func (m *invitationMockRepository) AcceptInvitation(_ context.Context, tokenHash []byte, user User, session Session) (Invitation, error) {
	if m.acceptErr != nil {
		return Invitation{}, m.acceptErr
	}
	m.acceptHash = tokenHash
	m.accepted = user
	m.session = session
	invitation := m.pending[string(tokenHash)]
	delete(m.pending, string(tokenHash))
	return invitation, nil
}

// invite stores a pending invitation and returns its link token.
func (m *invitationMockRepository) invite(t *testing.T, invitation Invitation) string {
	t.Helper()
	token, hash, err := NewInvitationToken()
	if err != nil {
		t.Fatalf("new invitation token: %v", err)
	}
	m.pending[string(hash)] = invitation
	return token
}

func TestInvitationTokens(t *testing.T) {
	token, hash, err := NewInvitationToken()
	if err != nil {
		t.Fatalf("new token: %v", err)
	}
	other, _, err := NewInvitationToken()
	if err != nil {
		t.Fatalf("new token: %v", err)
	}
	if token == other {
		t.Error("two invitation tokens are equal")
	}
	if strings.ContainsAny(token, "+/=") {
		t.Errorf("token %q is not URL-safe", token)
	}

	again, err := HashInvitationToken(token)
	if err != nil || !bytes.Equal(again, hash) {
		t.Errorf("hash of the link token = %x, %v; want the stored hash %x", again, err, hash)
	}

	for name, bad := range map[string]string{
		"empty":        "",
		"not base64":   "not a token!",
		"too short":    token[:20],
		"padded":       token + "==",
		"one too long": token + "AA",
	} {
		if _, err := HashInvitationToken(bad); !errors.Is(err, ErrInvitationNotFound) {
			t.Errorf("%s token error = %v, want ErrInvitationNotFound", name, err)
		}
	}
}

func TestServiceGetInvitation(t *testing.T) {
	repository := newInvitationMockRepository()
	service := NewService(repository)
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.FixedZone("UTC+4", 4*60*60))
	service.now = func() time.Time { return now }

	want := Invitation{ID: 7, BoardID: 3, BoardName: "Launch", Email: "bob@example.com", Role: "editor", ExpiresAt: now.Add(time.Hour)}
	token := repository.invite(t, want)

	got, err := service.GetInvitation(context.Background(), token)
	if err != nil || got != want {
		t.Fatalf("invitation = %+v, %v; want %+v", got, err, want)
	}
	if repository.getNow.Location() != time.UTC || !repository.getNow.Equal(now) {
		t.Errorf("pending check time = %v, want now in UTC", repository.getNow)
	}

	if _, err := service.GetInvitation(context.Background(), "garbage"); !errors.Is(err, ErrInvitationNotFound) {
		t.Errorf("malformed token error = %v, want ErrInvitationNotFound", err)
	}
	unknown, _, _ := NewInvitationToken()
	if _, err := service.GetInvitation(context.Background(), unknown); !errors.Is(err, ErrInvitationNotFound) {
		t.Errorf("unknown token error = %v, want ErrInvitationNotFound", err)
	}

	service.now = func() time.Time { return now.Add(2 * time.Hour) }
	if _, err := service.GetInvitation(context.Background(), token); !errors.Is(err, ErrInvitationNotFound) {
		t.Errorf("expired invitation error = %v, want ErrInvitationNotFound", err)
	}
}

func TestServiceAcceptInvitation(t *testing.T) {
	repository := newInvitationMockRepository()
	service := NewService(repository)
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	service.now = func() time.Time { return now }

	invitation := Invitation{ID: 7, BoardID: 3, Email: "  Bob@Example.COM ", Role: "editor", ExpiresAt: now.Add(time.Hour)}
	token := repository.invite(t, invitation)

	result, accepted, err := service.AcceptInvitation(context.Background(), token, "  Bob  ", "correct-horse-battery")
	if err != nil {
		t.Fatalf("accept invitation: %v", err)
	}
	if accepted.ID != invitation.ID {
		t.Errorf("accepted invitation = %+v, want %d", accepted, invitation.ID)
	}

	// The account takes the invited email, not one the person types, and
	// counts as verified because the link reached that inbox.
	user := repository.accepted
	if user.Email != "bob@example.com" || user.Name != "Bob" || user.Role != RoleUser {
		t.Errorf("created user = %+v, want bob@example.com, Bob, an ordinary user", user)
	}
	if user.EmailVerifiedAt == nil || !user.EmailVerifiedAt.Equal(now) {
		t.Errorf("email verified at = %v, want %v", user.EmailVerifiedAt, now)
	}
	if valid, err := VerifyPassword("correct-horse-battery", user.PasswordHash); err != nil || !valid {
		t.Errorf("stored password hash does not verify: %v", err)
	}

	// The session belongs to the new user, and the result signs them in.
	if repository.session.UserID != user.ID || result.User.ID != user.ID {
		t.Errorf("session user = %s, result user = %s, want %s", repository.session.UserID, result.User.ID, user.ID)
	}
	if hash, err := HashSessionToken(result.Token); err != nil || !bytes.Equal(hash, repository.session.TokenHash) {
		t.Errorf("result token does not match the stored session: %v", err)
	}
	if !result.ExpiresAt.Equal(now.Add(sessionDuration)) {
		t.Errorf("session expires at %v, want %v", result.ExpiresAt, now.Add(sessionDuration))
	}

	// The link works once.
	if _, _, err := service.AcceptInvitation(context.Background(), token, "Bob", "correct-horse-battery"); !errors.Is(err, ErrInvitationNotFound) {
		t.Errorf("second acceptance error = %v, want ErrInvitationNotFound", err)
	}
}

func TestServiceAcceptInvitationRejects(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name     string
		token    func(*testing.T, *invitationMockRepository) string
		userName string
		password string
		accept   error
		want     error
	}{
		{"malformed token", func(*testing.T, *invitationMockRepository) string { return "x" },
			"Bob", "correct-horse-battery", nil, ErrInvitationNotFound},
		{"expired invitation", func(t *testing.T, r *invitationMockRepository) string {
			return r.invite(t, Invitation{Email: "bob@example.com", ExpiresAt: now})
		}, "Bob", "correct-horse-battery", nil, ErrInvitationNotFound},
		{"blank name", func(t *testing.T, r *invitationMockRepository) string {
			return r.invite(t, Invitation{Email: "bob@example.com", ExpiresAt: now.Add(time.Hour)})
		}, "   ", "correct-horse-battery", nil, ErrInvalidRegistration},
		{"short password", func(t *testing.T, r *invitationMockRepository) string {
			return r.invite(t, Invitation{Email: "bob@example.com", ExpiresAt: now.Add(time.Hour)})
		}, "Bob", "short", nil, ErrInvalidRegistration},
		{"email registered meanwhile", func(t *testing.T, r *invitationMockRepository) string {
			return r.invite(t, Invitation{Email: "bob@example.com", ExpiresAt: now.Add(time.Hour)})
		}, "Bob", "correct-horse-battery", ErrEmailAlreadyUsed, ErrEmailAlreadyUsed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repository := newInvitationMockRepository()
			repository.acceptErr = tt.accept
			service := NewService(repository)
			service.now = func() time.Time { return now }

			result, _, err := service.AcceptInvitation(context.Background(), tt.token(t, repository), tt.userName, tt.password)
			if !errors.Is(err, tt.want) {
				t.Fatalf("error = %v, want %v", err, tt.want)
			}
			if result.Token != "" {
				t.Errorf("result = %+v, want no session", result)
			}
			if tt.accept == nil && repository.acceptHash != nil {
				t.Error("invitation was accepted, want no changes")
			}
		})
	}
}

func TestServiceInvitationsNeedSupportingRepository(t *testing.T) {
	service := NewService(newMockRepository())
	token, _, _ := NewInvitationToken()
	if _, err := service.GetInvitation(context.Background(), token); err == nil {
		t.Error("get invitation without invitation repository succeeded")
	}
	if _, _, err := service.AcceptInvitation(context.Background(), token, "Bob", "correct-horse-battery"); err == nil {
		t.Error("accept invitation without invitation repository succeeded")
	}
}
