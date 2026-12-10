package storage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"testing"

	"github.com/google/uuid"

	"github.com/Arman9128/go-backend-engineering/internal/task"
)

func ptr[T any](value T) *T { return &value }

func (b *assigneeBoard) label(name, color string) task.Label {
	b.t.Helper()
	label, err := b.storage.CreateBoardLabelContext(b.ctx, task.Actor{ID: b.owner}, b.board.ID,
		task.LabelDraft{Name: ptr(name), Color: ptr(color)})
	if err != nil {
		b.t.Fatalf("create label %q: %v", name, err)
	}
	return label
}

func labelIDs(labels []task.LabelRef) []int64 {
	ids := make([]int64, 0, len(labels))
	for _, label := range labels {
		ids = append(ids, label.ID)
	}
	return ids
}

func TestPostgresStorageBoardLabels(t *testing.T) {
	b := newAssigneeBoard(t)
	editor := task.Actor{ID: b.editor}
	draft := task.LabelDraft{Name: ptr("Bug"), Color: ptr("#d14343")}

	if _, err := b.storage.CreateBoardLabelContext(b.ctx, task.Actor{ID: b.viewer}, b.board.ID, draft); !errors.Is(err, task.ErrForbidden) {
		t.Fatalf("viewer create error = %v, want ErrForbidden", err)
	}
	if _, err := b.storage.CreateBoardLabelContext(b.ctx, task.Actor{ID: b.stranger}, b.board.ID, draft); !errors.Is(err, task.ErrBoardNotFound) {
		t.Fatalf("stranger create error = %v, want ErrBoardNotFound", err)
	}

	bug, err := b.storage.CreateBoardLabelContext(b.ctx, editor, b.board.ID, draft)
	if err != nil || bug.Name != "Bug" || bug.Color != "#d14343" || bug.BoardID != b.board.ID {
		t.Fatalf("editor create = %+v, %v", bug, err)
	}
	if _, err := b.storage.CreateBoardLabelContext(b.ctx, editor, b.board.ID,
		task.LabelDraft{Name: ptr("bug"), Color: ptr("#000000")}); !errors.Is(err, task.ErrLabelExists) {
		t.Fatalf("duplicate create error = %v, want ErrLabelExists", err)
	}
	payload := b.boardEvent("board.labels_changed")
	if payload["change"] != "created" || payload["label_id"] != float64(bug.ID) {
		t.Fatalf("created payload = %v", payload)
	}

	feature := b.label("Feature", "#2f9e6b")
	labels, err := b.storage.ListBoardLabelsContext(b.ctx, task.Actor{ID: b.viewer}, b.board.ID)
	if err != nil || len(labels) != 2 || labels[0].Name != "Bug" || labels[1].Name != "Feature" {
		t.Fatalf("viewer list = %+v, %v", labels, err)
	}
	if _, err := b.storage.ListBoardLabelsContext(b.ctx, task.Actor{ID: b.stranger}, b.board.ID); !errors.Is(err, task.ErrBoardNotFound) {
		t.Fatalf("stranger list error = %v, want ErrBoardNotFound", err)
	}

	renamed, err := b.storage.UpdateBoardLabelContext(b.ctx, editor, b.board.ID, feature.ID, task.LabelDraft{Name: ptr("Enhancement")})
	if err != nil || renamed.Name != "Enhancement" || renamed.Color != "#2f9e6b" {
		t.Fatalf("rename = %+v, %v", renamed, err)
	}
	if _, err := b.storage.UpdateBoardLabelContext(b.ctx, editor, b.board.ID, feature.ID, task.LabelDraft{Name: ptr("BUG")}); !errors.Is(err, task.ErrLabelExists) {
		t.Fatalf("rename to existing error = %v, want ErrLabelExists", err)
	}

	other := b.createBoard(b.owner, "Other board")
	if _, err := b.storage.UpdateBoardLabelContext(b.ctx, task.Actor{ID: b.owner}, other.ID, bug.ID, task.LabelDraft{Color: ptr("#000000")}); !errors.Is(err, task.ErrLabelNotFound) {
		t.Fatalf("cross-board update error = %v, want ErrLabelNotFound", err)
	}

	if err := b.storage.DeleteBoardLabelContext(b.ctx, task.Actor{ID: b.viewer}, b.board.ID, bug.ID); !errors.Is(err, task.ErrForbidden) {
		t.Fatalf("viewer delete error = %v, want ErrForbidden", err)
	}
	if err := b.storage.DeleteBoardLabelContext(b.ctx, editor, b.board.ID, bug.ID); err != nil {
		t.Fatalf("editor delete: %v", err)
	}
	if err := b.storage.DeleteBoardLabelContext(b.ctx, editor, b.board.ID, bug.ID); !errors.Is(err, task.ErrLabelNotFound) {
		t.Fatalf("second delete error = %v, want ErrLabelNotFound", err)
	}
}

