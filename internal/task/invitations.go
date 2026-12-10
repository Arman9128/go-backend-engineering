package task

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Arman9128/go-backend-engineering/internal/identity"
)

// InvitationLifetime is how long an invitation link stays valid.
const InvitationLifetime = 7 * 24 * time.Hour

var (
	ErrInvitationNotFound = errors.New("invitation not found")
	// ErrInvitationNotSent means the invitation was saved but its email
	// could not be sent; inviting again or resending sends a new link.
	ErrInvitationNotSent = errors.New("invitation email could not be sent")
	// ErrUserExists means the email belongs to a registered user, who is
	// added as a member instead of being invited.
	ErrUserExists = errors.New("a user with this email exists")
)

// BoardInvitation invites someone without an account to a board.
type BoardInvitation struct {
	ID            int64
	BoardID       int64
	BoardName     string
	Email         string
	Role          string
	InvitedByName string
	CreatedAt     time.Time
	ExpiresAt     time.Time
}

// InvitationEmail is what the invitation email needs.
type InvitationEmail struct {
	Invitation BoardInvitation
	AcceptURL  string
}

// InvitationSender delivers invitation emails.
type InvitationSender interface {
	SendBoardInvitation(ctx context.Context, email InvitationEmail) error
}

// BoardInvitationStorage keeps pending invitations. Only the board owner
// or an administrator manages them.
type BoardInvitationStorage interface {
	// UpsertBoardInvitationContext creates the pending invitation for the
	// email or replaces its role, token and expiry. It returns
	// ErrUserExists when the email is registered.
	UpsertBoardInvitationContext(ctx context.Context, actor Actor, boardID int64, email, role string, tokenHash []byte, expiresAt time.Time) (BoardInvitation, error)
	ListBoardInvitationsContext(ctx context.Context, actor Actor, boardID int64) ([]BoardInvitation, error)
	RenewBoardInvitationContext(ctx context.Context, actor Actor, boardID, invitationID int64, tokenHash []byte, expiresAt time.Time) (BoardInvitation, error)
	DeleteBoardInvitationContext(ctx context.Context, actor Actor, boardID, invitationID int64) error
}

// MemberAddition is the result of adding someone by email: a member when
// they have an account, an invitation otherwise.
type MemberAddition struct {
	Member     *BoardMember
	Invitation *BoardInvitation
}

// SetInvitationSender enables email invitations. appOrigin is the web
// application's origin; links point to its /invite/{token} page.
func (s *Service) SetInvitationSender(sender InvitationSender, appOrigin string) {
	s.invitationSender = sender
	s.invitationOrigin = strings.TrimRight(appOrigin, "/")
}

// InvitationsEnabled reports whether unknown emails are invited.
func (s *Service) InvitationsEnabled() bool {
	return s.invitationSender != nil
}

func (s *Service) invitationStorage(operation string) (BoardInvitationStorage, error) {
	storage, ok := s.storage.(BoardInvitationStorage)
	if !ok {
		return nil, fmt.Errorf("%s: storage does not support invitations", operation)
	}
	return storage, nil
}

// AddBoardMemberOrInvite adds a registered user to the board, or, when
// invitations are enabled, invites the email to create an account and
// join with the role.
func (s *Service) AddBoardMemberOrInvite(ctx context.Context, actor Actor, boardID int64, email, role string) (MemberAddition, error) {
	member, err := s.AddBoardMember(ctx, actor, boardID, email, role)
	if err == nil {
		return MemberAddition{Member: &member}, nil
	}
	if !errors.Is(err, ErrUserNotFound) || !s.InvitationsEnabled() || !isValidEmail(strings.TrimSpace(email)) {
		return MemberAddition{}, err
	}

	invitation, err := s.inviteBoardMember(ctx, actor, boardID, strings.ToLower(strings.TrimSpace(email)), role)
	if errors.Is(err, ErrUserExists) {
		// The person registered in the meantime: add them after all.
		member, err := s.AddBoardMember(ctx, actor, boardID, email, role)
		if err != nil {
			return MemberAddition{}, err
		}
		return MemberAddition{Member: &member}, nil
	}
	if invitation == nil {
		return MemberAddition{}, err
	}
	return MemberAddition{Invitation: invitation}, err
}

