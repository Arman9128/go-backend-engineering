package storage

import (
	"errors"
	"testing"

	"github.com/Arman9128/go-backend-engineering/internal/task"
)

func TestPostgresStorageListBoardsPage(t *testing.T) {
	f := newStorageFixture(t)
	userID := f.createUser("pager")
	other := f.createUser("pager-other")
	for _, name := range []string{"One", "Two", "Three"} {
		f.createBoard(userID, name)
	}
	f.createBoard(other, "Foreign")

	boards, total, err := f.storage.ListBoardsPageContext(f.ctx, task.Actor{ID: userID}, 2, 0)
	if err != nil || total != 3 || len(boards) != 2 || boards[0].Name != "Three" || boards[1].Name != "Two" {
		t.Fatalf("first page = %+v, %d, %v", boards, total, err)
	}
	boards, _, err = f.storage.ListBoardsPageContext(f.ctx, task.Actor{ID: userID}, 2, 2)
	if err != nil || len(boards) != 1 || boards[0].Name != "One" || boards[0].Role != task.BoardRoleOwner {
		t.Fatalf("second page = %+v, %v", boards, err)
	}

	admin := task.Actor{ID: f.createUser("pager-admin"), Admin: true}
	boards, total, err = f.storage.ListBoardsPageContext(f.ctx, admin, 10, 0)
	if err != nil || total < 4 || len(boards) < 4 || boards[0].Role != "" {
		t.Fatalf("admin page = %d boards, total %d, %v", len(boards), total, err)
	}
}

func TestPostgresStorageRenameBoard(t *testing.T) {
	b := newAssigneeBoard(t)

	if _, err := b.storage.RenameBoardContext(b.ctx, task.Actor{ID: b.editor}, b.board.ID, "Editor"); !errors.Is(err, task.ErrForbidden) {
		t.Fatalf("editor rename error = %v, want ErrForbidden", err)
	}
	if _, err := b.storage.RenameBoardContext(b.ctx, task.Actor{ID: b.stranger}, b.board.ID, "Stranger"); !errors.Is(err, task.ErrBoardNotFound) {
		t.Fatalf("stranger rename error = %v, want ErrBoardNotFound", err)
	}

	renamed, err := b.storage.RenameBoardContext(b.ctx, task.Actor{ID: b.owner}, b.board.ID, "Renamed")
	if err != nil || renamed.Name != "Renamed" || renamed.Role != task.BoardRoleOwner || !renamed.UpdatedAt.After(b.board.UpdatedAt) {
		t.Fatalf("owner rename = %+v, %v", renamed, err)
	}

	admin := task.Actor{ID: b.createUser("rename-admin"), Admin: true}
	renamed, err = b.storage.RenameBoardContext(b.ctx, admin, b.board.ID, "By admin")
	if err != nil || renamed.Name != "By admin" || renamed.Role != "" {
		t.Fatalf("admin rename = %+v, %v", renamed, err)
	}

	var name string
	if err := b.db.QueryRowContext(b.ctx, `
		SELECT payload->>'name' FROM outbox_events
		WHERE aggregate_type = 'board' AND aggregate_id = $1 AND event_type = 'board.updated'
		ORDER BY id DESC LIMIT 1
	`, b.board.ID).Scan(&name); err != nil || name != "By admin" {
		t.Fatalf("board.updated name = %q, %v", name, err)
	}
}

func TestPostgresStorageDeleteBoard(t *testing.T) {
	b := newAssigneeBoard(t)
	created, err := b.create("Doomed", &b.editor)
	if err != nil {
		t.Fatalf("create task: %v", err)
	}
	if _, err := b.storage.AddTaskCommentContext(b.ctx, task.Actor{ID: b.editor}, created.ID, "<p>bye</p>"); err != nil {
		t.Fatalf("add comment: %v", err)
	}

	if err := b.storage.DeleteBoardContext(b.ctx, task.Actor{ID: b.editor}, b.board.ID); !errors.Is(err, task.ErrForbidden) {
		t.Fatalf("editor delete error = %v, want ErrForbidden", err)
	}
	if err := b.storage.DeleteBoardContext(b.ctx, task.Actor{ID: b.stranger}, b.board.ID); !errors.Is(err, task.ErrBoardNotFound) {
		t.Fatalf("stranger delete error = %v, want ErrBoardNotFound", err)
	}

	if err := b.storage.DeleteBoardContext(b.ctx, task.Actor{ID: b.owner}, b.board.ID); err != nil {
		t.Fatalf("owner delete: %v", err)
	}
	for table, query := range map[string]string{
		"boards":         `SELECT COUNT(*) FROM boards WHERE id = $1`,
		"tasks":          `SELECT COUNT(*) FROM tasks WHERE board_id = $1`,
		"board_members":  `SELECT COUNT(*) FROM board_members WHERE board_id = $1`,
		"board_statuses": `SELECT COUNT(*) FROM board_statuses WHERE board_id = $1`,
	} {
		var count int
		if err := b.db.QueryRowContext(b.ctx, query, b.board.ID).Scan(&count); err != nil || count != 0 {
			t.Errorf("%s left = %d, %v", table, count, err)
		}
	}

	var comments int
	if err := b.db.QueryRowContext(b.ctx, `SELECT COUNT(*) FROM task_comments WHERE task_id = $1`, created.ID).Scan(&comments); err != nil || comments != 0 {
		t.Errorf("task_comments left = %d, %v", comments, err)
	}

	var members []string
	rows, err := b.db.QueryContext(b.ctx, `
		SELECT jsonb_array_elements_text(payload->'member_ids') FROM outbox_events
		WHERE aggregate_type = 'board' AND aggregate_id = $1 AND event_type = 'board.deleted'
	`, b.board.ID)
	if err != nil {
		t.Fatalf("read board.deleted: %v", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatalf("scan member: %v", err)
		}
		members = append(members, id)
	}
	if len(members) != 3 {
		t.Errorf("board.deleted member_ids = %v, want owner, editor and viewer", members)
	}

	if err := b.storage.DeleteBoardContext(b.ctx, task.Actor{ID: b.owner}, b.board.ID); !errors.Is(err, task.ErrBoardNotFound) {
		t.Errorf("second delete error = %v, want ErrBoardNotFound", err)
	}
}

func TestPostgresStorageDefaultBoardCannotBeDeleted(t *testing.T) {
	f := newStorageFixture(t)
	userID := f.createUser("default-keeper")
	defaultTask := f.saveTask(userID, 0, "on the default board")

	admin := task.Actor{ID: f.createUser("default-admin"), Admin: true}
	for _, actor := range []task.Actor{{ID: userID}, admin} {
		if err := f.storage.DeleteBoardContext(f.ctx, actor, defaultTask.BoardID); !errors.Is(err, task.ErrDefaultBoard) {
			t.Errorf("delete by %+v error = %v, want ErrDefaultBoard", actor, err)
		}
	}
}
