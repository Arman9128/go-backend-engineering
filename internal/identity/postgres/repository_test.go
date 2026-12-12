package postgres

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/Arman9128/go-backend-engineering/internal/identity"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
)

func newTestRepository(t *testing.T) (*Repository, sqlmock.Sqlmock) {
	t.Helper()

	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create sqlmock database: %v", err)
	}

	t.Cleanup(func() {
		mock.ExpectClose()
		if err := db.Close(); err != nil {
			t.Errorf("close sqlmock database: %v", err)
		}
	})

	return NewRepository(db), mock
}

func testIdentityData() (identity.User, identity.Session) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)

	user := identity.User{
		ID:           uuid.New(),
		Role:         identity.RoleUser,
		Email:        "user@example.com",
		Name:         "Test User",
		PasswordHash: "test-password-hash",
		CreatedAt:    now,
		UpdatedAt:    now,
	}

	session := identity.Session{
		ID:        uuid.New(),
		UserID:    user.ID,
		TokenHash: make([]byte, 32),
		ExpiresAt: now.Add(24 * time.Hour),
		CreatedAt: now,
	}

	return user, session
}

func TestCreateUserAndSession(t *testing.T) {
	repository, mock := newTestRepository(t)
	user, session := testIdentityData()

	mock.ExpectBegin()

	mock.ExpectExec("INSERT INTO users").
		WithArgs(
			user.ID,
			user.Role,
			user.Email,
			user.Name,
			user.PasswordHash,
			user.EmailVerifiedAt,
			user.CreatedAt,
			user.UpdatedAt,
		).
		WillReturnResult(sqlmock.NewResult(0, 1))

	mock.ExpectQuery("INSERT INTO boards").
		WithArgs(user.ID).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(int64(7)))

	mock.ExpectExec("INSERT INTO board_members").
		WithArgs(int64(7), user.ID).
		WillReturnResult(sqlmock.NewResult(0, 1))

	mock.ExpectExec("INSERT INTO user_sessions").
		WithArgs(
			session.ID,
			session.UserID,
			session.TokenHash,
			session.ExpiresAt,
			session.CreatedAt,
		).
		WillReturnResult(sqlmock.NewResult(0, 1))

	mock.ExpectCommit()

	if err := repository.CreateUserAndSession(
		context.Background(),
		user,
		session,
	); err != nil {
		t.Fatalf("CreateUserAndSession() error = %v", err)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet SQL expectations: %v", err)
	}
}

func TestCreateUserAndSessionRollsBackWhenSessionInsertFails(t *testing.T) {
	repository, mock := newTestRepository(t)
	user, session := testIdentityData()

	mock.ExpectBegin()

	mock.ExpectExec("INSERT INTO users").
		WithArgs(
			user.ID,
			user.Role,
			user.Email,
			user.Name,
			user.PasswordHash,
			user.EmailVerifiedAt,
			user.CreatedAt,
			user.UpdatedAt,
		).
		WillReturnResult(sqlmock.NewResult(0, 1))

	mock.ExpectQuery("INSERT INTO boards").
		WithArgs(user.ID).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(int64(7)))

	mock.ExpectExec("INSERT INTO board_members").
		WithArgs(int64(7), user.ID).
		WillReturnResult(sqlmock.NewResult(0, 1))

	mock.ExpectExec("INSERT INTO user_sessions").
		WithArgs(
			session.ID,
			session.UserID,
			session.TokenHash,
			session.ExpiresAt,
			session.CreatedAt,
		).
		WillReturnError(errors.New("session insert failed"))

	mock.ExpectRollback()

	err := repository.CreateUserAndSession(
		context.Background(),
		user,
		session,
	)
	if err == nil {
		t.Fatal("expected an error when session insert fails")
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet SQL expectations: %v", err)
	}
}

func TestCreateUserAndSessionRollsBackWhenBoardInsertFails(t *testing.T) {
	repository, mock := newTestRepository(t)
	user, session := testIdentityData()
	boardErr := errors.New("board insert failed")

	mock.ExpectBegin()

	mock.ExpectExec("INSERT INTO users").
		WithArgs(
			user.ID,
			user.Role,
			user.Email,
			user.Name,
			user.PasswordHash,
			user.EmailVerifiedAt,
			user.CreatedAt,
			user.UpdatedAt,
		).
		WillReturnResult(sqlmock.NewResult(0, 1))

	mock.ExpectQuery("INSERT INTO boards").
		WithArgs(user.ID).
		WillReturnError(boardErr)

	mock.ExpectRollback()

	err := repository.CreateUserAndSession(
		context.Background(),
		user,
		session,
	)
	if !errors.Is(err, boardErr) {
		t.Fatalf("error = %v, want wrapped board insert error", err)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet SQL expectations: %v", err)
	}
}

