package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/Arman9128/go-backend-engineering/internal/config"
	"github.com/Arman9128/go-backend-engineering/internal/database"
	"github.com/Arman9128/go-backend-engineering/internal/task"
)

type moveTestBoard struct {
	db      *sql.DB
	storage *PostgresStorage
	userID  uuid.UUID
	board   task.Board
	pending []*task.Task
	// The board's template statuses.
	todo, progress, done int64
}

// newMoveTestBoard creates a user, a board with the first three columns of
// the template workflow, and three tasks in its initial "Pending" status.
func newMoveTestBoard(t *testing.T) *moveTestBoard {
	t.Helper()

	db := newPostgresTestDB(t)
	ctx := context.Background()
	storage := NewPostgresStorage(db)
	userID := uuid.New()

	if _, err := db.ExecContext(ctx, `
		INSERT INTO users (id, email, name)
		VALUES ($1, $2, $3)
	`, userID, fmt.Sprintf("move-%s@example.com", userID), "Move Test"); err != nil {
		t.Fatalf("create test user: %v", err)
	}

	board, err := storage.CreateBoardForUserContext(ctx, userID, "Move test board")
	if err != nil {
		t.Fatalf("create test board: %v", err)
	}
	trimTemplateWorkflow(t, ctx, db, board.ID)

	pending := make([]*task.Task, 3)
	for i := range pending {
		pending[i] = &task.Task{
			UserID:  &userID,
			BoardID: board.ID,
			Name:    fmt.Sprintf("move-task-%d", i),
		}
		if err := storage.SaveForUserContext(ctx, pending[i]); err != nil {
			t.Fatalf("save task %d: %v", i, err)
		}
	}

	statuses, err := listBoardStatuses(ctx, db, board.ID)
	if err != nil || len(statuses) != 3 {
		t.Fatalf("list template statuses: %v (%d)", err, len(statuses))
	}

	return &moveTestBoard{
		db: db, storage: storage, userID: userID, board: board, pending: pending,
		todo: statuses[0].ID, progress: statuses[1].ID, done: statuses[2].ID,
	}
}

// column returns the IDs of a status column in display order and fails if
// the positions are not 0..n-1.
func (b *moveTestBoard) column(t *testing.T, status int64) []int64 {
	t.Helper()

	rows, err := b.db.QueryContext(context.Background(), `
		SELECT id, position
		FROM tasks
		WHERE board_id = $1 AND status_id = $2
		ORDER BY position ASC, id ASC
	`, b.board.ID, status)
	if err != nil {
		t.Fatalf("query column %d: %v", status, err)
	}
	defer rows.Close()

	ids := make([]int64, 0)
	for rows.Next() {
		var id, position int64
		if err := rows.Scan(&id, &position); err != nil {
			t.Fatalf("scan column %d: %v", status, err)
		}
		if position != int64(len(ids)) {
			t.Errorf("column %d: task %d position = %d, want %d", status, id, position, len(ids))
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate column %d: %v", status, err)
	}
	return ids
}

func (b *moveTestBoard) countMoves(t *testing.T, taskID int64) (events, activities int) {
	t.Helper()

	ctx := context.Background()
	if err := b.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM outbox_events
		WHERE aggregate_id = $1 AND event_type = 'task.moved'
	`, taskID).Scan(&events); err != nil {
		t.Fatalf("count task.moved events: %v", err)
	}
	if err := b.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM task_activity
		WHERE task_id = $1 AND action = $2
	`, taskID, task.ActivityMoved).Scan(&activities); err != nil {
		t.Fatalf("count moved activity: %v", err)
	}
	return events, activities
}

func assertIDs(t *testing.T, name string, got, want []int64) {
	t.Helper()

	if len(got) != len(want) {
		t.Fatalf("%s = %v, want %v", name, got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%s = %v, want %v", name, got, want)
		}
	}
}

