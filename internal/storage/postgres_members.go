package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/Arman9128/go-backend-engineering/internal/task"
)

var _ task.BoardMemberStorage = (*PostgresStorage)(nil)

// boardAccess returns the actor's effective role on the board. Members get
// their own role; an administrator who is not a member acts as the owner.
// A board the actor cannot see is reported as task.ErrBoardNotFound.
func boardAccess(ctx context.Context, q rowQueryer, boardID int64, actor task.Actor) (string, error) {
	var role string
	err := q.QueryRowContext(ctx, `
		SELECT COALESCE(m.role, '')
		FROM boards AS b
		LEFT JOIN board_members AS m ON m.board_id = b.id AND m.user_id = $2
		WHERE b.id = $1
	`, boardID, actor.ID).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("board %d: %w", boardID, task.ErrBoardNotFound)
	}
	if err != nil {
		return "", fmt.Errorf("check access to board %d: %w", boardID, err)
	}

	switch {
	case actor.Admin && role == "":
		return task.BoardRoleOwner, nil
	case role == "":
		return "", fmt.Errorf("board %d: %w", boardID, task.ErrBoardNotFound)
	default:
		return role, nil
	}
}

func (s *PostgresStorage) ListBoardMembersContext(
	ctx context.Context,
	actor task.Actor,
	boardID int64,
) ([]task.BoardMember, error) {
	if _, err := boardAccess(ctx, s.db, boardID, actor); err != nil {
		return nil, err
	}

	rows, err := s.db.QueryContext(ctx, `
		SELECT m.board_id, m.user_id, u.email, u.name, m.role, m.created_at
		FROM board_members AS m
		JOIN users AS u ON u.id = m.user_id
		WHERE m.board_id = $1
		ORDER BY m.role = 'owner' DESC, m.created_at ASC, u.email ASC
	`, boardID)
	if err != nil {
		return nil, fmt.Errorf("list members of board %d: %w", boardID, err)
	}
	defer rows.Close()

	members := make([]task.BoardMember, 0)
	for rows.Next() {
		var member task.BoardMember
		if err := rows.Scan(
			&member.BoardID,
			&member.UserID,
			&member.Email,
			&member.Name,
			&member.Role,
			&member.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan member of board %d: %w", boardID, err)
		}
		members = append(members, member)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate members of board %d: %w", boardID, err)
	}
	return members, nil
}

func (s *PostgresStorage) AddBoardMemberContext(
	ctx context.Context,
	actor task.Actor,
	boardID int64,
	email string,
	role string,
) (task.BoardMember, error) {
	if !task.IsAssignableBoardRole(role) {
		return task.BoardMember{}, fmt.Errorf("add board member: role %q: %w", role, task.ErrInvalidBoardRole)
	}

	var member task.BoardMember
	err := s.withTx(ctx, "board member addition", func(tx *sql.Tx) error {
		if err := requireBoardOwner(ctx, tx, boardID, actor); err != nil {
			return err
		}

		err := tx.QueryRowContext(ctx, `
			SELECT id, email, name FROM users WHERE LOWER(email) = LOWER($1)
		`, email).Scan(&member.UserID, &member.Email, &member.Name)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("add board member: %w", task.ErrUserNotFound)
		}
		if err != nil {
			return fmt.Errorf("find user to add to board %d: %w", boardID, err)
		}

		err = tx.QueryRowContext(ctx, `
			INSERT INTO board_members (board_id, user_id, role)
			VALUES ($1, $2, $3)
			ON CONFLICT (board_id, user_id) DO NOTHING
			RETURNING created_at
		`, boardID, member.UserID, role).Scan(&member.CreatedAt)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("add board member: %w", task.ErrMemberExists)
		}
		if err != nil {
			return fmt.Errorf("add member to board %d: %w", boardID, err)
		}

		member.BoardID = boardID
		member.Role = role
		return nil
	})
	if err != nil {
		return task.BoardMember{}, err
	}
	return member, nil
}

