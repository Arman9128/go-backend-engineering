package storage

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/Arman9128/go-backend-engineering/internal/task"
)

func skipWithoutPostgres(t *testing.T) {
	t.Helper()
	if os.Getenv("POSTGRES_INTEGRATION") != "1" {
		t.Skip("PostgreSQL integration test is disabled")
	}
}

// createUser inserts a user and returns its ID and email.
func (b *moveTestBoard) createUser(t *testing.T, label string) (uuid.UUID, string) {
	t.Helper()

	id := uuid.New()
	email := fmt.Sprintf("%s-%s@Example.com", label, id)
	if _, err := b.db.ExecContext(context.Background(), `
		INSERT INTO users (id, email, name) VALUES ($1, $2, $3)
	`, id, email, label); err != nil {
		t.Fatalf("create user %s: %v", label, err)
	}
	return id, email
}

func (b *moveTestBoard) owner() task.Actor {
	return task.Actor{ID: b.userID}
}

func (b *moveTestBoard) addMember(t *testing.T, label, role string) uuid.UUID {
	t.Helper()

	id, email := b.createUser(t, label)
	if _, err := b.storage.AddBoardMemberContext(context.Background(), b.owner(), b.board.ID, email, role); err != nil {
		t.Fatalf("add %s as %s: %v", label, role, err)
	}
	return id
}

func TestPostgresStorageBoardMemberManagement(t *testing.T) {
	skipWithoutPostgres(t)

	b := newMoveTestBoard(t)
	ctx := context.Background()
	editorID, editorEmail := b.createUser(t, "editor")

	// Email lookup is case-insensitive.
	added, err := b.storage.AddBoardMemberContext(ctx, b.owner(), b.board.ID, strings.ToUpper(editorEmail), task.BoardRoleEditor)
	if err != nil {
		t.Fatalf("add editor: %v", err)
	}
	if added.UserID != editorID || added.Role != task.BoardRoleEditor || added.Name != "editor" || added.CreatedAt.IsZero() {
		t.Fatalf("added member = %+v", added)
	}

	_, err = b.storage.AddBoardMemberContext(ctx, b.owner(), b.board.ID, editorEmail, task.BoardRoleViewer)
	if !errors.Is(err, task.ErrMemberExists) {
		t.Fatalf("add existing member error = %v, want ErrMemberExists", err)
	}
	_, err = b.storage.AddBoardMemberContext(ctx, b.owner(), b.board.ID, "nobody@example.com", task.BoardRoleViewer)
	if !errors.Is(err, task.ErrUserNotFound) {
		t.Fatalf("add unknown user error = %v, want ErrUserNotFound", err)
	}
	_, err = b.storage.AddBoardMemberContext(ctx, b.owner(), b.board.ID, editorEmail, task.BoardRoleOwner)
	if !errors.Is(err, task.ErrInvalidBoardRole) {
		t.Fatalf("add second owner error = %v, want ErrInvalidBoardRole", err)
	}

	// Only the owner manages members.
	viewerID := b.addMember(t, "viewer", task.BoardRoleViewer)
	editor := task.Actor{ID: editorID}
	_, strangerEmail := b.createUser(t, "stranger")
	_, err = b.storage.AddBoardMemberContext(ctx, editor, b.board.ID, strangerEmail, task.BoardRoleViewer)
	if !errors.Is(err, task.ErrForbidden) {
		t.Fatalf("editor adding a member error = %v, want ErrForbidden", err)
	}
	_, err = b.storage.UpdateBoardMemberRoleContext(ctx, editor, b.board.ID, viewerID, task.BoardRoleEditor)
	if !errors.Is(err, task.ErrForbidden) {
		t.Fatalf("editor changing a role error = %v, want ErrForbidden", err)
	}
	if err := b.storage.RemoveBoardMemberContext(ctx, editor, b.board.ID, viewerID); !errors.Is(err, task.ErrForbidden) {
		t.Fatalf("editor removing a member error = %v, want ErrForbidden", err)
	}

	// The owner's role and membership are fixed.
	_, err = b.storage.UpdateBoardMemberRoleContext(ctx, b.owner(), b.board.ID, b.userID, task.BoardRoleViewer)
	if !errors.Is(err, task.ErrForbidden) {
		t.Fatalf("demoting the owner error = %v, want ErrForbidden", err)
	}
	if err := b.storage.RemoveBoardMemberContext(ctx, b.owner(), b.board.ID, b.userID); !errors.Is(err, task.ErrForbidden) {
		t.Fatalf("removing the owner error = %v, want ErrForbidden", err)
	}

	updated, err := b.storage.UpdateBoardMemberRoleContext(ctx, b.owner(), b.board.ID, viewerID, task.BoardRoleEditor)
	if err != nil || updated.Role != task.BoardRoleEditor || updated.UserID != viewerID {
		t.Fatalf("promote viewer = %+v, %v", updated, err)
	}
	_, err = b.storage.UpdateBoardMemberRoleContext(ctx, b.owner(), b.board.ID, uuid.New(), task.BoardRoleEditor)
	if !errors.Is(err, task.ErrMemberNotFound) {
		t.Fatalf("update unknown member error = %v, want ErrMemberNotFound", err)
	}

	members, err := b.storage.ListBoardMembersContext(ctx, editor, b.board.ID)
	if err != nil {
		t.Fatalf("list members: %v", err)
	}
	if len(members) != 3 || members[0].UserID != b.userID || members[0].Role != task.BoardRoleOwner {
		t.Fatalf("members = %+v, want the owner first and 3 members", members)
	}

	ids, err := b.storage.BoardMemberIDs(ctx, b.board.ID)
	if err != nil || len(ids) != 3 {
		t.Fatalf("BoardMemberIDs = %v, %v, want 3 IDs", ids, err)
	}

	// A member may leave; then the board is gone for them.
	if err := b.storage.RemoveBoardMemberContext(ctx, editor, b.board.ID, editorID); err != nil {
		t.Fatalf("editor leaving: %v", err)
	}
	if _, err := b.storage.ListBoardMembersContext(ctx, editor, b.board.ID); !errors.Is(err, task.ErrBoardNotFound) {
		t.Fatalf("list after leaving error = %v, want ErrBoardNotFound", err)
	}

	// The owner removes a member; an administrator acts as the owner.
	admin := task.Actor{ID: uuid.New(), Admin: true}
	if err := b.storage.RemoveBoardMemberContext(ctx, admin, b.board.ID, viewerID); err != nil {
		t.Fatalf("admin removing a member: %v", err)
	}
	if err := b.storage.RemoveBoardMemberContext(ctx, b.owner(), b.board.ID, viewerID); !errors.Is(err, task.ErrMemberNotFound) {
		t.Fatalf("removing a former member error = %v, want ErrMemberNotFound", err)
	}

	stranger := task.Actor{ID: uuid.New()}
	if _, err := b.storage.ListBoardMembersContext(ctx, stranger, b.board.ID); !errors.Is(err, task.ErrBoardNotFound) {
		t.Fatalf("stranger listing members error = %v, want ErrBoardNotFound", err)
	}
}