func TestPostgresStorageMoveTaskBetweenColumns(t *testing.T) {
	if os.Getenv("POSTGRES_INTEGRATION") != "1" {
		t.Skip("PostgreSQL integration test is disabled")
	}

	b := newMoveTestBoard(t)
	ctx := context.Background()
	first, second, third := b.pending[0], b.pending[1], b.pending[2]

	// Move the first task to the empty processing column.
	if err := b.storage.MoveTaskForUserContext(ctx, b.userID, task.TaskMove{
		BoardID:  b.board.ID,
		TaskID:   first.ID,
		StatusID: b.progress,
		TaskIDs:  []int64{first.ID},
	}); err != nil {
		t.Fatalf("move task to processing: %v", err)
	}
	assertIDs(t, "processing column", b.column(t, b.progress), []int64{first.ID})

	// Move the third task above it: both rows change in one request.
	if err := b.storage.MoveTaskForUserContext(ctx, b.userID, task.TaskMove{
		BoardID:  b.board.ID,
		TaskID:   third.ID,
		StatusID: b.progress,
		TaskIDs:  []int64{third.ID, first.ID},
	}); err != nil {
		t.Fatalf("move second task to processing: %v", err)
	}
	assertIDs(t, "processing column", b.column(t, b.progress), []int64{third.ID, first.ID})

	pendingLeft := b.column(t, b.todo)
	if len(pendingLeft) != 1 || pendingLeft[0] != second.ID {
		t.Fatalf("pending column = %v, want [%d]", pendingLeft, second.ID)
	}

	var payload []byte
	if err := b.db.QueryRowContext(ctx, `
		SELECT payload FROM outbox_events
		WHERE aggregate_id = $1 AND event_type = 'task.moved'
	`, third.ID).Scan(&payload); err != nil {
		t.Fatalf("query task.moved event: %v", err)
	}
	var event struct {
		ID          int64   `json:"id"`
		UserID      string  `json:"user_id"`
		BoardID     int64   `json:"board_id"`
		OldStatusID int64   `json:"old_status_id"`
		NewStatusID int64   `json:"new_status_id"`
		NewPosition int64   `json:"new_position"`
		TaskIDs     []int64 `json:"task_ids"`
	}
	if err := json.Unmarshal(payload, &event); err != nil {
		t.Fatalf("decode task.moved event: %v", err)
	}
	if event.ID != third.ID || event.UserID != b.userID.String() || event.BoardID != b.board.ID ||
		event.OldStatusID != b.todo || event.NewStatusID != b.progress ||
		event.NewPosition != 0 {
		t.Errorf("task.moved event = %+v", event)
	}
	assertIDs(t, "event task_ids", event.TaskIDs, []int64{third.ID, first.ID})

	activities, _, err := b.storage.ListActivityForUserContext(ctx, b.userID, third.ID, 10, 0)
	if err != nil {
		t.Fatalf("list activity: %v", err)
	}
	if len(activities) == 0 || activities[0].Action != task.ActivityMoved {
		t.Fatalf("latest activity = %+v, want %q", activities, task.ActivityMoved)
	}
	if activities[0].ActorID == nil || *activities[0].ActorID != b.userID {
		t.Errorf("moved activity actor = %v, want %s", activities[0].ActorID, b.userID)
	}
	if activities[0].Details["old_status"] != "Pending" ||
		activities[0].Details["new_status"] != "Assigned" {
		t.Errorf("moved activity details = %v", activities[0].Details)
	}
}