func (s *Service) inviteBoardMember(ctx context.Context, actor Actor, boardID int64, email, role string) (*BoardInvitation, error) {
	const operation = "invite board member"
	storage, err := s.invitationStorage(operation)
	if err != nil {
		return nil, err
	}
	token, tokenHash, err := identity.NewInvitationToken()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", operation, err)
	}
	invitation, err := storage.UpsertBoardInvitationContext(ctx, actor, boardID, email, role, tokenHash, time.Now().Add(InvitationLifetime))
	if err != nil {
		return nil, fmt.Errorf("%s to board %d: %w", operation, boardID, err)
	}
	return &invitation, s.sendInvitation(ctx, invitation, token)
}

func (s *Service) sendInvitation(ctx context.Context, invitation BoardInvitation, token string) error {
	err := s.invitationSender.SendBoardInvitation(ctx, InvitationEmail{
		Invitation: invitation,
		AcceptURL:  s.invitationOrigin + "/invite/" + token,
	})
	if err != nil {
		return fmt.Errorf("send invitation %d: %w: %v", invitation.ID, ErrInvitationNotSent, err)
	}
	return nil
}

// ListBoardInvitations returns the board's pending invitations, expired
// ones included, newest first.
func (s *Service) ListBoardInvitations(ctx context.Context, actor Actor, boardID int64) ([]BoardInvitation, error) {
	const operation = "list board invitations"
	if err := validateMemberRequest(ctx, operation, actor, boardID); err != nil {
		return nil, err
	}
	storage, err := s.invitationStorage(operation)
	if err != nil {
		return nil, err
	}
	invitations, err := storage.ListBoardInvitationsContext(ctx, actor, boardID)
	if err != nil {
		return nil, fmt.Errorf("list invitations of board %d: %w", boardID, err)
	}
	return invitations, nil
}

// ResendBoardInvitation sends a new link, valid for another
// InvitationLifetime; the previous link stops working.
func (s *Service) ResendBoardInvitation(ctx context.Context, actor Actor, boardID, invitationID int64) (BoardInvitation, error) {
	const operation = "resend board invitation"
	if err := validateMemberRequest(ctx, operation, actor, boardID); err != nil {
		return BoardInvitation{}, err
	}
	if invitationID <= 0 {
		return BoardInvitation{}, fmt.Errorf("%s: %w", operation, ErrInvitationNotFound)
	}
	if !s.InvitationsEnabled() {
		return BoardInvitation{}, fmt.Errorf("%s: %w: email is not configured", operation, ErrInvitationNotSent)
	}
	storage, err := s.invitationStorage(operation)
	if err != nil {
		return BoardInvitation{}, err
	}
	token, tokenHash, err := identity.NewInvitationToken()
	if err != nil {
		return BoardInvitation{}, fmt.Errorf("%s: %w", operation, err)
	}
	invitation, err := storage.RenewBoardInvitationContext(ctx, actor, boardID, invitationID, tokenHash, time.Now().Add(InvitationLifetime))
	if err != nil {
		return BoardInvitation{}, fmt.Errorf("%s %d: %w", operation, invitationID, err)
	}
	return invitation, s.sendInvitation(ctx, invitation, token)
}

// RevokeBoardInvitation deletes a pending invitation; its link stops
// working.
func (s *Service) RevokeBoardInvitation(ctx context.Context, actor Actor, boardID, invitationID int64) error {
	const operation = "revoke board invitation"
	if err := validateMemberRequest(ctx, operation, actor, boardID); err != nil {
		return err
	}
	if invitationID <= 0 {
		return fmt.Errorf("%s: %w", operation, ErrInvitationNotFound)
	}
	storage, err := s.invitationStorage(operation)
	if err != nil {
		return err
	}
	if err := storage.DeleteBoardInvitationContext(ctx, actor, boardID, invitationID); err != nil {
		return fmt.Errorf("%s %d: %w", operation, invitationID, err)
	}
	return nil
}
