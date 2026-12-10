package storage

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// TestMigration017AppliesDevelopmentWorkflow runs migration 017 on boards
// with the legacy columns, a custom column, and the new template.
func TestMigration017AppliesDevelopmentWorkflow(t *testing.T) {
	db := newPostgresTestDB(t, 16)
	ctx := context.Background()

	userID := uuid.New()
	if _, err := db.ExecContext(ctx, `INSERT INTO users (id, email, name) VALUES ($1, $2, 'Migration')`,
		userID, fmt.Sprintf("migration-%s@example.com", userID)); err != nil {
		t.Fatalf("create user: %v", err)
	}
	newBoard := func(name string) int64 {
		t.Helper()
		var id int64
		if err := db.QueryRowContext(ctx, `INSERT INTO boards (user_id, name) VALUES ($1, $2) RETURNING id`,
			userID, name).Scan(&id); err != nil {
			t.Fatalf("create board: %v", err)
		}
		return id
	}
	status := func(boardID int64, name string) int64 {
		t.Helper()
		var id int64
		if err := db.QueryRowContext(ctx, `SELECT id FROM board_statuses WHERE board_id = $1 AND name = $2`,
			boardID, name).Scan(&id); err != nil {
			t.Fatalf("find status %q of board %d: %v", name, boardID, err)
		}
		return id
	}
	addTask := func(boardID, statusID int64, name string, position int) int64 {
		t.Helper()
		var id int64
		if err := db.QueryRowContext(ctx, `
			INSERT INTO tasks (user_id, board_id, status_id, name, position)
			VALUES ($1, $2, $3, $4, $5) RETURNING id
		`, userID, boardID, statusID, name, position).Scan(&id); err != nil {
			t.Fatalf("create task %q: %v", name, err)
		}
		return id
	}

	// A board with the legacy columns of migration 014 and a custom one.
	legacy := newBoard("Legacy")
	if _, err := db.ExecContext(ctx, `DELETE FROM board_statuses WHERE board_id = $1`, legacy); err != nil {
		t.Fatalf("clear template: %v", err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO board_statuses (board_id, name, color, position, is_initial)
		VALUES ($1, 'Pending', '#111111', 0, TRUE), ($1, 'In progress', '#222222', 1, FALSE),
		       ($1, 'Completed', '#333333', 2, FALSE), ($1, 'Failed', '#444444', 3, FALSE),
		       ($1, 'Rejected', '#555555', 4, FALSE), ($1, 'TEST', '#666666', 5, FALSE)
	`, legacy); err != nil {
		t.Fatalf("create legacy columns: %v", err)
	}
	pending := addTask(legacy, status(legacy, "Pending"), "pending", 0)
	progressA := addTask(legacy, status(legacy, "In progress"), "progress a", 0)
	progressB := addTask(legacy, status(legacy, "In progress"), "progress b", 1)
	completed := addTask(legacy, status(legacy, "Completed"), "completed", 0)
	failed := addTask(legacy, status(legacy, "Failed"), "failed", 0)
	rejected := addTask(legacy, status(legacy, "Rejected"), "rejected", 0)
	custom := addTask(legacy, status(legacy, "TEST"), "custom", 0)

	// A board that already has the template keeps its tasks where they are.
	current := newBoard("Current")
	testing := status(current, "Testing")
	inTesting := addTask(current, testing, "in testing", 0)

	migration, err := os.ReadFile("../../migrations/017_apply_development_workflow.up.sql")
	if err != nil {
		t.Fatalf("read migration: %v", err)
	}
	if _, err := db.ExecContext(ctx, string(migration)); err != nil {
		t.Fatalf("apply migration 017: %v", err)
	}

	want := []string{"Pending", "Assigned", "In Development", "Code Review", "Testing", "Returned", "Done"}
	for _, boardID := range []int64{legacy, current} {
		rows, err := db.QueryContext(ctx, `
			SELECT name, position, is_initial FROM board_statuses WHERE board_id = $1 ORDER BY position
		`, boardID)
		if err != nil {
			t.Fatalf("list statuses: %v", err)
		}
		var got []string
		for rows.Next() {
			var (
				name     string
				position int
				initial  bool
			)
			if err := rows.Scan(&name, &position, &initial); err != nil {
				t.Fatalf("scan status: %v", err)
			}
			if position != len(got) || initial != (name == "Pending") {
				t.Errorf("board %d status %q at %d, initial %v", boardID, name, position, initial)
			}
			got = append(got, name)
		}
		rows.Close()
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("board %d statuses = %v, want %v", boardID, got, want)
		}
	}

	column := func(boardID int64, name string) []int64 {
		t.Helper()
		rows, err := db.QueryContext(ctx, `
			SELECT t.id FROM tasks AS t JOIN board_statuses AS s ON s.id = t.status_id
			WHERE s.board_id = $1 AND s.name = $2 ORDER BY t.position, t.id
		`, boardID, name)
		if err != nil {
			t.Fatalf("list column %q: %v", name, err)
		}
		defer rows.Close()
		var ids []int64
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				t.Fatalf("scan task: %v", err)
			}
			ids = append(ids, id)
		}
		return ids
	}
	assertIDs(t, "Pending", column(legacy, "Pending"), []int64{pending, custom})
	assertIDs(t, "In Development", column(legacy, "In Development"), []int64{progressA, progressB})
	assertIDs(t, "Returned", column(legacy, "Returned"), []int64{failed, rejected})
	assertIDs(t, "Done", column(legacy, "Done"), []int64{completed})
	assertIDs(t, "Testing", column(current, "Testing"), []int64{inTesting})

	var color string
	if err := db.QueryRowContext(ctx, `SELECT color FROM board_statuses WHERE board_id = $1 AND name = 'Pending'`,
		legacy).Scan(&color); err != nil || color != "#8490a3" {
		t.Errorf("Pending color = %q (%v), want the template color", color, err)
	}

	// Every moved task records the move; tasks that stayed do not.
	var moved int
	var details sql.NullString
	if err := db.QueryRowContext(ctx, `
		SELECT COUNT(*), MAX(details::text) FILTER (WHERE task_id = $1)
		FROM task_activity WHERE action = 'moved' AND details->>'reason' = 'workflow_migrated'
	`, failed).Scan(&moved, &details); err != nil {
		t.Fatalf("count moves: %v", err)
	}
	if moved != 6 {
		t.Errorf("migration moves = %d, want 6", moved)
	}
	if !details.Valid || !strings.Contains(details.String, `"old_status": "Failed"`) || !strings.Contains(details.String, `"new_status": "Returned"`) {
		t.Errorf("failed task move = %v", details)
	}
}
