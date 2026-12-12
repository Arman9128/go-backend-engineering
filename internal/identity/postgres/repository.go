package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/Arman9128/go-backend-engineering/internal/identity"
	"github.com/jackc/pgx/v5/pgconn"
)

const emailUniqueIndex = "idx_users_email_lower"

type Repository struct {
	db *sql.DB
}

func NewRepository(db *sql.DB) *Repository {
	return &Repository{db: db}
}

var _ identity.Repository = (*Repository)(nil)
var _ identity.SessionCleanupRepository = (*Repository)(nil)

func (r *Repository) CreateUserAndSession(
	ctx context.Context,
	user identity.User,
	session identity.Session,
) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin identity registration transaction: %w", err)
	}
	defer tx.Rollback()

	if err := createUser(ctx, tx, user, session); err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit identity registration transaction: %w", err)
	}

	return nil
}

// createUser inserts the user with their default board and a session.
func createUser(ctx context.Context, tx *sql.Tx, user identity.User, session identity.Session) error {
	var err error
	_, err = tx.ExecContext(ctx, `
		INSERT INTO users (
			id, role, email, name, password_hash,
			email_verified_at, created_at, updated_at
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
	`,
		user.ID,
		user.Role,
		user.Email,
		user.Name,
		user.PasswordHash,
		user.EmailVerifiedAt,
		user.CreatedAt,
		user.UpdatedAt,
	)
	if err != nil {
		return mapUserInsertError(err)
	}

	var boardID int64
	err = tx.QueryRowContext(ctx, `
		INSERT INTO boards (user_id, name, is_default)
		VALUES ($1, 'My Board', TRUE)
		RETURNING id
	`, user.ID).Scan(&boardID)
	if err != nil {
		return fmt.Errorf("create default board: %w", err)
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO board_members (board_id, user_id, role)
		VALUES ($1, $2, 'owner')
	`, boardID, user.ID)
	if err != nil {
		return fmt.Errorf("add default board owner: %w", err)
	}

	if err := insertSession(ctx, tx, session); err != nil {
		return fmt.Errorf("create registration session: %w", err)
	}
	return nil
}

// execer is a database or a transaction.
type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func insertSession(ctx context.Context, db execer, session identity.Session) error {
	_, err := db.ExecContext(ctx, `
		INSERT INTO user_sessions (
			id, user_id, token_hash, expires_at, created_at
		)
		VALUES ($1, $2, $3, $4, $5)
	`,
		session.ID,
		session.UserID,
		session.TokenHash,
		session.ExpiresAt,
		session.CreatedAt,
	)
	return err
}

// scanUser reads a user row; no row means ErrUserNotFound.
func scanUser(row *sql.Row) (identity.User, error) {
	var user identity.User
	err := row.Scan(
		&user.ID,
		&user.Role,
		&user.Email,
		&user.Name,
		&user.PasswordHash,
		&user.EmailVerifiedAt,
		&user.CreatedAt,
		&user.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return identity.User{}, identity.ErrUserNotFound
	}
	return user, err
}

func (r *Repository) GetUserByEmail(
	ctx context.Context,
	email string,
) (identity.User, error) {
	user, err := scanUser(r.db.QueryRowContext(ctx, `
		SELECT
			id, role, email, name, COALESCE(password_hash, ''),
			email_verified_at, created_at, updated_at
		FROM users
		WHERE LOWER(email) = LOWER($1)
	`, email))
	if errors.Is(err, identity.ErrUserNotFound) {
		return identity.User{}, err
	}
	if err != nil {
		return identity.User{}, fmt.Errorf("get user by email: %w", err)
	}

	return user, nil
}

func (r *Repository) CreateSession(
	ctx context.Context,
	session identity.Session,
) error {
	if err := insertSession(ctx, r.db, session); err != nil {
		return fmt.Errorf("create user session: %w", err)
	}

	return nil
}

// sessionTouchInterval is how stale a session's last_seen_at may get.
const sessionTouchInterval = "1 minute"

func (r *Repository) GetUserBySessionTokenHash(
	ctx context.Context,
	tokenHash []byte,
) (identity.User, error) {
	// Every authenticated request reads its session, so last_seen_at is
	// written at most once per sessionTouchInterval: a read-only request
	// then takes no row lock and writes no WAL.
	user, err := scanUser(r.db.QueryRowContext(ctx, `
		WITH found AS (
			SELECT
				sessions.id AS session_id,
				sessions.last_seen_at,
				users.id,
				users.role,
				users.email,
				users.name,
				COALESCE(users.password_hash, '') AS password_hash,
				users.email_verified_at,
				users.created_at,
				users.updated_at
			FROM user_sessions AS sessions
			JOIN users ON users.id = sessions.user_id
			WHERE sessions.token_hash = $1
				AND sessions.revoked_at IS NULL
				AND sessions.expires_at > NOW()
		), touched AS (
			UPDATE user_sessions
			SET last_seen_at = NOW()
			FROM found
			WHERE user_sessions.id = found.session_id
				AND found.last_seen_at < NOW() - $2::interval
		)
		SELECT
			id, role, email, name, password_hash,
			email_verified_at, created_at, updated_at
		FROM found
	`, tokenHash, sessionTouchInterval))
	if errors.Is(err, identity.ErrUserNotFound) {
		return identity.User{}, err
	}
	if err != nil {
		return identity.User{}, fmt.Errorf("get user by session token: %w", err)
	}

	return user, nil
}

func (r *Repository) RevokeSession(
	ctx context.Context,
	tokenHash []byte,
) error {
	_, err := r.db.ExecContext(ctx, `
		UPDATE user_sessions
		SET revoked_at = NOW()
		WHERE token_hash = $1
			AND revoked_at IS NULL
	`, tokenHash)
	if err != nil {
		return fmt.Errorf("revoke user session: %w", err)
	}

	return nil
}

func mapUserInsertError(err error) error {
	var pgErr *pgconn.PgError

	if errors.As(err, &pgErr) &&
		pgErr.Code == "23505" &&
		pgErr.ConstraintName == emailUniqueIndex {
		return fmt.Errorf("%w: %v", identity.ErrEmailAlreadyUsed, err)
	}

	return fmt.Errorf("create user: %w", err)
}

func (r *Repository) DeleteExpiredSessions(ctx context.Context) (int64, error) {
	result, err := r.db.ExecContext(ctx, `
                DELETE FROM user_sessions
                WHERE expires_at <= NOW()
        `)
	if err != nil {
		return 0, fmt.Errorf("delete expired user sessions: %w", err)
	}

	deleted, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("get deleted user sessions count: %w", err)
	}

	return deleted, nil
}
