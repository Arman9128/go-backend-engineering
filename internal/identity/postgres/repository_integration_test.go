package postgres

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/Arman9128/go-backend-engineering/internal/config"
	"github.com/Arman9128/go-backend-engineering/internal/database"
	"github.com/Arman9128/go-backend-engineering/internal/identity"
	"github.com/google/uuid"
)

func TestIdentityRepositoryIntegration(t *testing.T) {
	if os.Getenv("POSTGRES_INTEGRATION") != "1" {
		t.Skip("set POSTGRES_INTEGRATION=1 to run")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}

	adminDB, err := database.NewPostgresDB(cfg)
	if err != nil {
		t.Fatalf("connect to PostgreSQL: %v", err)
	}
	defer adminDB.Close()

	schema := "identity_test_" + strconv.FormatInt(time.Now().UnixNano(), 10)

	if _, err := adminDB.ExecContext(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatalf("create test schema: %v", err)
	}

	defer func() {
		if _, err := adminDB.ExecContext(
			context.Background(),
			"DROP SCHEMA "+schema+" CASCADE",
		); err != nil {
			t.Errorf("drop test schema: %v", err)
		}
	}()

	testDB, err := database.NewPostgresDB(cfg)
	if err != nil {
		t.Fatalf("connect to test schema: %v", err)
	}
	testDB.SetMaxOpenConns(1)
	defer testDB.Close()

	if _, err := testDB.ExecContext(ctx, "SET search_path TO "+schema); err != nil {
		t.Fatalf("set test schema search_path: %v", err)
	}

	migrations, err := filepath.Glob("../../../migrations/*.up.sql")
	if err != nil {
		t.Fatalf("find migrations: %v", err)
	}
	if len(migrations) != 26 {
		t.Fatalf("migration files = %d, want 26", len(migrations))
	}

	for _, migration := range migrations {
		content, err := os.ReadFile(migration)
		if err != nil {
			t.Fatalf("read migration %s: %v", migration, err)
		}

		if _, err := testDB.ExecContext(ctx, string(content)); err != nil {
			t.Fatalf("apply migration %s: %v", migration, err)
		}
	}

	repository := NewRepository(testDB)
	now := time.Now().UTC().Truncate(time.Microsecond)

	user := identity.User{
		ID:           uuid.New(),
		Role:         identity.RoleUser,
		Email:        "integration@example.com",
		Name:         "Integration User",
		PasswordHash: "integration-password-hash",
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

	session.TokenHash[0] = 1

	t.Run("registration creates user and session atomically", func(t *testing.T) {
		if err := repository.CreateUserAndSession(ctx, user, session); err != nil {
			t.Fatalf("CreateUserAndSession: %v", err)
		}

		got, err := repository.GetUserByEmail(ctx, "INTEGRATION@example.com")
		if err != nil {
			t.Fatalf("GetUserByEmail: %v", err)
		}

		if got.ID != user.ID {
			t.Fatalf("user ID = %s, want %s", got.ID, user.ID)
		}
		if got.Email != user.Email {
			t.Fatalf("user email = %q, want %q", got.Email, user.Email)
		}
		if got.Role != user.Role {
			t.Fatalf("user role = %q, want %q", got.Role, user.Role)
		}

		var boardName string
		var isDefault bool
		err = testDB.QueryRowContext(ctx, `
			SELECT name, is_default
			FROM boards
			WHERE user_id = $1
		`, user.ID).Scan(&boardName, &isDefault)
		if err != nil {
			t.Fatalf("read default board: %v", err)
		}
		if boardName != "My Board" {
			t.Fatalf("default board name = %q, want %q", boardName, "My Board")
		}
		if !isDefault {
			t.Fatal("default board is_default = false, want true")
		}
	})

	t.Run("active session authenticates and updates last seen", func(t *testing.T) {
		oldLastSeenAt := now.Add(-time.Hour)
		_, err := testDB.ExecContext(ctx, `
			UPDATE user_sessions
			SET last_seen_at = $1
			WHERE id = $2
		`, oldLastSeenAt, session.ID)
		if err != nil {
			t.Fatalf("set old last_seen_at: %v", err)
		}

		got, err := repository.GetUserBySessionTokenHash(ctx, session.TokenHash)
		if err != nil {
			t.Fatalf("GetUserBySessionTokenHash: %v", err)
		}

		if got.ID != user.ID {
			t.Fatalf("authenticated user ID = %s, want %s", got.ID, user.ID)
		}
		if got.Role != user.Role {
			t.Fatalf("authenticated user role = %q, want %q", got.Role, user.Role)
		}

		var lastSeenAt time.Time
		err = testDB.QueryRowContext(ctx, `
			SELECT last_seen_at
			FROM user_sessions
			WHERE id = $1
		`, session.ID).Scan(&lastSeenAt)
		if err != nil {
			t.Fatalf("read last_seen_at: %v", err)
		}

		if !lastSeenAt.After(oldLastSeenAt) {
			t.Fatalf("last_seen_at = %v, want after %v", lastSeenAt, oldLastSeenAt)
		}
	})

	t.Run("recently seen session is not written again", func(t *testing.T) {
		var recentLastSeenAt time.Time
		err := testDB.QueryRowContext(ctx, `
			UPDATE user_sessions
			SET last_seen_at = NOW() - INTERVAL '10 seconds'
			WHERE id = $1
			RETURNING last_seen_at
		`, session.ID).Scan(&recentLastSeenAt)
		if err != nil {
			t.Fatalf("set recent last_seen_at: %v", err)
		}

		if _, err := repository.GetUserBySessionTokenHash(ctx, session.TokenHash); err != nil {
			t.Fatalf("GetUserBySessionTokenHash: %v", err)
		}

		var lastSeenAt time.Time
		if err := testDB.QueryRowContext(ctx, `
			SELECT last_seen_at
			FROM user_sessions
			WHERE id = $1
		`, session.ID).Scan(&lastSeenAt); err != nil {
			t.Fatalf("read last_seen_at: %v", err)
		}
		if !lastSeenAt.Equal(recentLastSeenAt) {
			t.Fatalf("last_seen_at = %v, want unchanged %v", lastSeenAt, recentLastSeenAt)
		}
	})

	t.Run("duplicate email is rejected", func(t *testing.T) {
		duplicateUser := user
		duplicateUser.ID = uuid.New()
		duplicateUser.Email = "INTEGRATION@example.com"

		duplicateSession := session
		duplicateSession.ID = uuid.New()
		duplicateSession.TokenHash = make([]byte, 32)
		duplicateSession.TokenHash[0] = 2
		duplicateSession.UserID = duplicateUser.ID

		err := repository.CreateUserAndSession(ctx, duplicateUser, duplicateSession)
		if !errors.Is(err, identity.ErrEmailAlreadyUsed) {
			t.Fatalf("error = %v, want ErrEmailAlreadyUsed", err)
		}

		var count int
		err = testDB.QueryRowContext(ctx, `
			SELECT COUNT(*)
			FROM users
			WHERE LOWER(email) = LOWER($1)
		`, user.Email).Scan(&count)
		if err != nil {
			t.Fatalf("count users: %v", err)
		}
		if count != 1 {
			t.Fatalf("users with duplicate email = %d, want 1", count)
		}
	})

	t.Run("revoked session cannot authenticate", func(t *testing.T) {
		if err := repository.RevokeSession(ctx, session.TokenHash); err != nil {
			t.Fatalf("RevokeSession: %v", err)
		}

		_, err := repository.GetUserBySessionTokenHash(ctx, session.TokenHash)
		if !errors.Is(err, identity.ErrUserNotFound) {
			t.Fatalf("error = %v, want ErrUserNotFound", err)
		}
	})

	t.Run("expired session cannot authenticate", func(t *testing.T) {
		expiredSession := identity.Session{
			ID:        uuid.New(),
			UserID:    user.ID,
			TokenHash: make([]byte, 32),
			CreatedAt: now.Add(-48 * time.Hour),
			ExpiresAt: now.Add(-24 * time.Hour),
		}
		expiredSession.TokenHash[0] = 3

		if err := repository.CreateSession(ctx, expiredSession); err != nil {
			t.Fatalf("CreateSession: %v", err)
		}

		_, err := repository.GetUserBySessionTokenHash(ctx, expiredSession.TokenHash)
		if !errors.Is(err, identity.ErrUserNotFound) {
			t.Fatalf("error = %v, want ErrUserNotFound", err)
		}
	})

	t.Run("missing user returns ErrUserNotFound", func(t *testing.T) {
		_, err := repository.GetUserByEmail(ctx, "missing@example.com")
		if !errors.Is(err, identity.ErrUserNotFound) {
			t.Fatalf("error = %v, want ErrUserNotFound", err)
		}
	})

}