func TestPostgresStorageMoveTaskWithinColumn(t *testing.T) {
	if os.Getenv("POSTGRES_INTEGRATION") != "1" {
		t.Skip("PostgreSQL integration test is disabled")
	}

	b := newMoveTestBoard(t)
	ctx := context.Background()
	first, second, third := b.pending[0].ID, b.pending[1].ID, b.pending[2].ID

	initial := b.column(t, b.todo)
	assertIDs(t, "initial pending column", initial, []int64{first, second, third})

	// Keeping the order is a no-op: no event, no activity.
	if err := b.storage.MoveTaskForUserContext(ctx, b.userID, task.TaskMove{
		BoardID: b.board.ID, TaskID: first, StatusID: b.todo, TaskIDs: initial,
	}); err != nil {
		t.Fatalf("no-op move: %v", err)
	}
	if events, activities := b.countMoves(t, first); events != 0 || activities != 0 {
		t.Fatalf("no-op move recorded events=%d activities=%d, want 0", events, activities)
	}

	reordered := []int64{second, third, first}
	if err := b.storage.MoveTaskForUserContext(ctx, b.userID, task.TaskMove{
		BoardID: b.board.ID, TaskID: first, StatusID: b.todo, TaskIDs: reordered,
	}); err != nil {
		t.Fatalf("reorder move: %v", err)
	}
	assertIDs(t, "pending column", b.column(t, b.todo), reordered)
	if events, activities := b.countMoves(t, first); events != 1 || activities != 1 {
		t.Fatalf("reorder move recorded events=%d activities=%d, want 1", events, activities)
	}
}

func TestPostgresStorageMoveTaskRejectsStaleOrderWithoutChanges(t *testing.T) {
	if os.Getenv("POSTGRES_INTEGRATION") != "1" {
		t.Skip("PostgreSQL integration test is disabled")
	}

	b := newMoveTestBoard(t)
	ctx := context.Background()
	first, second, third := b.pending[0].ID, b.pending[1].ID, b.pending[2].ID

	if err := b.storage.MoveTaskForUserContext(ctx, b.userID, task.TaskMove{
		BoardID: b.board.ID, TaskID: second, StatusID: b.progress, TaskIDs: []int64{second},
	}); err != nil {
		t.Fatalf("prepare processing column: %v", err)
	}

	stale := []struct {
		name string
		move task.TaskMove
	}{
		{
			name: "destination misses a task",
			move: task.TaskMove{TaskID: first, StatusID: b.progress, TaskIDs: []int64{first}},
		},
		{
			name: "destination has a foreign column task",
			move: task.TaskMove{TaskID: first, StatusID: b.progress, TaskIDs: []int64{first, second, third}},
		},
		{
			name: "same column misses a task",
			move: task.TaskMove{TaskID: first, StatusID: b.todo, TaskIDs: []int64{first}},
		},
		{
			name: "duplicate ID",
			move: task.TaskMove{TaskID: first, StatusID: b.progress, TaskIDs: []int64{first, first}},
		},
	}

	for _, test := range stale {
		t.Run(test.name, func(t *testing.T) {
			move := test.move
			move.BoardID = b.board.ID

			err := b.storage.MoveTaskForUserContext(ctx, b.userID, move)
			if !errors.Is(err, task.ErrOrderConflict) {
				t.Fatalf("move error = %v, want %v", err, task.ErrOrderConflict)
			}

			assertIDs(t, "pending column", b.column(t, b.todo), []int64{first, third})
			assertIDs(t, "processing column", b.column(t, b.progress), []int64{second})
			if events, activities := b.countMoves(t, first); events != 0 || activities != 0 {
				t.Fatalf("rejected move recorded events=%d activities=%d, want 0", events, activities)
			}
		})
	}
}

func TestSameRelativeOrder(t *testing.T) {
	const a, b, c, x = 1, 2, 3, 10

	tests := []struct {
		name    string
		current []int64
		got     []int64
		moved   int64
		want    bool
	}{
		{name: "cross column keeps order", current: []int64{a, b}, got: []int64{a, x, b}, moved: x, want: true},
		{name: "cross column swaps order", current: []int64{a, b}, got: []int64{b, x, a}, moved: x, want: false},
		{name: "same column moves task to end", current: []int64{a, b, c}, got: []int64{b, c, a}, moved: a, want: true},
		{name: "same column swaps others", current: []int64{a, b, c}, got: []int64{c, b, a}, moved: a, want: false},
		{name: "empty column", current: []int64{}, got: []int64{x}, moved: x, want: true},
		{name: "identical", current: []int64{a, b, c}, got: []int64{a, b, c}, moved: b, want: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := sameRelativeOrder(test.current, test.got, test.moved); got != test.want {
				t.Fatalf("sameRelativeOrder(%v, %v, %d) = %v, want %v",
					test.current, test.got, test.moved, got, test.want)
			}
		})
	}
}