func TestCreateUserAndSessionMapsDuplicateEmail(t *testing.T) {
	repository, mock := newTestRepository(t)
	user, session := testIdentityData()

	mock.ExpectBegin()

	mock.ExpectExec("INSERT INTO users").
		WithArgs(
			user.ID,
			user.Role,
			user.Email,
			user.Name,
			user.PasswordHash,
			user.EmailVerifiedAt,
			user.CreatedAt,
			user.UpdatedAt,
		).
		WillReturnError(&pgconn.PgError{
			Code:           "23505",
			ConstraintName: emailUniqueIndex,
		})

	mock.ExpectRollback()

	err := repository.CreateUserAndSession(
		context.Background(),
		user,
		session,
	)
	if !errors.Is(err, identity.ErrEmailAlreadyUsed) {
		t.Fatalf("expected ErrEmailAlreadyUsed, got %v", err)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet SQL expectations: %v", err)
	}
}

func TestGetUserByEmail(t *testing.T) {
	repository, mock := newTestRepository(t)
	user, _ := testIdentityData()

	mock.ExpectQuery("SELECT").
		WithArgs(user.Email).
		WillReturnRows(
			sqlmock.NewRows([]string{
				"id",
				"role",
				"email",
				"name",
				"password_hash",
				"email_verified_at",
				"created_at",
				"updated_at",
			}).AddRow(
				user.ID,
				user.Role,
				user.Email,
				user.Name,
				user.PasswordHash,
				nil,
				user.CreatedAt,
				user.UpdatedAt,
			),
		)

	got, err := repository.GetUserByEmail(context.Background(), user.Email)
	if err != nil {
		t.Fatalf("GetUserByEmail() error = %v", err)
	}

	if got.ID != user.ID || got.Email != user.Email || got.Name != user.Name {
		t.Errorf("GetUserByEmail() = %+v, want user %+v", got, user)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet SQL expectations: %v", err)
	}
}

func TestGetUserByEmailNotFound(t *testing.T) {
	repository, mock := newTestRepository(t)

	mock.ExpectQuery("SELECT").
		WithArgs("missing@example.com").
		WillReturnError(sql.ErrNoRows)

	_, err := repository.GetUserByEmail(
		context.Background(),
		"missing@example.com",
	)
	if !errors.Is(err, identity.ErrUserNotFound) {
		t.Fatalf("expected ErrUserNotFound, got %v", err)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet SQL expectations: %v", err)
	}
}

func TestCreateSession(t *testing.T) {
	repository, mock := newTestRepository(t)
	_, session := testIdentityData()

	mock.ExpectExec("INSERT INTO user_sessions").
		WithArgs(
			session.ID,
			session.UserID,
			session.TokenHash,
			session.ExpiresAt,
			session.CreatedAt,
		).
		WillReturnResult(sqlmock.NewResult(0, 1))

	if err := repository.CreateSession(context.Background(), session); err != nil {
		t.Fatalf("CreateSession() error = %v", err)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet SQL expectations: %v", err)
	}
}

func TestGetUserBySessionTokenHash(t *testing.T) {
	repository, mock := newTestRepository(t)
	user, session := testIdentityData()

	mock.ExpectQuery("WITH found AS").
		WithArgs(session.TokenHash, sessionTouchInterval).
		WillReturnRows(
			sqlmock.NewRows([]string{
				"id",
				"role",
				"email",
				"name",
				"password_hash",
				"email_verified_at",
				"created_at",
				"updated_at",
			}).AddRow(
				user.ID,
				user.Role,
				user.Email,
				user.Name,
				user.PasswordHash,
				nil,
				user.CreatedAt,
				user.UpdatedAt,
			),
		)

	got, err := repository.GetUserBySessionTokenHash(
		context.Background(),
		session.TokenHash,
	)
	if err != nil {
		t.Fatalf("GetUserBySessionTokenHash() error = %v", err)
	}

	if got.ID != user.ID {
		t.Errorf("user ID = %s, want %s", got.ID, user.ID)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet SQL expectations: %v", err)
	}
}

func TestGetUserBySessionTokenHashNotFound(t *testing.T) {
	repository, mock := newTestRepository(t)

	mock.ExpectQuery("WITH found AS").
		WithArgs(make([]byte, 32), sessionTouchInterval).
		WillReturnError(sql.ErrNoRows)

	_, err := repository.GetUserBySessionTokenHash(
		context.Background(),
		make([]byte, 32),
	)
	if !errors.Is(err, identity.ErrUserNotFound) {
		t.Fatalf("expected ErrUserNotFound, got %v", err)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet SQL expectations: %v", err)
	}
}