func TestPostgresStorageSharedBoardAccessByRole(t *testing.T) {
	skipWithoutPostgres(t)

	b := newMoveTestBoard(t)
	ctx := context.Background()
	editorID := b.addMember(t, "editor", task.BoardRoleEditor)
	viewerID := b.addMember(t, "viewer", task.BoardRoleViewer)
	strangerID, _ := b.createUser(t, "stranger")
	ownerTask := b.pending[0]

	// Every member sees the board, with their own role, and all its tasks.
	for _, tc := range []struct {
		name   string
		userID uuid.UUID
		role   string
	}{
		{"owner", b.userID, task.BoardRoleOwner},
		{"editor", editorID, task.BoardRoleEditor},
		{"viewer", viewerID, task.BoardRoleViewer},
	} {
		boards, err := b.storage.ListBoardsForUserContext(ctx, tc.userID)
		if err != nil {
			t.Fatalf("%s: list boards: %v", tc.name, err)
		}
		found := false
		for _, board := range boards {
			if board.ID == b.board.ID {
				found = true
				if board.Role != tc.role || board.TaskCount != len(b.pending) {
					t.Errorf("%s: board = %+v, want role %q and %d tasks", tc.name, board, tc.role, len(b.pending))
				}
			}
		}
		if !found {
			t.Errorf("%s: shared board is not listed", tc.name)
		}

		tasks, total, err := b.storage.ListTasksForUserBoardContext(ctx, tc.userID, b.board.ID, 20, 0)
		if err != nil || total != len(b.pending) || len(tasks) != len(b.pending) {
			t.Errorf("%s: board tasks = %d of %d, %v", tc.name, len(tasks), total, err)
		}
		if _, err := b.storage.GetByIDForUserContext(ctx, tc.userID, ownerTask.ID); err != nil {
			t.Errorf("%s: get owner's task: %v", tc.name, err)
		}
	}

	// Another user's default board is not the member's default.
	if _, err := b.db.ExecContext(ctx, `UPDATE boards SET is_default = TRUE WHERE id = $1`, b.board.ID); err != nil {
		t.Fatalf("mark board as default: %v", err)
	}
	for userID, want := range map[uuid.UUID]bool{b.userID: true, editorID: false} {
		boards, err := b.storage.ListBoardsForUserContext(ctx, userID)
		if err != nil {
			t.Fatalf("list boards: %v", err)
		}
		for _, board := range boards {
			if board.ID == b.board.ID && board.IsDefault != want {
				t.Errorf("user %s: is_default = %v, want %v", userID, board.IsDefault, want)
			}
		}
	}

	// A non-member sees nothing.
	if _, _, err := b.storage.ListTasksForUserBoardContext(ctx, strangerID, b.board.ID, 20, 0); !errors.Is(err, task.ErrBoardNotFound) {
		t.Errorf("stranger listing board tasks error = %v, want ErrBoardNotFound", err)
	}
	if _, err := b.storage.GetByIDForUserContext(ctx, strangerID, ownerTask.ID); !errors.Is(err, task.ErrNotFound) {
		t.Errorf("stranger getting a task error = %v, want ErrNotFound", err)
	}
	if err := b.storage.UpdateForUserContext(ctx, strangerID, ownerTask.ID, "x", ""); !errors.Is(err, task.ErrNotFound) {
		t.Errorf("stranger updating a task error = %v, want ErrNotFound", err)
	}

	// A viewer can read but not write.
	viewerTask := &task.Task{UserID: &viewerID, BoardID: &b.board.ID, Name: "viewer task", Status: task.StatusPending}
	writes := map[string]error{
		"create": b.storage.SaveForUserContext(ctx, viewerTask),
		"update": b.storage.UpdateForUserContext(ctx, viewerID, ownerTask.ID, "renamed", ""),
		"status": b.storage.UpdateStatusForUserContext(ctx, viewerID, ownerTask.ID, task.StatusProcessing),
		"delete": b.storage.DeleteForUserContext(ctx, viewerID, ownerTask.ID),
		"reorder": b.storage.ReorderTasksForUserContext(ctx, viewerID, b.board.ID, task.StatusPending, []int64{
			b.pending[2].ID, b.pending[1].ID, b.pending[0].ID,
		}),
		"move": b.storage.MoveTaskForUserContext(ctx, viewerID, task.TaskMove{
			BoardID: b.board.ID, TaskID: ownerTask.ID, Status: task.StatusProcessing, TaskIDs: []int64{ownerTask.ID},
		}),
	}
	for name, err := range writes {
		if !errors.Is(err, task.ErrForbidden) {
			t.Errorf("viewer %s error = %v, want ErrForbidden", name, err)
		}
	}

	// An editor works on everyone's tasks.
	editorTask := &task.Task{UserID: &editorID, BoardID: &b.board.ID, Name: "editor task", Status: task.StatusPending}
	if err := b.storage.SaveForUserContext(ctx, editorTask); err != nil {
		t.Fatalf("editor creating a task: %v", err)
	}
	if err := b.storage.UpdateForUserContext(ctx, editorID, ownerTask.ID, "renamed by editor", ""); err != nil {
		t.Fatalf("editor updating the owner's task: %v", err)
	}
	if err := b.storage.MoveTaskForUserContext(ctx, editorID, task.TaskMove{
		BoardID: b.board.ID, TaskID: ownerTask.ID, Status: task.StatusProcessing, TaskIDs: []int64{ownerTask.ID},
	}); err != nil {
		t.Fatalf("editor moving the owner's task: %v", err)
	}
	// The owner's pending column includes the editor's task.
	assertIDs(t, "pending column", b.column(t, task.StatusPending), []int64{b.pending[1].ID, b.pending[2].ID, editorTask.ID})
	if err := b.storage.DeleteForUserContext(ctx, b.userID, editorTask.ID); err != nil {
		t.Fatalf("owner deleting the editor's task: %v", err)
	}
}

