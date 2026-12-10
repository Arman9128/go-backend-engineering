package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/Arman9128/go-backend-engineering/internal/task"
)

var _ task.BoardInvitationStorage = (*PostgresStorage)(nil)

// invitationSelect reads a pending invitation with its board and inviter
// names; $1 is the board ID and $2 the invitation ID.
const invitationSelect = `
	SELECT i.id, i.board_id, b.name, i.email, i.role, COALESCE(u.name, ''), i.created_at, i.expires_at
	FROM board_invitations i
	JOIN boards b ON b.id = i.board_id
	LEFT JOIN users u ON u.id = i.invited_by
`

func scanInvitation(row rowScanner) (task.BoardInvitation, error) {
	var invitation task.BoardInvitation
	err := row.Scan(&invitation.ID, &invitation.BoardID, &invitation.BoardName, &invitation.Email,
		&invitation.Role, &invitation.InvitedByName, &invitation.CreatedAt, &invitation.ExpiresAt)
	return invitation, err
}

func getPendingInvitation(ctx context.Context, tx *sql.Tx, boardID, invitationID int64) (task.BoardInvitation, error) {
	invitation, err := scanInvitation(tx.QueryRowContext(ctx, invitationSelect+`
		WHERE i.board_id = $1 AND i.id = $2 AND i.accepted_at IS NULL
	`, boardID, invitationID))
	if errors.Is(err, sql.ErrNoRows) {
		return task.BoardInvitation{}, task.ErrInvitationNotFound
	}
	if err != nil {
		return task.BoardInvitation{}, fmt.Errorf("read invitation %d: %w", invitationID, err)
	}
	return invitation, nil
}

func (s *PostgresStorage) UpsertBoardInvitationContext(
	ctx context.Context,
	actor task.Actor,
	boardID int64,
	email, role string,
	tokenHash []byte,
	expiresAt time.Time,
) (task.BoardInvitation, error) {
	if !task.IsAssignableBoardRole(role) {
		return task.BoardInvitation{}, fmt.Errorf("invite to board: role %q: %w", role, task.ErrInvalidBoardRole)
	}

	var invitation task.BoardInvitation
	err := s.withTx(ctx, "board invitation", func(tx *sql.Tx) error {
		if err := requireBoardOwner(ctx, tx, boardID, actor); err != nil {
			return err
		}

		var registered bool
		if err := tx.QueryRowContext(ctx, `
			SELECT EXISTS (SELECT 1 FROM users WHERE LOWER(email) = LOWER($1))
		`, email).Scan(&registered); err != nil {
			return fmt.Errorf("check invited email: %w", err)
		}
		if registered {
			return task.ErrUserExists
		}

		var invitationID int64
		if err := tx.QueryRowContext(ctx, `
			INSERT INTO board_invitations (board_id, email, role, token_hash, invited_by, expires_at)
			VALUES ($1, LOWER($2), $3, $4, $5, $6)
			ON CONFLICT (board_id, email) WHERE accepted_at IS NULL
			DO UPDATE SET role = EXCLUDED.role,
			              token_hash = EXCLUDED.token_hash,
			              invited_by = EXCLUDED.invited_by,
			              created_at = NOW(),
			              expires_at = EXCLUDED.expires_at
			RETURNING id
		`, boardID, email, role, tokenHash, actor.ID, expiresAt).Scan(&invitationID); err != nil {
			return fmt.Errorf("save invitation: %w", err)
		}

		var err error
		invitation, err = getPendingInvitation(ctx, tx, boardID, invitationID)
		return err
	})
	if err != nil {
		return task.BoardInvitation{}, err
	}
	return invitation, nil
}

func (s *PostgresStorage) ListBoardInvitationsContext(ctx context.Context, actor task.Actor, boardID int64) ([]task.BoardInvitation, error) {
	invitations := []task.BoardInvitation{}
	err := s.withTx(ctx, "board invitation list", func(tx *sql.Tx) error {
		if err := requireBoardOwner(ctx, tx, boardID, actor); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, invitationSelect+`
			WHERE i.board_id = $1 AND i.accepted_at IS NULL
			ORDER BY i.created_at DESC, i.id DESC
		`, boardID)
		if err != nil {
			return fmt.Errorf("list invitations: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			invitation, err := scanInvitation(rows)
			if err != nil {
				return fmt.Errorf("scan invitation: %w", err)
			}
			invitations = append(invitations, invitation)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return invitations, nil
}

func (s *PostgresStorage) RenewBoardInvitationContext(
	ctx context.Context,
	actor task.Actor,
	boardID, invitationID int64,
	tokenHash []byte,
	expiresAt time.Time,
) (task.BoardInvitation, error) {
	var invitation task.BoardInvitation
	err := s.withTx(ctx, "board invitation renewal", func(tx *sql.Tx) error {
		if err := requireBoardOwner(ctx, tx, boardID, actor); err != nil {
			return err
		}
		result, err := tx.ExecContext(ctx, `
			UPDATE board_invitations
			SET token_hash = $3, expires_at = $4, created_at = NOW(), invited_by = $5
			WHERE board_id = $1 AND id = $2 AND accepted_at IS NULL
		`, boardID, invitationID, tokenHash, expiresAt, actor.ID)
		if err != nil {
			return fmt.Errorf("renew invitation: %w", err)
		}
		if updated, err := result.RowsAffected(); err != nil {
			return fmt.Errorf("renew invitation: %w", err)
		} else if updated == 0 {
			return task.ErrInvitationNotFound
		}
		invitation, err = getPendingInvitation(ctx, tx, boardID, invitationID)
		return err
	})
	if err != nil {
		return task.BoardInvitation{}, err
	}
	return invitation, nil
}

func (s *PostgresStorage) DeleteBoardInvitationContext(ctx context.Context, actor task.Actor, boardID, invitationID int64) error {
	return s.withTx(ctx, "board invitation revocation", func(tx *sql.Tx) error {
		if err := requireBoardOwner(ctx, tx, boardID, actor); err != nil {
			return err
		}
		result, err := tx.ExecContext(ctx, `
			DELETE FROM board_invitations
			WHERE board_id = $1 AND id = $2 AND accepted_at IS NULL
		`, boardID, invitationID)
		if err != nil {
			return fmt.Errorf("delete invitation: %w", err)
		}
		deleted, err := result.RowsAffected()
		if err != nil {
			return fmt.Errorf("delete invitation: %w", err)
		}
		if deleted == 0 {
			return task.ErrInvitationNotFound
		}
		return nil
	})
}
