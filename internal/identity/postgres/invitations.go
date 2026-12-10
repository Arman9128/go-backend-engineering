package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/Arman9128/go-backend-engineering/internal/identity"
)

var _ identity.InvitationRepository = (*Repository)(nil)

const pendingInvitationSelect = `
	SELECT i.id, i.board_id, b.name, i.email, i.role, COALESCE(u.name, ''), i.expires_at
	FROM board_invitations i
	JOIN boards b ON b.id = i.board_id
	LEFT JOIN users u ON u.id = i.invited_by
	WHERE i.token_hash = $1 AND i.accepted_at IS NULL AND i.expires_at > $2
`

func scanPendingInvitation(row *sql.Row) (identity.Invitation, error) {
	var invitation identity.Invitation
	err := row.Scan(&invitation.ID, &invitation.BoardID, &invitation.BoardName, &invitation.Email,
		&invitation.Role, &invitation.InviterName, &invitation.ExpiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return identity.Invitation{}, identity.ErrInvitationNotFound
	}
	if err != nil {
		return identity.Invitation{}, fmt.Errorf("read invitation: %w", err)
	}
	return invitation, nil
}

func (r *Repository) GetPendingInvitation(ctx context.Context, tokenHash []byte, now time.Time) (identity.Invitation, error) {
	return scanPendingInvitation(r.db.QueryRowContext(ctx, pendingInvitationSelect, tokenHash, now))
}

// AcceptInvitation registers the user and adds them to the invitation's
// board. Other pending invitations of the same email are accepted too:
// once the email has an account, they could not be accepted any other way.
func (r *Repository) AcceptInvitation(
	ctx context.Context,
	tokenHash []byte,
	user identity.User,
	session identity.Session,
) (identity.Invitation, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return identity.Invitation{}, fmt.Errorf("begin invitation transaction: %w", err)
	}
	defer tx.Rollback()

	// Lock the invitation so it is accepted once, and so a concurrent
	// renewal or revocation either waits or makes this one fail.
	invitation, err := scanPendingInvitation(tx.QueryRowContext(ctx,
		pendingInvitationSelect+` FOR UPDATE OF i`, tokenHash, user.CreatedAt))
	if err != nil {
		return identity.Invitation{}, err
	}
	if invitation.Email != user.Email {
		return identity.Invitation{}, identity.ErrInvitationNotFound
	}

	if err := createUser(ctx, tx, user, session); err != nil {
		return identity.Invitation{}, err
	}

	if _, err := tx.ExecContext(ctx, `
		WITH accepted AS (
			UPDATE board_invitations
			SET accepted_at = $2, accepted_user_id = $3
			WHERE email = $1 AND accepted_at IS NULL AND expires_at > $2
			RETURNING board_id, role
		)
		INSERT INTO board_members (board_id, user_id, role)
		SELECT board_id, $3, role FROM accepted
		ON CONFLICT (board_id, user_id) DO NOTHING
	`, user.Email, user.CreatedAt, user.ID); err != nil {
		return identity.Invitation{}, fmt.Errorf("accept invitations: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return identity.Invitation{}, fmt.Errorf("commit invitation transaction: %w", err)
	}
	return invitation, nil
}