func TestPostgresStorageConcurrentMovesByDifferentMembers(t *testing.T) {
	skipWithoutPostgres(t)

	b := newMoveTestBoard(t)
	editorID := b.addMember(t, "editor", task.BoardRoleEditor)
	secondStorage := NewPostgresStorage(openSameSchemaDB(t, b.db))
	ctx := context.Background()

	// The owner and the editor both drag a task into the empty processing
	// column from the same view of the board.
	users := []uuid.UUID{b.userID, editorID}
	storages := []*PostgresStorage{b.storage, secondStorage}
	taskIDs := []int64{b.pending[0].ID, b.pending[1].ID}
	errs := make([]error, 2)

	var wg sync.WaitGroup
	for i := range users {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			errs[i] = storages[i].MoveTaskForUserContext(ctx, users[i], task.TaskMove{
				BoardID: b.board.ID,
				TaskID:  taskIDs[i],
				Status:  task.StatusProcessing,
				TaskIDs: []int64{taskIDs[i]},
			})
		}(i)
	}
	wg.Wait()

	succeeded, conflicted := 0, 0
	for _, err := range errs {
		switch {
		case err == nil:
			succeeded++
		case errors.Is(err, task.ErrOrderConflict):
			conflicted++
		default:
			t.Fatalf("unexpected move error: %v", err)
		}
	}
	if succeeded != 1 || conflicted != 1 {
		t.Fatalf("succeeded=%d conflicted=%d, want 1 and 1 (errors: %v)", succeeded, conflicted, errs)
	}
	if processing := b.column(t, task.StatusProcessing); len(processing) != 1 {
		t.Fatalf("processing column = %v, want exactly one task", processing)
	}
	if pending := b.column(t, task.StatusPending); len(pending) != 2 {
		t.Fatalf("pending column = %v, want two tasks", pending)
	}
}
