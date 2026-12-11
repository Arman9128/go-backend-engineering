package storage

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/google/uuid"
)

// TestMigration025MarksLastColumnFinal runs migration 025 on existing
// boards: each board's last column becomes its only final status, and new
// boards get Done as final. The down migration removes the flag again.
func TestMigration025MarksLastColumnFinal(t *testing.T) {
	db := newPostgresTestDB(t, 24)
	ctx := context.Background()

	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, query, args...); err != nil {
			t.Fatalf("exec %q: %v", query, err)
		}
	}
	userID := uuid.New()
	exec(`INSERT INTO users (id, email, name) VALUES ($1, $2, 'Migration')`,
		userID, fmt.Sprintf("final-%s@example.com", userID))
	newBoard := func(name string) int64 {
		t.Helper()
		var id int64
		if err := db.QueryRowContext(ctx, `INSERT INTO boards (user_id, name) VALUES ($1, $2) RETURNING id`,
			userID, name).Scan(&id); err != nil {
			t.Fatalf("create board: %v", err)
		}
		return id
	}
	statusID := func(boardID int64, name string) int64 {
		t.Helper()
		var id int64
		if err := db.QueryRowContext(ctx, `SELECT id FROM board_statuses WHERE board_id = $1 AND name = $2`,
			boardID, name).Scan(&id); err != nil {
			t.Fatalf("find status %q: %v", name, err)
		}
		return id
	}

	template := newBoard("Template")
	extended := newBoard("Extended")
	exec(`INSERT INTO board_statuses (board_id, name, color, position) VALUES ($1, 'Archive', '#777777', 7)`, extended)
	reordered := newBoard("Reordered")
	exec(`UPDATE board_statuses SET position = position + 100 WHERE board_id = $1`, reordered)
	exec(`UPDATE board_statuses SET position = CASE name WHEN 'Done' THEN 0 WHEN 'Pending' THEN 6 ELSE position - 100 END
		WHERE board_id = $1`, reordered)

	apply := func(file string) {
		t.Helper()
		content, err := os.ReadFile("../../migrations/" + file)
		if err != nil {
			t.Fatalf("read migration: %v", err)
		}
		exec(string(content))
	}
	apply("025_add_final_board_status.up.sql")

	finals := func(boardID int64) []int64 {
		t.Helper()
		rows, err := db.QueryContext(ctx, `SELECT id FROM board_statuses WHERE board_id = $1 AND is_final ORDER BY id`, boardID)
		if err != nil {
			t.Fatalf("list final statuses: %v", err)
		}
		defer rows.Close()
		var ids []int64
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				t.Fatalf("scan: %v", err)
			}
			ids = append(ids, id)
		}
		return ids
	}
	for _, tc := range []struct {
		board int64
		want  string
	}{
		{template, "Done"},
		{extended, "Archive"},
		{reordered, "Pending"},
	} {
		if got := finals(tc.board); len(got) != 1 || got[0] != statusID(tc.board, tc.want) {
			t.Errorf("board %d final statuses = %v, want only %q", tc.board, got, tc.want)
		}
	}

	created := newBoard("After migration")
	if got := finals(created); len(got) != 1 || got[0] != statusID(created, "Done") {
		t.Errorf("new board final statuses = %v, want only Done", got)
	}
	if _, err := db.ExecContext(ctx, `UPDATE board_statuses SET is_final = TRUE WHERE id = $1`,
		statusID(created, "Pending")); err == nil {
		t.Error("second final status was stored, want unique violation")
	}

	apply("025_add_final_board_status.down.sql")
	var columns int
	if err := db.QueryRowContext(ctx, `
		SELECT count(*) FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = 'board_statuses' AND column_name = 'is_final'
	`).Scan(&columns); err != nil {
		t.Fatalf("inspect columns: %v", err)
	}
	if columns != 0 {
		t.Error("is_final remains after the down migration")
	}
	newBoard("After rollback")
}
