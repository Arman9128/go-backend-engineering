package storage

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Arman9128/go-backend-engineering/internal/identity"
	identitypostgres "github.com/Arman9128/go-backend-engineering/internal/identity/postgres"
	"github.com/Arman9128/go-backend-engineering/internal/task"
)

func invitationToken(t *testing.T) (string, []byte) {
	t.Helper()
	token, hash, err := identity.NewInvitationToken()
	if err != nil {
		t.Fatalf("new token: %v", err)
	}
	return token, hash
}

func TestPostgresStorageBoardInvitations(t *testing.T) {
	skipWithoutPostgres(t)

	b := newMoveTestBoard(t)
	ctx := context.Background()
	expires := time.Now().Add(task.InvitationLifetime)

	_, hash := invitationToken(t)
	invitation, err := b.storage.UpsertBoardInvitationContext(ctx, b.owner(), b.board.ID, "Anna@Example.com", task.BoardRoleEditor, hash, expires)
	if err != nil {
		t.Fatalf("invite: %v", err)
	}
	if invitation.Email != "anna@example.com" || invitation.Role != task.BoardRoleEditor ||
		invitation.BoardName != "Move test board" || invitation.InvitedByName != "Move Test" {
		t.Fatalf("invitation = %+v", invitation)
	}

	// Inviting again replaces the pending invitation.
	_, newHash := invitationToken(t)
	again, err := b.storage.UpsertBoardInvitationContext(ctx, b.owner(), b.board.ID, "anna@example.com", task.BoardRoleViewer, newHash, expires)
	if err != nil || again.ID != invitation.ID || again.Role != task.BoardRoleViewer {
		t.Fatalf("invite again = %+v, %v", again, err)
	}
	var storedHash []byte
	if err := b.db.QueryRow(`SELECT token_hash FROM board_invitations WHERE id = $1`, invitation.ID).Scan(&storedHash); err != nil ||
		string(storedHash) != string(newHash) {
		t.Fatalf("token was not replaced: %v", err)
	}

	_, registeredEmail := b.createUser(t, "registered")
	if _, err := b.storage.UpsertBoardInvitationContext(ctx, b.owner(), b.board.ID, registeredEmail, task.BoardRoleViewer, newHash, expires); !errors.Is(err, task.ErrUserExists) {
		t.Fatalf("invite registered email error = %v, want ErrUserExists", err)
	}

	editorID := b.addMember(t, "editor", task.BoardRoleEditor)
	editor := task.Actor{ID: editorID}
	_, otherHash := invitationToken(t)
	if _, err := b.storage.UpsertBoardInvitationContext(ctx, editor, b.board.ID, "bob@example.com", task.BoardRoleViewer, otherHash, expires); !errors.Is(err, task.ErrForbidden) {
		t.Fatalf("editor invite error = %v, want ErrForbidden", err)
	}
	if _, err := b.storage.ListBoardInvitationsContext(ctx, editor, b.board.ID); !errors.Is(err, task.ErrForbidden) {
		t.Fatalf("editor list error = %v, want ErrForbidden", err)
	}
	// An administrator manages any board's invitations.
	admin := task.Actor{ID: uuid.New(), Admin: true}
	if _, err := b.db.Exec(`INSERT INTO users (id, email, name, role) VALUES ($1, $2, 'Admin', 'admin')`, admin.ID, admin.ID.String()+"@example.com"); err != nil {
		t.Fatalf("create admin: %v", err)
	}
	bob, err := b.storage.UpsertBoardInvitationContext(ctx, admin, b.board.ID, "bob@example.com", task.BoardRoleViewer, otherHash, expires)
	if err != nil || bob.InvitedByName != "Admin" {
		t.Fatalf("admin invite = %+v, %v", bob, err)
	}

	list, err := b.storage.ListBoardInvitationsContext(ctx, b.owner(), b.board.ID)
	if err != nil || len(list) != 2 || list[0].ID != bob.ID || list[1].ID != invitation.ID {
		t.Fatalf("list = %+v, %v", list, err)
	}

	_, renewedHash := invitationToken(t)
	renewed, err := b.storage.RenewBoardInvitationContext(ctx, b.owner(), b.board.ID, invitation.ID, renewedHash, expires.Add(time.Hour))
	if err != nil || !renewed.ExpiresAt.After(again.ExpiresAt) || renewed.InvitedByName != "Move Test" {
		t.Fatalf("renew = %+v, %v", renewed, err)
	}

	if err := b.storage.DeleteBoardInvitationContext(ctx, b.owner(), b.board.ID, bob.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if err := b.storage.DeleteBoardInvitationContext(ctx, b.owner(), b.board.ID, bob.ID); !errors.Is(err, task.ErrInvitationNotFound) {
		t.Fatalf("delete twice error = %v, want ErrInvitationNotFound", err)
	}
	if _, err := b.storage.RenewBoardInvitationContext(ctx, b.owner(), b.board.ID, bob.ID, renewedHash, expires); !errors.Is(err, task.ErrInvitationNotFound) {
		t.Fatalf("renew deleted error = %v, want ErrInvitationNotFound", err)
	}
}

func TestPostgresInvitationAcceptance(t *testing.T) {
	skipWithoutPostgres(t)

	b := newMoveTestBoard(t)
	ctx := context.Background()
	identityService := identity.NewService(identitypostgres.NewRepository(b.db))
	expires := time.Now().Add(task.InvitationLifetime)

	// A second board of the same owner invites the same email.
	other, err := b.storage.CreateBoardForUserContext(ctx, b.userID, "Second board")
	if err != nil {
		t.Fatalf("create second board: %v", err)
	}
	token, hash := invitationToken(t)
	if _, err := b.storage.UpsertBoardInvitationContext(ctx, b.owner(), b.board.ID, "carol@example.com", task.BoardRoleEditor, hash, expires); err != nil {
		t.Fatalf("invite: %v", err)
	}
	_, otherHash := invitationToken(t)
	if _, err := b.storage.UpsertBoardInvitationContext(ctx, b.owner(), other.ID, "carol@example.com", task.BoardRoleViewer, otherHash, expires); err != nil {
		t.Fatalf("invite to second board: %v", err)
	}

	details, err := identityService.GetInvitation(ctx, token)
	if err != nil || details.Email != "carol@example.com" || details.BoardID != b.board.ID || details.InviterName != "Move Test" {
		t.Fatalf("details = %+v, %v", details, err)
	}

	if _, _, err := identityService.AcceptInvitation(ctx, token, "Carol", "short"); !errors.Is(err, identity.ErrInvalidRegistration) {
		t.Fatalf("short password error = %v, want ErrInvalidRegistration", err)
	}

	result, accepted, err := identityService.AcceptInvitation(ctx, token, "Carol", "a-long-enough-password")
	if err != nil {
		t.Fatalf("accept: %v", err)
	}
	if result.User.Role != identity.RoleUser || result.User.Email != "carol@example.com" || result.Token == "" ||
		result.User.EmailVerifiedAt == nil || accepted.BoardID != b.board.ID {
		t.Fatalf("result = %+v, accepted = %+v", result, accepted)
	}

	// Both invitations are accepted, each with its own role, and Carol
	// has her own default board.
	roles := map[int64]string{}
	rows, err := b.db.Query(`SELECT board_id, role FROM board_members WHERE user_id = $1`, result.User.ID)
	if err != nil {
		t.Fatalf("read memberships: %v", err)
	}
	for rows.Next() {
		var boardID int64
		var role string
		if err := rows.Scan(&boardID, &role); err != nil {
			t.Fatal(err)
		}
		roles[boardID] = role
	}
	rows.Close()
	if len(roles) != 3 || roles[b.board.ID] != task.BoardRoleEditor || roles[other.ID] != task.BoardRoleViewer {
		t.Fatalf("memberships = %v, want editor, viewer and her own board", roles)
	}

	// The session works and the link is spent.
	if user, err := identityService.Authenticate(ctx, result.Token); err != nil || user.ID != result.User.ID {
		t.Fatalf("authenticate = %+v, %v", user, err)
	}
	if _, err := identityService.GetInvitation(ctx, token); !errors.Is(err, identity.ErrInvitationNotFound) {
		t.Fatalf("spent link error = %v, want ErrInvitationNotFound", err)
	}
	if _, _, err := identityService.AcceptInvitation(ctx, token, "Carol", "a-long-enough-password"); !errors.Is(err, identity.ErrInvitationNotFound) {
		t.Fatalf("second accept error = %v, want ErrInvitationNotFound", err)
	}
	if list, err := b.storage.ListBoardInvitationsContext(ctx, b.owner(), b.board.ID); err != nil || len(list) != 0 {
		t.Fatalf("pending after accept = %+v, %v", list, err)
	}

	// An expired link does not work.
	expiredToken, expiredHash := invitationToken(t)
	if _, err := b.storage.UpsertBoardInvitationContext(ctx, b.owner(), b.board.ID, "dave@example.com", task.BoardRoleViewer, expiredHash, expires); err != nil {
		t.Fatalf("invite dave: %v", err)
	}
	if _, err := b.db.Exec(`UPDATE board_invitations SET created_at = NOW() - INTERVAL '8 days', expires_at = NOW() - INTERVAL '1 day' WHERE email = 'dave@example.com'`); err != nil {
		t.Fatalf("expire: %v", err)
	}
	if _, _, err := identityService.AcceptInvitation(ctx, expiredToken, "Dave", "a-long-enough-password"); !errors.Is(err, identity.ErrInvitationNotFound) {
		t.Fatalf("expired accept error = %v, want ErrInvitationNotFound", err)
	}

	// An email registered after the invitation cannot accept it.
	lateToken, lateHash := invitationToken(t)
	if _, err := b.storage.UpsertBoardInvitationContext(ctx, b.owner(), b.board.ID, "erin@example.com", task.BoardRoleViewer, lateHash, expires); err != nil {
		t.Fatalf("invite erin: %v", err)
	}
	if _, err := identityService.Register(ctx, "erin@example.com", "Erin", "a-long-enough-password"); err != nil {
		t.Fatalf("register erin: %v", err)
	}
	if _, _, err := identityService.AcceptInvitation(ctx, lateToken, "Erin", "a-long-enough-password"); !errors.Is(err, identity.ErrEmailAlreadyUsed) {
		t.Fatalf("late accept error = %v, want ErrEmailAlreadyUsed", err)
	}

	// A malformed token is simply not found.
	if _, err := identityService.GetInvitation(ctx, "not-a-token"); !errors.Is(err, identity.ErrInvitationNotFound) {
		t.Fatalf("malformed token error = %v", err)
	}
}
