package task

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// invitationStorage registers emails in users and keeps invitations.
type invitationStorage struct {
	Storage
	users       map[string]bool
	addCalls    int
	upserts     []string
	registerNow bool
}

func (s *invitationStorage) ListBoardMembersContext(context.Context, Actor, int64) ([]BoardMember, error) {
	return nil, nil
}

func (s *invitationStorage) AddBoardMemberContext(_ context.Context, _ Actor, boardID int64, email, role string) (BoardMember, error) {
	s.addCalls++
	if !s.users[strings.ToLower(email)] {
		return BoardMember{}, ErrUserNotFound
	}
	return BoardMember{BoardID: boardID, Email: email, Role: role}, nil
}

func (s *invitationStorage) UpdateBoardMemberRoleContext(context.Context, Actor, int64, uuid.UUID, string) (BoardMember, error) {
	return BoardMember{}, nil
}

func (s *invitationStorage) RemoveBoardMemberContext(context.Context, Actor, int64, uuid.UUID) error {
	return nil
}

func (s *invitationStorage) UpsertBoardInvitationContext(_ context.Context, _ Actor, boardID int64, email, role string, tokenHash []byte, expiresAt time.Time) (BoardInvitation, error) {
	if s.registerNow {
		// The person registers between the two steps.
		s.users[email] = true
		return BoardInvitation{}, ErrUserExists
	}
	if len(tokenHash) != 32 {
		return BoardInvitation{}, errors.New("bad token hash")
	}
	s.upserts = append(s.upserts, email+":"+role)
	return BoardInvitation{ID: 7, BoardID: boardID, BoardName: "Board", Email: email, Role: role, ExpiresAt: expiresAt}, nil
}

func (s *invitationStorage) ListBoardInvitationsContext(context.Context, Actor, int64) ([]BoardInvitation, error) {
	return nil, nil
}

func (s *invitationStorage) RenewBoardInvitationContext(_ context.Context, _ Actor, boardID, invitationID int64, _ []byte, expiresAt time.Time) (BoardInvitation, error) {
	if invitationID != 7 {
		return BoardInvitation{}, ErrInvitationNotFound
	}
	return BoardInvitation{ID: invitationID, BoardID: boardID, Email: "new@example.com", ExpiresAt: expiresAt}, nil
}

func (s *invitationStorage) DeleteBoardInvitationContext(context.Context, Actor, int64, int64) error {
	return nil
}

type recordingInvitationSender struct {
	sent []InvitationEmail
	err  error
}

func (r *recordingInvitationSender) SendBoardInvitation(_ context.Context, email InvitationEmail) error {
	r.sent = append(r.sent, email)
	return r.err
}

func TestAddBoardMemberOrInvite(t *testing.T) {
	ctx := context.Background()
	actor := Actor{ID: uuid.New()}

	newService := func() (*Service, *invitationStorage, *recordingInvitationSender) {
		storage := &invitationStorage{users: map[string]bool{"known@example.com": true}}
		sender := &recordingInvitationSender{}
		service := NewService("test", storage)
		service.SetInvitationSender(sender, "http://localhost:3000/")
		return service, storage, sender
	}

	t.Run("a registered user becomes a member", func(t *testing.T) {
		service, storage, sender := newService()
		addition, err := service.AddBoardMemberOrInvite(ctx, actor, 1, "known@example.com", BoardRoleEditor)
		if err != nil || addition.Member == nil || addition.Invitation != nil || len(sender.sent) != 0 || len(storage.upserts) != 0 {
			t.Fatalf("addition = %+v, %v", addition, err)
		}
	})

	t.Run("an unknown email is invited", func(t *testing.T) {
		service, storage, sender := newService()
		addition, err := service.AddBoardMemberOrInvite(ctx, actor, 1, " New@Example.com ", BoardRoleViewer)
		if err != nil || addition.Invitation == nil || addition.Member != nil {
			t.Fatalf("addition = %+v, %v", addition, err)
		}
		if len(storage.upserts) != 1 || storage.upserts[0] != "new@example.com:viewer" {
			t.Fatalf("upserts = %v", storage.upserts)
		}
		if len(sender.sent) != 1 || !strings.HasPrefix(sender.sent[0].AcceptURL, "http://localhost:3000/invite/") ||
			len(strings.TrimPrefix(sender.sent[0].AcceptURL, "http://localhost:3000/invite/")) < 40 {
			t.Fatalf("sent = %+v", sender.sent)
		}
		if until := time.Until(addition.Invitation.ExpiresAt); until < InvitationLifetime-time.Minute || until > InvitationLifetime {
			t.Errorf("expires in %v, want about %v", until, InvitationLifetime)
		}
	})

	t.Run("a failed email keeps the invitation", func(t *testing.T) {
		service, _, sender := newService()
		sender.err = errors.New("smtp down")
		addition, err := service.AddBoardMemberOrInvite(ctx, actor, 1, "new@example.com", BoardRoleViewer)
		if !errors.Is(err, ErrInvitationNotSent) || addition.Invitation == nil {
			t.Fatalf("addition = %+v, error = %v; want the invitation and ErrInvitationNotSent", addition, err)
		}
	})

	t.Run("someone registering meanwhile is added", func(t *testing.T) {
		service, storage, sender := newService()
		storage.registerNow = true
		addition, err := service.AddBoardMemberOrInvite(ctx, actor, 1, "late@example.com", BoardRoleEditor)
		if err != nil || addition.Member == nil || storage.addCalls != 2 || len(sender.sent) != 0 {
			t.Fatalf("addition = %+v, %v, add calls %d", addition, err, storage.addCalls)
		}
	})

	t.Run("without a sender unknown emails are not found", func(t *testing.T) {
		storage := &invitationStorage{users: map[string]bool{}}
		service := NewService("test", storage)
		if _, err := service.AddBoardMemberOrInvite(ctx, actor, 1, "new@example.com", BoardRoleViewer); !errors.Is(err, ErrUserNotFound) {
			t.Fatalf("error = %v, want ErrUserNotFound", err)
		}
		if _, err := service.ResendBoardInvitation(ctx, actor, 1, 7); !errors.Is(err, ErrInvitationNotSent) {
			t.Fatalf("resend error = %v, want ErrInvitationNotSent", err)
		}
	})

	t.Run("an invalid email or role is not invited", func(t *testing.T) {
		service, storage, sender := newService()
		if _, err := service.AddBoardMemberOrInvite(ctx, actor, 1, "not an email", BoardRoleViewer); !errors.Is(err, ErrUserNotFound) {
			t.Fatalf("invalid email error = %v", err)
		}
		if _, err := service.AddBoardMemberOrInvite(ctx, actor, 1, "new@example.com", BoardRoleOwner); !errors.Is(err, ErrInvalidBoardRole) {
			t.Fatalf("owner role error = %v", err)
		}
		if len(storage.upserts) != 0 || len(sender.sent) != 0 {
			t.Fatalf("upserts %v, sent %d", storage.upserts, len(sender.sent))
		}
	})

	t.Run("resend sends a new link", func(t *testing.T) {
		service, _, sender := newService()
		invitation, err := service.ResendBoardInvitation(ctx, actor, 1, 7)
		if err != nil || invitation.ID != 7 || len(sender.sent) != 1 {
			t.Fatalf("resend = %+v, %v", invitation, err)
		}
		if _, err := service.ResendBoardInvitation(ctx, actor, 1, 8); !errors.Is(err, ErrInvitationNotFound) {
			t.Fatalf("resend unknown error = %v", err)
		}
	})
}