func TestRevokeSession(t *testing.T) {
	repository, mock := newTestRepository(t)
	_, session := testIdentityData()

	mock.ExpectExec("UPDATE user_sessions").
		WithArgs(session.TokenHash).
		WillReturnResult(sqlmock.NewResult(0, 1))

	if err := repository.RevokeSession(
		context.Background(),
		session.TokenHash,
	); err != nil {
		t.Fatalf("RevokeSession() error = %v", err)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet SQL expectations: %v", err)
	}
}

func TestCreateUserAndSessionBeginTransactionFails(t *testing.T) {
	repository, mock := newTestRepository(t)

	beginErr := errors.New("database unavailable")
	mock.ExpectBegin().WillReturnError(beginErr)

	user, session := testIdentityData()
	err := repository.CreateUserAndSession(
		context.Background(),
		user,
		session,
	)

	if !errors.Is(err, beginErr) {
		t.Fatalf("error = %v, want wrapped begin error", err)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet SQL expectations: %v", err)
	}
}

func TestCreateUserAndSessionCommitFails(t *testing.T) {
	repository, mock := newTestRepository(t)
	user, session := testIdentityData()

	mock.ExpectBegin()

	mock.ExpectExec("INSERT INTO users").
		WithArgs(
			user.ID,
			user.Role,
			user.Email,
			user.Name,
			user.PasswordHash,
			user.EmailVerifiedAt,
			user.CreatedAt,
			user.UpdatedAt,
		).
		WillReturnResult(sqlmock.NewResult(0, 1))

	mock.ExpectQuery("INSERT INTO boards").
		WithArgs(user.ID).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(int64(7)))

	mock.ExpectExec("INSERT INTO board_members").
		WithArgs(int64(7), user.ID).
		WillReturnResult(sqlmock.NewResult(0, 1))

	mock.ExpectExec("INSERT INTO user_sessions").
		WithArgs(
			session.ID,
			session.UserID,
			session.TokenHash,
			session.ExpiresAt,
			session.CreatedAt,
		).
		WillReturnResult(sqlmock.NewResult(0, 1))

	commitErr := errors.New("commit failed")
	mock.ExpectCommit().WillReturnError(commitErr)

	err := repository.CreateUserAndSession(
		context.Background(),
		user,
		session,
	)

	if !errors.Is(err, commitErr) {
		t.Fatalf("error = %v, want wrapped commit error", err)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet SQL expectations: %v", err)
	}
}

func TestMapUserInsertErrorDoesNotMapOtherUniqueConstraints(t *testing.T) {
	originalErr := &pgconn.PgError{
		Code:           "23505",
		ConstraintName: "users_pkey",
	}

	err := mapUserInsertError(originalErr)

	if errors.Is(err, identity.ErrEmailAlreadyUsed) {
		t.Fatal("unexpected ErrEmailAlreadyUsed for a different unique constraint")
	}

	var got *pgconn.PgError
	if !errors.As(err, &got) {
		t.Fatalf("error = %v, want wrapped PostgreSQL error", err)
	}

	if got.ConstraintName != "users_pkey" {
		t.Errorf("constraint = %q, want users_pkey", got.ConstraintName)
	}
}

func TestDeleteExpiredSessions(t *testing.T) {
	repository, mock := newTestRepository(t)

	mock.ExpectExec("DELETE FROM user_sessions\\s+WHERE expires_at <= NOW\\(\\)").
		WillReturnResult(sqlmock.NewResult(0, 3))

	deleted, err := repository.DeleteExpiredSessions(context.Background())
	if err != nil {
		t.Fatalf("delete expired sessions: %v", err)
	}

	if deleted != 3 {
		t.Errorf("deleted = %d, want 3", deleted)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet SQL expectations: %v", err)
	}
}

func TestDeleteExpiredSessionsReturnsDatabaseError(t *testing.T) {
	repository, mock := newTestRepository(t)
	databaseErr := errors.New("database unavailable")

	mock.ExpectExec("DELETE FROM user_sessions\\s+WHERE expires_at <= NOW\\(\\)").
		WillReturnError(databaseErr)

	deleted, err := repository.DeleteExpiredSessions(context.Background())
	if !errors.Is(err, databaseErr) {
		t.Fatalf("error = %v, want wrapped database error", err)
	}

	if deleted != 0 {
		t.Errorf("deleted = %d, want 0", deleted)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet SQL expectations: %v", err)
	}
}