// TestPostgresStorageMoveTaskRejectsStaleColumnOrder builds moves from a
// view taken before a teammate reordered the destination column. They fail
// with task.ErrOrderConflict and change nothing; moves rebuilt from the
// current order succeed.
func TestPostgresStorageMoveTaskRejectsStaleColumnOrder(t *testing.T) {
	if os.Getenv("POSTGRES_INTEGRATION") != "1" {
		t.Skip("PostgreSQL integration test is disabled")
	}

	ctx := context.Background()

	move := func(t *testing.T, b *moveTestBoard, taskID, statusID int64, taskIDs []int64) error {
		t.Helper()
		return b.storage.MoveTaskForUserContext(ctx, b.userID, task.TaskMove{
			BoardID: b.board.ID, TaskID: taskID, StatusID: statusID, TaskIDs: taskIDs,
		})
	}
	mustMove := func(t *testing.T, b *moveTestBoard, taskID, statusID int64, taskIDs []int64) {
		t.Helper()
		if err := move(t, b, taskID, statusID, taskIDs); err != nil {
			t.Fatalf("move task %d to %v: %v", taskID, taskIDs, err)
		}
	}

	t.Run("cross column", func(t *testing.T) {
		b := newMoveTestBoard(t)
		first, second, third := b.pending[0].ID, b.pending[1].ID, b.pending[2].ID

		mustMove(t, b, first, b.progress, []int64{first})
		mustMove(t, b, second, b.progress, []int64{first, second})
		// A teammate reorders the processing column.
		mustMove(t, b, second, b.progress, []int64{second, first})

		// Built from the view before the teammate's reorder.
		err := move(t, b, third, b.progress, []int64{first, third, second})
		if !errors.Is(err, task.ErrOrderConflict) {
			t.Fatalf("stale move error = %v, want %v", err, task.ErrOrderConflict)
		}
		assertIDs(t, "pending column", b.column(t, b.todo), []int64{third})
		assertIDs(t, "processing column", b.column(t, b.progress), []int64{second, first})
		if events, activities := b.countMoves(t, third); events != 0 || activities != 0 {
			t.Fatalf("rejected move recorded events=%d activities=%d, want 0", events, activities)
		}

		// Rebuilt from the current order.
		fresh := []int64{second, third, first}
		mustMove(t, b, third, b.progress, fresh)
		if pending := b.column(t, b.todo); len(pending) != 0 {
			t.Fatalf("pending column = %v, want empty", pending)
		}
		assertIDs(t, "processing column", b.column(t, b.progress), fresh)
		if events, activities := b.countMoves(t, third); events != 1 || activities != 1 {
			t.Fatalf("fresh move recorded events=%d activities=%d, want 1", events, activities)
		}
	})

	t.Run("same column", func(t *testing.T) {
		b := newMoveTestBoard(t)
		first, second, third := b.pending[0].ID, b.pending[1].ID, b.pending[2].ID

		// A teammate moves the third task to the top.
		mustMove(t, b, third, b.todo, []int64{third, first, second})

		// Built from the view [first, second, third] before that reorder.
		err := move(t, b, first, b.todo, []int64{second, third, first})
		if !errors.Is(err, task.ErrOrderConflict) {
			t.Fatalf("stale move error = %v, want %v", err, task.ErrOrderConflict)
		}
		assertIDs(t, "pending column", b.column(t, b.todo), []int64{third, first, second})
		if events, activities := b.countMoves(t, first); events != 0 || activities != 0 {
			t.Fatalf("rejected move recorded events=%d activities=%d, want 0", events, activities)
		}
		if events, activities := b.countMoves(t, third); events != 1 || activities != 1 {
			t.Fatalf("teammate move recorded events=%d activities=%d, want 1", events, activities)
		}

		// Rebuilt from the current order.
		fresh := []int64{third, second, first}
		mustMove(t, b, first, b.todo, fresh)
		assertIDs(t, "pending column", b.column(t, b.todo), fresh)
		if events, activities := b.countMoves(t, first); events != 1 || activities != 1 {
			t.Fatalf("fresh move recorded events=%d activities=%d, want 1", events, activities)
		}
	})
}