func TestPostgresStorageTaskLabels(t *testing.T) {
	b := newAssigneeBoard(t)
	bug := b.label("Bug", "#d14343")
	api := b.label("API", "#5b67e8")
	ui := b.label("UI", "#8b5cf6")

	created := &task.Task{UserID: &b.owner, BoardID: b.board.ID, Name: "Labelled",
		Labels: []task.LabelRef{{ID: bug.ID}, {ID: api.ID}}}
	if err := b.storage.SaveForUserContext(b.ctx, created); err != nil {
		t.Fatalf("create task: %v", err)
	}
	// Labels come back in name order, with names and colors.
	if got := created.Labels; len(got) != 2 || got[0].Name != "API" || got[1].Name != "Bug" || got[1].Color != "#d14343" {
		t.Fatalf("created labels = %+v", got)
	}
	labels := b.eventPayload(created.ID, "task.created")["labels"].([]any)
	if len(labels) != 2 || labels[0].(map[string]any)["name"] != "API" {
		t.Fatalf("task.created labels = %v", labels)
	}

	found, err := b.storage.GetByIDContext(b.ctx, created.ID)
	if err != nil || len(found.Labels) != 2 || found.Labels[0].ID != api.ID {
		t.Fatalf("loaded labels = %+v, %v", found.Labels, err)
	}

	// A label of another board is rejected.
	other := b.createBoard(b.owner, "Other board")
	foreign, err := b.storage.CreateBoardLabelContext(b.ctx, task.Actor{ID: b.owner}, other.ID,
		task.LabelDraft{Name: ptr("Foreign"), Color: ptr("#000000")})
	if err != nil {
		t.Fatalf("create foreign label: %v", err)
	}
	edit := task.TaskEdit{Name: "Labelled", SetLabels: true, LabelIDs: []int64{foreign.ID}}
	if err := b.storage.UpdateForUserContext(b.ctx, b.owner, created.ID, edit); !errors.Is(err, task.ErrLabelNotFound) {
		t.Fatalf("foreign label edit error = %v, want ErrLabelNotFound", err)
	}
	bad := &task.Task{UserID: &b.owner, BoardID: b.board.ID, Name: "Bad", Labels: []task.LabelRef{{ID: foreign.ID}}}
	if err := b.storage.SaveForUserContext(b.ctx, bad); !errors.Is(err, task.ErrLabelNotFound) {
		t.Fatalf("foreign label create error = %v, want ErrLabelNotFound", err)
	}

	// Replacing the labels records the change.
	edit.LabelIDs = []int64{ui.ID}
	if err := b.storage.UpdateForUserContext(b.ctx, b.owner, created.ID, edit); err != nil {
		t.Fatalf("replace labels: %v", err)
	}
	if found, _ := b.storage.GetByIDContext(b.ctx, created.ID); fmt.Sprint(labelIDs(found.Labels)) != fmt.Sprint([]int64{ui.ID}) {
		t.Fatalf("labels after replace = %+v", found.Labels)
	}
	updated := b.eventPayload(created.ID, "task.updated")["labels"].([]any)
	if len(updated) != 1 || updated[0].(map[string]any)["name"] != "UI" {
		t.Fatalf("task.updated labels = %v", updated)
	}
	var change string
	if err := b.db.QueryRowContext(b.ctx, `
		SELECT details->'labels'->>'old' || ' -> ' || (details->'labels'->>'new')
		FROM task_activity WHERE task_id = $1 AND action = 'updated' ORDER BY id DESC LIMIT 1
	`, created.ID).Scan(&change); err != nil || change != "API, Bug -> UI" {
		t.Fatalf("activity labels = %q, %v", change, err)
	}

	// An edit without SetLabels keeps them; deleting a label removes it from tasks.
	if err := b.storage.UpdateForUserContext(b.ctx, b.owner, created.ID, task.TaskEdit{Name: "Renamed"}); err != nil {
		t.Fatalf("edit without labels: %v", err)
	}
	if err := b.storage.DeleteBoardLabelContext(b.ctx, task.Actor{ID: b.owner}, b.board.ID, ui.ID); err != nil {
		t.Fatalf("delete label: %v", err)
	}
	if found, _ := b.storage.GetByIDContext(b.ctx, created.ID); found.Labels == nil || len(found.Labels) != 0 {
		t.Fatalf("labels after label deletion = %+v", found.Labels)
	}
}

