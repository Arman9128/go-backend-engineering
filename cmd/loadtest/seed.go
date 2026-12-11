package main

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/Arman9128/go-backend-engineering/internal/identity"
)

// password is every seeded user's password, for the login phase.
const password = "loadtest-password"

type seededUser struct {
	id    uuid.UUID
	email string
	token string
	team  int
}

type seededTeam struct {
	boardID int64
	members []int
}

type world struct {
	users []seededUser
	teams []seededTeam
}

// seed writes users, their sessions and one board per team, with 20 tasks
// over its first four columns, straight into the database: sign-up and
// sign-in are not part of the steady load.
func seed(ctx context.Context, db *sql.DB, userCount, teamSize int) (world, error) {
	hash, err := identity.HashPassword(password)
	if err != nil {
		return world{}, err
	}

	now := time.Now().UTC()
	w := world{users: make([]seededUser, userCount)}
	var (
		ids, emails, names []string
		sessionIDs, owners []string
		hashes             [][]byte
		expires            []time.Time
	)
	for i := range w.users {
		session, token, err := identity.NewSession(uuid.New(), now)
		if err != nil {
			return world{}, err
		}
		user := seededUser{id: session.UserID, email: fmt.Sprintf("load-%d@loadtest.local", i), token: token, team: i / teamSize}
		w.users[i] = user
		ids = append(ids, user.id.String())
		emails = append(emails, user.email)
		names = append(names, fmt.Sprintf("Load user %d", i))
		sessionIDs = append(sessionIDs, session.ID.String())
		owners = append(owners, user.id.String())
		hashes = append(hashes, session.TokenHash)
		expires = append(expires, session.ExpiresAt)
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return world{}, err
	}
	defer tx.Rollback()

	steps := []struct {
		name  string
		query string
		args  []any
	}{
		{"users", `
			INSERT INTO users (id, role, email, name, password_hash, email_verified_at, created_at, updated_at)
			SELECT id::uuid, 'user', email, name, $4, $5, $5, $5
			FROM unnest($1::text[], $2::text[], $3::text[]) AS u(id, email, name)
		`, []any{ids, emails, names, hash, now}},
		{"sessions", `
			INSERT INTO user_sessions (id, user_id, token_hash, expires_at, created_at)
			SELECT id::uuid, user_id::uuid, token_hash, expires_at, $5
			FROM unnest($1::text[], $2::text[], $3::bytea[], $4::timestamptz[]) AS s(id, user_id, token_hash, expires_at)
		`, []any{sessionIDs, owners, hashes, expires, now}},
	}
	for _, step := range steps {
		if _, err := tx.ExecContext(ctx, step.query, step.args...); err != nil {
			return world{}, fmt.Errorf("seed %s: %w", step.name, err)
		}
	}

	teamCount := (userCount + teamSize - 1) / teamSize
	w.teams = make([]seededTeam, teamCount)
	for team := range w.teams {
		first := team * teamSize
		last := min(first+teamSize, userCount)
		owner := w.users[first]

		var boardID int64
		if err := tx.QueryRowContext(ctx, `
			INSERT INTO boards (user_id, name, is_default) VALUES ($1, $2, FALSE) RETURNING id
		`, owner.id, fmt.Sprintf("loadtest-%d", team)).Scan(&boardID); err != nil {
			return world{}, fmt.Errorf("seed board: %w", err)
		}
		var memberIDs []string
		for i := first; i < last; i++ {
			memberIDs = append(memberIDs, w.users[i].id.String())
			w.teams[team].members = append(w.teams[team].members, i)
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO board_members (board_id, user_id, role)
			SELECT $1, id::uuid, CASE WHEN id::uuid = $2 THEN 'owner' ELSE 'editor' END
			FROM unnest($3::text[]) AS m(id)
		`, boardID, owner.id, memberIDs); err != nil {
			return world{}, fmt.Errorf("seed members: %w", err)
		}
		w.teams[team].boardID = boardID
	}

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO tasks (user_id, board_id, status_id, name, description, priority, position)
		SELECT b.user_id, b.id, s.id, 'Seed task ' || s.position || '.' || g, '', 'medium', g
		FROM boards AS b
		JOIN board_statuses AS s ON s.board_id = b.id AND s.position < 4
		CROSS JOIN generate_series(0, 4) AS g
		WHERE b.name LIKE 'loadtest-%'
	`); err != nil {
		return world{}, fmt.Errorf("seed tasks: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return world{}, err
	}
	if _, err := db.ExecContext(ctx, `ANALYZE`); err != nil {
		return world{}, fmt.Errorf("analyze: %w", err)
	}
	return w, nil
}