func TestPostgresStorageMoveTaskRollsBackWhenOutboxInsertFails(t *testing.T) {
	if os.Getenv("POSTGRES_INTEGRATION") != "1" {
		t.Skip("PostgreSQL integration test is disabled")
	}

	b := newMoveTestBoard(t)
	ctx := context.Background()
	first, second, third := b.pending[0].ID, b.pending[1].ID, b.pending[2].ID

	if _, err := b.db.ExecContext(ctx, `
		CREATE FUNCTION test_fail_task_moved_outbox()
		RETURNS trigger AS $$
		BEGIN
			IF NEW.event_type = 'task.moved' THEN
				RAISE EXCEPTION 'forced task.moved outbox failure';
			END IF;
			RETURN NEW;
		END;
		$$ LANGUAGE plpgsql;

		CREATE TRIGGER test_fail_task_moved_outbox_trigger
		BEFORE INSERT ON outbox_events
		FOR EACH ROW
		EXECUTE FUNCTION test_fail_task_moved_outbox();
	`); err != nil {
		t.Fatalf("create failing outbox trigger: %v", err)
	}

	err := b.storage.MoveTaskForUserContext(ctx, b.userID, task.TaskMove{
		BoardID: b.board.ID, TaskID: third, StatusID: b.done, TaskIDs: []int64{third},
	})
	if err == nil {
		t.Fatal("expected move to fail when the outbox insert fails")
	}

	// Neither the status nor any position may change.
	assertIDs(t, "pending column", b.column(t, b.todo), []int64{first, second, third})
	if completed := b.column(t, b.done); len(completed) != 0 {
		t.Fatalf("completed column = %v, want empty", completed)
	}
	if events, activities := b.countMoves(t, third); events != 0 || activities != 0 {
		t.Fatalf("failed move recorded events=%d activities=%d, want 0", events, activities)
	}
}