func (s *PostgresStorage) UpdateBoardMemberRoleContext(
	ctx context.Context,
	actor task.Actor,
	boardID int64,
	userID uuid.UUID,
	role string,
) (task.BoardMember, error) {
	if !task.IsAssignableBoardRole(role) {
		return task.BoardMember{}, fmt.Errorf("update board member: role %q: %w", role, task.ErrInvalidBoardRole)
	}

	var member task.BoardMember
	err := s.withTx(ctx, "board member update", func(tx *sql.Tx) error {
		if err := requireBoardOwner(ctx, tx, boardID, actor); err != nil {
			return err
		}

		// Viewers cannot work on tasks, so a member who becomes one is
		// unassigned. See unassignMemberTasks for why it runs twice.
		toViewer := role == task.BoardRoleViewer
		if toViewer {
			if err := unassignMemberTasks(ctx, tx, boardID, userID, actor.ID, unassignReasonBecameViewer); err != nil {
				return err
			}
		}

		current, err := lockBoardMember(ctx, tx, boardID, userID)
		if err != nil {
			return err
		}
		if current == task.BoardRoleOwner {
			return fmt.Errorf("change the owner's role: %w", task.ErrForbidden)
		}
		if toViewer {
			if err := unassignMemberTasks(ctx, tx, boardID, userID, actor.ID, unassignReasonBecameViewer); err != nil {
				return err
			}
		}

		err = tx.QueryRowContext(ctx, `
			UPDATE board_members AS m
			SET role = $3
			FROM users AS u
			WHERE m.board_id = $1 AND m.user_id = $2 AND u.id = m.user_id
			RETURNING m.board_id, m.user_id, u.email, u.name, m.role, m.created_at
		`, boardID, userID, role).Scan(
			&member.BoardID,
			&member.UserID,
			&member.Email,
			&member.Name,
			&member.Role,
			&member.CreatedAt,
		)
		if err != nil {
			return fmt.Errorf("update member of board %d: %w", boardID, err)
		}
		return nil
	})
	if err != nil {
		return task.BoardMember{}, err
	}
	return member, nil
}

// RemoveBoardMemberContext removes a member. The owner (or an
// administrator) may remove anyone but the owner, and any other member may
// remove themselves to leave the board.
func (s *PostgresStorage) RemoveBoardMemberContext(
	ctx context.Context,
	actor task.Actor,
	boardID int64,
	userID uuid.UUID,
) error {
	return s.withTx(ctx, "board member removal", func(tx *sql.Tx) error {
		actorRole, err := boardAccess(ctx, tx, boardID, actor)
		if err != nil {
			return err
		}
		leaving := userID == actor.ID
		if actorRole != task.BoardRoleOwner && !leaving {
			return fmt.Errorf("remove board member: %w", task.ErrForbidden)
		}

		// A removed member's tasks are unassigned with events and activity;
		// the foreign key would otherwise clear them silently. See
		// unassignMemberTasks for why it runs twice.
		if err := unassignMemberTasks(ctx, tx, boardID, userID, actor.ID, unassignReasonMemberRemoved); err != nil {
			return err
		}

		current, err := lockBoardMember(ctx, tx, boardID, userID)
		if err != nil {
			return err
		}
		if current == task.BoardRoleOwner {
			return fmt.Errorf("remove the board owner: %w", task.ErrForbidden)
		}
		if err := unassignMemberTasks(ctx, tx, boardID, userID, actor.ID, unassignReasonMemberRemoved); err != nil {
			return err
		}

		if _, err := tx.ExecContext(ctx, `
			DELETE FROM board_members WHERE board_id = $1 AND user_id = $2
		`, boardID, userID); err != nil {
			return fmt.Errorf("remove member of board %d: %w", boardID, err)
		}
		return nil
	})
}

// BoardMemberIDs returns the IDs of all members of a board, for delivering
// the board's events.
func (s *PostgresStorage) BoardMemberIDs(ctx context.Context, boardID int64) ([]uuid.UUID, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT user_id FROM board_members WHERE board_id = $1
	`, boardID)
	if err != nil {
		return nil, fmt.Errorf("list member IDs of board %d: %w", boardID, err)
	}
	defer rows.Close()

	ids := make([]uuid.UUID, 0)
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan member ID of board %d: %w", boardID, err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate member IDs of board %d: %w", boardID, err)
	}
	return ids, nil
}

// requireBoardOwner fails unless the actor owns the board or is an
// administrator. Other members get task.ErrForbidden.
func requireBoardOwner(ctx context.Context, tx *sql.Tx, boardID int64, actor task.Actor) error {
	role, err := boardAccess(ctx, tx, boardID, actor)
	if err != nil {
		return err
	}
	if role != task.BoardRoleOwner {
		return fmt.Errorf("manage members of board %d: %w", boardID, task.ErrForbidden)
	}
	return nil
}

// lockBoardMember locks a membership row and returns its role.
func lockBoardMember(ctx context.Context, tx *sql.Tx, boardID int64, userID uuid.UUID) (string, error) {
	var role string
	err := tx.QueryRowContext(ctx, `
		SELECT role FROM board_members WHERE board_id = $1 AND user_id = $2 FOR UPDATE
	`, boardID, userID).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("board %d: %w", boardID, task.ErrMemberNotFound)
	}
	if err != nil {
		return "", fmt.Errorf("lock member of board %d: %w", boardID, err)
	}
	return role, nil
}