// boardEvent returns the payload of the board's latest event of eventType.
func (b *assigneeBoard) boardEvent(eventType string) map[string]any {
	b.t.Helper()
	var raw []byte
	if err := b.db.QueryRowContext(b.ctx, `
		SELECT payload FROM outbox_events
		WHERE aggregate_type = 'board' AND aggregate_id = $1 AND event_type = $2
		ORDER BY id DESC LIMIT 1
	`, b.board.ID, eventType).Scan(&raw); err != nil {
		b.t.Fatalf("read %s event: %v", eventType, err)
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		b.t.Fatalf("decode %s event: %v", eventType, err)
	}
	return payload
}

// TestMigration021TurnsTagsIntoLabels runs migration 021 on tasks with tags.
func TestMigration021TurnsTagsIntoLabels(t *testing.T) {
	db := newPostgresTestDB(t, 20)
	ctx := context.Background()

	userID := uuid.New()
	if _, err := db.ExecContext(ctx, `INSERT INTO users (id, email, name) VALUES ($1, $2, 'Tags')`,
		userID, fmt.Sprintf("tags-%s@example.com", userID)); err != nil {
		t.Fatalf("create user: %v", err)
	}
	board := func(name string) int64 {
		t.Helper()
		var id int64
		if err := db.QueryRowContext(ctx, `INSERT INTO boards (user_id, name) VALUES ($1, $2) RETURNING id`,
			userID, name).Scan(&id); err != nil {
			t.Fatalf("create board: %v", err)
		}
		return id
	}
	addTask := func(boardID int64, name string, tags []string) int64 {
		t.Helper()
		var id int64
		if err := db.QueryRowContext(ctx, `
			INSERT INTO tasks (user_id, board_id, status_id, name, tags)
			SELECT $1, $2, s.id, $3, $4 FROM board_statuses AS s WHERE s.board_id = $2 AND s.is_initial
			RETURNING id
		`, userID, boardID, name, tags).Scan(&id); err != nil {
			t.Fatalf("create task %q: %v", name, err)
		}
		return id
	}

	first, second := board("First"), board("Second")
	a := addTask(first, "a", []string{"Backend", " backend ", "API", ""})
	b := addTask(first, "b", []string{"api"})
	c := addTask(second, "c", []string{"Backend"})
	none := addTask(second, "none", []string{})

	migration, err := os.ReadFile("../../migrations/021_create_board_labels.up.sql")
	if err != nil {
		t.Fatalf("read migration: %v", err)
	}
	if _, err := db.ExecContext(ctx, string(migration)); err != nil {
		t.Fatalf("apply migration: %v", err)
	}

	labelsOf := func(taskID int64) string {
		t.Helper()
		var names string
		if err := db.QueryRowContext(ctx, `
			SELECT COALESCE(string_agg(l.name, ',' ORDER BY lower(l.name)), '')
			FROM task_labels AS tl JOIN board_labels AS l ON l.id = tl.label_id
			WHERE tl.task_id = $1
		`, taskID).Scan(&names); err != nil {
			t.Fatalf("read labels of task %d: %v", taskID, err)
		}
		return names
	}
	// Tags differing only in case or spaces become one label per board.
	for taskID, want := range map[int64]string{a: "API,Backend", b: "API", c: "Backend", none: ""} {
		if got := labelsOf(taskID); got != want {
			t.Errorf("labels of task %d = %q, want %q", taskID, got, want)
		}
	}
	var count int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM board_labels`).Scan(&count); err != nil || count != 3 {
		t.Errorf("labels = %d, %v; want 3", count, err)
	}
	var hasTags bool
	if err := db.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM information_schema.columns
		               WHERE table_schema = current_schema() AND table_name = 'tasks' AND column_name = 'tags')
	`).Scan(&hasTags); err != nil || hasTags {
		t.Errorf("tasks.tags still exists = %v, %v", hasTags, err)
	}
}