func TestPostgresStorageMoveTaskAccessChecks(t *testing.T) {
	if os.Getenv("POSTGRES_INTEGRATION") != "1" {
		t.Skip("PostgreSQL integration test is disabled")
	}

	b := newMoveTestBoard(t)
	ctx := context.Background()
	taskID := b.pending[0].ID

	otherUser := uuid.New()
	if _, err := b.db.ExecContext(ctx, `
		INSERT INTO users (id, email, name)
		VALUES ($1, $2, $3)
	`, otherUser, fmt.Sprintf("move-other-%s@example.com", otherUser), "Other User"); err != nil {
		t.Fatalf("create other user: %v", err)
	}
	otherBoard, err := b.storage.CreateBoardForUserContext(ctx, b.userID, "Second board")
	if err != nil {
		t.Fatalf("create second board: %v", err)
	}

	move := task.TaskMove{
		BoardID: b.board.ID, TaskID: taskID, StatusID: b.progress, TaskIDs: []int64{taskID},
	}

	if err := b.storage.MoveTaskForUserContext(ctx, otherUser, move); !errors.Is(err, task.ErrBoardNotFound) {
		t.Fatalf("foreign user move error = %v, want %v", err, task.ErrBoardNotFound)
	}

	wrongBoard := move
	wrongBoard.BoardID = otherBoard.ID
	if err := b.storage.MoveTaskForUserContext(ctx, b.userID, wrongBoard); !errors.Is(err, task.ErrNotFound) {
		t.Fatalf("move via another board error = %v, want %v", err, task.ErrNotFound)
	}

	missing := move
	missing.TaskID = 999999999
	missing.TaskIDs = []int64{999999999}
	if err := b.storage.MoveTaskForUserContext(ctx, b.userID, missing); !errors.Is(err, task.ErrNotFound) {
		t.Fatalf("missing task move error = %v, want %v", err, task.ErrNotFound)
	}

	assertIDs(t, "pending column", b.column(t, b.todo),
		[]int64{b.pending[0].ID, b.pending[1].ID, b.pending[2].ID})

	adminID := uuid.New()
	if _, err := b.db.ExecContext(ctx, `
		INSERT INTO users (id, email, name, role)
		VALUES ($1, $2, $3, 'admin')
	`, adminID, fmt.Sprintf("move-admin-%s@example.com", adminID), "Admin"); err != nil {
		t.Fatalf("create admin: %v", err)
	}
	if err := b.storage.MoveTaskForAdminContext(ctx, adminID, move); err != nil {
		t.Fatalf("admin move: %v", err)
	}
	assertIDs(t, "processing column", b.column(t, b.progress), []int64{taskID})

	activities, _, err := b.storage.ListActivityForAdminContext(ctx, taskID, 10, 0)
	if err != nil {
		t.Fatalf("list activity: %v", err)
	}
	if activities[0].Action != task.ActivityMoved ||
		activities[0].ActorID == nil || *activities[0].ActorID != adminID {
		t.Fatalf("admin move activity = %+v, want moved by %s", activities[0], adminID)
	}
}

// TestPostgresStorageConcurrentMovesFromSameView runs two moves built from
// the same view of an empty column at once. The board lock serializes them:
// exactly one wins, and the other sees that the column changed.
func TestPostgresStorageConcurrentMovesFromSameView(t *testing.T) {
	if os.Getenv("POSTGRES_INTEGRATION") != "1" {
		t.Skip("PostgreSQL integration test is disabled")
	}

	b := newMoveTestBoard(t)
	secondStorage := NewPostgresStorage(openSameSchemaDB(t, b.db))
	ctx := context.Background()
	first, second := b.pending[0].ID, b.pending[1].ID

	storages := []*PostgresStorage{b.storage, secondStorage}
	taskIDs := []int64{first, second}
	errs := make([]error, 2)

	var wg sync.WaitGroup
	for i := range storages {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			errs[i] = storages[i].MoveTaskForUserContext(ctx, b.userID, task.TaskMove{
				BoardID:  b.board.ID,
				TaskID:   taskIDs[i],
				StatusID: b.progress,
				TaskIDs:  []int64{taskIDs[i]},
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

	if processing := b.column(t, b.progress); len(processing) != 1 {
		t.Fatalf("processing column = %v, want exactly one task", processing)
	}
	if pending := b.column(t, b.todo); len(pending) != 2 {
		t.Fatalf("pending column = %v, want two tasks", pending)
	}
}

// openSameSchemaDB opens a second single-connection pool on the test schema
// of db, so a test can run two transactions at the same time.
func openSameSchemaDB(t *testing.T, db *sql.DB) *sql.DB {
	t.Helper()

	var schema string
	if err := db.QueryRow("SELECT current_schema()").Scan(&schema); err != nil {
		t.Fatalf("get test schema: %v", err)
	}

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	second, err := database.NewPostgresDB(cfg)
	if err != nil {
		t.Fatalf("connect second pool: %v", err)
	}
	second.SetMaxOpenConns(1)
	t.Cleanup(func() {
		if err := second.Close(); err != nil {
			t.Errorf("close second pool: %v", err)
		}
	})

	if _, err := second.Exec("SET search_path TO " + schema); err != nil {
		t.Fatalf("set second pool search_path: %v", err)
	}
	return second
}
