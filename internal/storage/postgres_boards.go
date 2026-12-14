package storage

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/google/uuid"

	"github.com/Arman9128/go-backend-engineering/internal/task"
)

var _ task.BoardManagementStorage = (*PostgresStorage)(nil)

const (
	// boardUpdatedEvent tells a board's members its name changed.
	boardUpdatedEvent = "board.updated"
	// boardDeletedEvent tells a board's former members it is gone. The
	// members are gone with it, so the payload lists them.
	boardDeletedEvent = "board.deleted"
)

func (s *PostgresStorage) ListBoardsPageContext(
	ctx context.Context,
	actor task.Actor,
	limit, offset int,
) ([]task.Board, int, error) {
	if actor.ID == uuid.Nil || limit <= 0 || offset < 0 {
		return nil, 0, fmt.Errorf("list boards page: valid actor and pagination are required")
	}

	var (
		total  int
		boards []task.Board
		err    error
	)
	if actor.Admin {
		err = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM boards`).Scan(&total)
		if err == nil {
			boards, err = s.listBoardsContext(ctx, `
				SELECT b.id, b.user_id, b.name, b.is_default, '' AS role,
				       (SELECT COUNT(*) FROM tasks t WHERE t.board_id = b.id AND t.archived_at IS NULL), pr.id, pr.name,
				       b.created_at, b.updated_at
				FROM boards b
                LEFT JOIN projects pr ON pr.id = b.project_id
				ORDER BY b.created_at DESC, b.id DESC
				LIMIT $1 OFFSET $2
			`, limit, offset)
		}
	} else {
		err = s.db.QueryRowContext(ctx, `
			SELECT COUNT(*) FROM board_members WHERE user_id = $1
		`, actor.ID).Scan(&total)
		if err == nil {
			boards, err = s.listBoardsContext(ctx, `
				-- As in ListBoardsForUserContext, a board is the default only
				-- for its owner.
				SELECT b.id, b.user_id, b.name, b.is_default AND b.user_id = $1, m.role,
				       (SELECT COUNT(*) FROM tasks t WHERE t.board_id = b.id AND t.archived_at IS NULL), pr.id, pr.name,
				       b.created_at, b.updated_at
				FROM boards b
                LEFT JOIN projects pr ON pr.id = b.project_id
				JOIN board_members m ON m.board_id = b.id AND m.user_id = $1
				ORDER BY b.created_at DESC, b.id DESC
				LIMIT $2 OFFSET $3
			`, actor.ID, limit, offset)
		}
	}
	if err != nil {
		return nil, 0, fmt.Errorf("list boards page: %w", err)
	}
	return boards, total, nil
}

func (s *PostgresStorage) RenameBoardContext(
	ctx context.Context,
	actor task.Actor,
	boardID int64,
	name string,
) (task.Board, error) {
	if name == "" {
		return task.Board{}, fmt.Errorf("rename board: %w", task.ErrInvalidBoard)
	}

	var board task.Board
	err := s.withTx(ctx, "board rename", func(tx *sql.Tx) error {
		if err := lockBoardAsOwner(ctx, tx, boardID, actor); err != nil {
			return err
		}
		var err error
		board, err = scanBoard(tx.QueryRowContext(ctx, `
			UPDATE boards AS b
			SET name = $2, updated_at = NOW()
			WHERE b.id = $1
			RETURNING b.id, b.user_id, b.name, b.is_default AND b.user_id = $3,
			          COALESCE((SELECT m.role FROM board_members m
			                    WHERE m.board_id = b.id AND m.user_id = $3), ''),
			          (SELECT COUNT(*) FROM tasks t WHERE t.board_id = b.id AND t.archived_at IS NULL),
			          b.project_id, (SELECT pr.name FROM projects pr WHERE pr.id = b.project_id),
			          b.created_at, b.updated_at
		`, boardID, name, actor.ID))
		if err != nil {
			return fmt.Errorf("rename board %d: %w", boardID, err)
		}
		return insertOutboxEvent(ctx, tx, "board", boardID, boardUpdatedEvent, map[string]any{
			"board_id": boardID,
			"actor_id": actor.ID,
			"name":     board.Name,
		})
	})
	if err != nil {
		return task.Board{}, err
	}
	return board, nil
}

func (s *PostgresStorage) DeleteBoardContext(ctx context.Context, actor task.Actor, boardID int64) error {
	return s.withTx(ctx, "board deletion", func(tx *sql.Tx) error {
		// The row lock waits for, and then blocks, task writes on the board:
		// their foreign keys share-lock the board row.
		if err := lockBoardAsOwner(ctx, tx, boardID, actor); err != nil {
			return err
		}

		var isDefault bool
		if err := tx.QueryRowContext(ctx, `
			SELECT is_default FROM boards WHERE id = $1
		`, boardID).Scan(&isDefault); err != nil {
			return fmt.Errorf("read board %d: %w", boardID, err)
		}
		if isDefault {
			return fmt.Errorf("board %d: %w", boardID, task.ErrDefaultBoard)
		}

		memberIDs, err := boardMemberIDs(ctx, tx, boardID)
		if err != nil {
			return err
		}

		// Tasks, their comments, the columns and the memberships cascade.
		if _, err := tx.ExecContext(ctx, `DELETE FROM boards WHERE id = $1`, boardID); err != nil {
			return fmt.Errorf("delete board %d: %w", boardID, err)
		}
		return insertOutboxEvent(ctx, tx, "board", boardID, boardDeletedEvent, map[string]any{
			"board_id":   boardID,
			"actor_id":   actor.ID,
			"member_ids": memberIDs,
		})
	})
}

// boardMemberIDs returns the IDs of a board's members.
func boardMemberIDs(ctx context.Context, q interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, boardID int64) ([]uuid.UUID, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT user_id FROM board_members WHERE board_id = $1 ORDER BY user_id
	`, boardID)
	if err != nil {
		return nil, fmt.Errorf("list members of board %d: %w", boardID, err)
	}
	defer rows.Close()

	ids := []uuid.UUID{}
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan member of board %d: %w", boardID, err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate members of board %d: %w", boardID, err)
	}
	return ids, nil
}
