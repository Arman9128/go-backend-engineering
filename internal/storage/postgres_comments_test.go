package storage

import (
	"errors"
	"testing"

	"github.com/Arman9128/go-backend-engineering/internal/task"
)

func TestPostgresStorageTaskComments(t *testing.T) {
	b := newAssigneeBoard(t)
	created, err := b.create("Discussed", nil)
	if err != nil {
		t.Fatalf("create task: %v", err)
	}
	owner := task.Actor{ID: b.owner}
	editor := task.Actor{ID: b.editor}
	viewer := task.Actor{ID: b.viewer}
	stranger := task.Actor{ID: b.stranger}
	admin := task.Actor{ID: b.createUser("comment-admin"), Admin: true}

	if _, err := b.storage.AddTaskCommentContext(b.ctx, viewer, created.ID, "<p>viewer</p>"); !errors.Is(err, task.ErrForbidden) {
		t.Fatalf("viewer add error = %v, want ErrForbidden", err)
	}
	if _, err := b.storage.AddTaskCommentContext(b.ctx, stranger, created.ID, "<p>stranger</p>"); !errors.Is(err, task.ErrNotFound) {
		t.Fatalf("stranger add error = %v, want ErrNotFound", err)
	}
	if _, err := b.storage.AddTaskCommentContext(b.ctx, owner, 999999, "<p>x</p>"); !errors.Is(err, task.ErrNotFound) {
		t.Fatalf("missing task add error = %v, want ErrNotFound", err)
	}

	first, err := b.storage.AddTaskCommentContext(b.ctx, editor, created.ID, "<p>first</p>")
	if err != nil {
		t.Fatalf("editor add: %v", err)
	}
	if first.Author == nil || first.Author.ID != b.editor || first.Body != "<p>first</p>" || first.TaskID != created.ID {
		t.Fatalf("first comment = %+v", first)
	}
	payload := b.eventPayload(created.ID, "task.comments_changed")
	if payload["change"] != "added" || payload["comment_count"] != float64(1) ||
		payload["comment_id"] != float64(first.ID) || payload["actor_id"] != b.editor.String() ||
		payload["board_id"] != float64(b.board.ID) {
		t.Fatalf("added payload = %v", payload)
	}

	second, err := b.storage.AddTaskCommentContext(b.ctx, owner, created.ID, "<p>second</p>")
	if err != nil {
		t.Fatalf("owner add: %v", err)
	}
	if found, err := b.storage.GetByIDContext(b.ctx, created.ID); err != nil || found.CommentCount != 2 {
		t.Fatalf("comment count = %v, %v; want 2", found, err)
	}

	comments, total, err := b.storage.ListTaskCommentsContext(b.ctx, viewer, created.ID, 1, 1)
	if err != nil || total != 2 || len(comments) != 1 || comments[0].ID != second.ID {
		t.Fatalf("viewer list page = %+v, %d, %v", comments, total, err)
	}
	if _, _, err := b.storage.ListTaskCommentsContext(b.ctx, admin, created.ID, 10, 0); err != nil {
		t.Fatalf("admin list: %v", err)
	}
	if _, _, err := b.storage.ListTaskCommentsContext(b.ctx, stranger, created.ID, 10, 0); !errors.Is(err, task.ErrNotFound) {
		t.Fatalf("stranger list error = %v, want ErrNotFound", err)
	}

	// Only the author edits a comment.
	if _, err := b.storage.UpdateTaskCommentContext(b.ctx, owner, created.ID, first.ID, "<p>owner edit</p>"); !errors.Is(err, task.ErrForbidden) {
		t.Fatalf("owner edit error = %v, want ErrForbidden", err)
	}
	if _, err := b.storage.UpdateTaskCommentContext(b.ctx, admin, created.ID, first.ID, "<p>admin edit</p>"); !errors.Is(err, task.ErrForbidden) {
		t.Fatalf("admin edit error = %v, want ErrForbidden", err)
	}
	edited, err := b.storage.UpdateTaskCommentContext(b.ctx, editor, created.ID, first.ID, "<p>edited</p>")
	if err != nil || edited.Body != "<p>edited</p>" || edited.UpdatedAt.Before(first.UpdatedAt) {
		t.Fatalf("author edit = %+v, %v", edited, err)
	}
	if payload := b.eventPayload(created.ID, "task.comments_changed"); payload["change"] != "updated" {
		t.Fatalf("updated payload = %v", payload)
	}

	// A comment is addressed through its own task.
	other, err := b.create("Other", nil)
	if err != nil {
		t.Fatalf("create other task: %v", err)
	}
	if _, err := b.storage.UpdateTaskCommentContext(b.ctx, editor, other.ID, first.ID, "<p>moved</p>"); !errors.Is(err, task.ErrCommentNotFound) {
		t.Fatalf("cross-task edit error = %v, want ErrCommentNotFound", err)
	}

	// The editor cannot delete another member's comment; the owner can.
	if err := b.storage.DeleteTaskCommentContext(b.ctx, editor, created.ID, second.ID); !errors.Is(err, task.ErrForbidden) {
		t.Fatalf("editor delete error = %v, want ErrForbidden", err)
	}
	if err := b.storage.DeleteTaskCommentContext(b.ctx, owner, created.ID, first.ID); err != nil {
		t.Fatalf("owner delete: %v", err)
	}
	if err := b.storage.DeleteTaskCommentContext(b.ctx, admin, created.ID, second.ID); err != nil {
		t.Fatalf("admin delete: %v", err)
	}
	if err := b.storage.DeleteTaskCommentContext(b.ctx, owner, created.ID, second.ID); !errors.Is(err, task.ErrCommentNotFound) {
		t.Fatalf("second delete error = %v, want ErrCommentNotFound", err)
	}
	payload = b.eventPayload(created.ID, "task.comments_changed")
	if payload["change"] != "deleted" || payload["comment_count"] != float64(0) {
		t.Fatalf("deleted payload = %v", payload)
	}
}

func TestPostgresStorageCommentAuthorDeleted(t *testing.T) {
	b := newAssigneeBoard(t)
	created, err := b.create("Orphaned", nil)
	if err != nil {
		t.Fatalf("create task: %v", err)
	}
	if _, err := b.storage.AddTaskCommentContext(b.ctx, task.Actor{ID: b.editor}, created.ID, "<p>bye</p>"); err != nil {
		t.Fatalf("add: %v", err)
	}
	if _, err := b.db.ExecContext(b.ctx, `DELETE FROM users WHERE id = $1`, b.editor); err != nil {
		t.Fatalf("delete author: %v", err)
	}
	comments, _, err := b.storage.ListTaskCommentsContext(b.ctx, task.Actor{ID: b.owner}, created.ID, 10, 0)
	if err != nil || len(comments) != 1 || comments[0].Author != nil {
		t.Fatalf("comments = %+v, %v; want one without author", comments, err)
	}
}
