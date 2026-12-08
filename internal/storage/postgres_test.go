package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Arman9128/go-backend-engineering/internal/config"
	"github.com/Arman9128/go-backend-engineering/internal/database"
	"github.com/Arman9128/go-backend-engineering/internal/task"
)

func TestPostgresStorageMigrationCreatesDefaultBoards(t *testing.T) {
	if os.Getenv("POSTGRES_INTEGRATION") != "1" {
		t.Skip("PostgreSQL integration test is disabled")
	}

	db := newPostgresTestDB(t, 8)
	ctx := context.Background()

	userIDs := []uuid.UUID{uuid.New(), uuid.New()}
	for i, userID := range userIDs {
		_, err := db.ExecContext(ctx, `
			INSERT INTO users (id, email, name)
			VALUES ($1, $2, $3)
		`, userID, fmt.Sprintf("board-migration-%d@example.com", i), fmt.Sprintf("User %d", i))
		if err != nil {
			t.Fatalf("insert user %d: %v", i, err)
		}
	}

	tasks := []struct {
		name   string
		userID *uuid.UUID
	}{
		{name: "user-one-task-a", userID: &userIDs[0]},
		{name: "user-one-task-b", userID: &userIDs[0]},
		{name: "user-two-task", userID: &userIDs[1]},
		{name: "unowned-task"},
	}

	for _, taskData := range tasks {
		_, err := db.ExecContext(ctx, `
			INSERT INTO tasks (name, user_id)
			VALUES ($1, $2)
		`, taskData.name, taskData.userID)
		if err != nil {
			t.Fatalf("insert task %q: %v", taskData.name, err)
		}
	}

	migration, err := os.ReadFile("../../migrations/009_create_boards.up.sql")
	if err != nil {
		t.Fatalf("read migration 009: %v", err)
	}
	if _, err := db.ExecContext(ctx, string(migration)); err != nil {
		t.Fatalf("apply migration 009: %v", err)
	}

	var boardCount int
	err = db.QueryRowContext(ctx, `
		SELECT COUNT(*)
		FROM boards
		WHERE is_default = TRUE
	`).Scan(&boardCount)
	if err != nil {
		t.Fatalf("count default boards: %v", err)
	}
	if boardCount != len(userIDs) {
		t.Fatalf("default board count = %d, want %d", boardCount, len(userIDs))
	}

	rows, err := db.QueryContext(ctx, `
		SELECT t.name, t.user_id::text, t.board_id, b.user_id::text
		FROM tasks AS t
		LEFT JOIN boards AS b ON b.id = t.board_id
		ORDER BY t.name
	`)
	if err != nil {
		t.Fatalf("query migrated tasks: %v", err)
	}

	checked := 0
	for rows.Next() {
		var name string
		var taskUserID, boardUserID sql.NullString
		var boardID sql.NullInt64

		if err := rows.Scan(&name, &taskUserID, &boardID, &boardUserID); err != nil {
			t.Fatalf("scan migrated task: %v", err)
		}

		switch name {
		case "user-one-task-a", "user-one-task-b":
			if !boardID.Valid || !boardUserID.Valid || boardUserID.String != userIDs[0].String() {
				t.Errorf("task %q was not assigned to user one's board", name)
			}
		case "user-two-task":
			if !boardID.Valid || !boardUserID.Valid || boardUserID.String != userIDs[1].String() {
				t.Errorf("task %q was not assigned to user two's board", name)
			}
		case "unowned-task":
			if taskUserID.Valid || boardID.Valid || boardUserID.Valid {
				t.Errorf("unowned task unexpectedly has an owner or board")
			}
		default:
			t.Errorf("unexpected migrated task %q", name)
		}
		checked++
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate migrated tasks: %v", err)
	}
	if checked != len(tasks) {
		t.Fatalf("checked tasks = %d, want %d", checked, len(tasks))
	}
	if err := rows.Close(); err != nil {
		t.Fatalf("close migrated task rows: %v", err)
	}

	_, err = db.ExecContext(ctx, `
		INSERT INTO boards (user_id, name, is_default)
		VALUES ($1, 'Another Default Board', TRUE)
	`, userIDs[0])
	if err == nil {
		t.Fatal("creating a second default board succeeded, want unique constraint violation")
	}

	if _, err := db.ExecContext(ctx, "DELETE FROM users WHERE id = $1", userIDs[0]); err != nil {
		t.Fatalf("delete first user: %v", err)
	}

	var remainingBoards int
	err = db.QueryRowContext(ctx, `
		SELECT COUNT(*)
		FROM boards
		WHERE user_id = $1
	`, userIDs[0]).Scan(&remainingBoards)
	if err != nil {
		t.Fatalf("count boards after user deletion: %v", err)
	}
	if remainingBoards != 0 {
		t.Fatalf("boards remaining after user deletion = %d, want 0", remainingBoards)
	}

	var detachedTasks int
	err = db.QueryRowContext(ctx, `
		SELECT COUNT(*)
		FROM tasks
		WHERE name IN ('user-one-task-a', 'user-one-task-b')
		  AND user_id IS NULL
		  AND board_id IS NULL
	`).Scan(&detachedTasks)
	if err != nil {
		t.Fatalf("count detached tasks: %v", err)
	}
	if detachedTasks != 2 {
		t.Fatalf("detached tasks = %d, want 2", detachedTasks)
	}
}

func TestPostgresStorageSaveAndUpdateStatus(t *testing.T) {
	if os.Getenv("POSTGRES_INTEGRATION") != "1" {
		t.Skip("PostgreSQL integration test is disabled")
	}

	db := newPostgresTestDB(t)
	var err error

	storage := NewPostgresStorage(db)

	taskData := &task.Task{
		Name:        "integration-test-task",
		Description: "Integration test description",
		Status:      task.StatusPending,
		Tags:        []string{"go", "postgres"},
	}

	if err := storage.Save(taskData); err != nil {
		t.Fatalf("save task: %v", err)
	}

	if taskData.ID <= 0 {
		t.Fatalf("expected generated ID, got %d", taskData.ID)
	}

	if taskData.CreatedAt.IsZero() {
		t.Fatal("expected database-generated CreatedAt")
	}

	defer func() {
		if _, err := db.Exec(
			"DELETE FROM outbox_events WHERE aggregate_type = $1 AND aggregate_id = $2",
			"task", taskData.ID,
		); err != nil {
			t.Errorf("cleanup outbox event: %v", err)
		}

		if _, err := db.Exec("DELETE FROM tasks WHERE id = $1", taskData.ID); err != nil {
			t.Errorf("cleanup task: %v", err)
		}
	}()

	var (
		name        string
		description string
		status      string
		tags        []string
		createdAt   sql.NullTime
	)

	err = db.QueryRowContext(
		context.Background(),
		`SELECT name, description, status, tags, created_at FROM tasks WHERE id = $1`,
		taskData.ID,
	).Scan(&name, &description, &status, &tags, &createdAt)

	if err != nil {
		t.Fatalf("query saved task: %v", err)
	}

	if name != taskData.Name {
		t.Errorf("expected name %q, got %q", taskData.Name, name)
	}

	if description != taskData.Description {
		t.Errorf("expected description %q, got %q", taskData.Description, description)
	}

	if status != task.StatusPending {
		t.Errorf("expected status %q, got %q", task.StatusPending, status)
	}

	if !reflect.DeepEqual(tags, taskData.Tags) {
		t.Errorf("expected tags %v, got %v", taskData.Tags, tags)
	}

	if !createdAt.Valid {
		t.Fatal("expected valid created_at")
	}

	if err := storage.UpdateStatus(taskData.ID, task.StatusCompleted); err != nil {
		t.Fatalf("update task status: %v", err)
	}

	var updatedStatus string

	err = db.QueryRow(
		"SELECT status FROM tasks WHERE id = $1",
		taskData.ID,
	).Scan(&updatedStatus)

	if err != nil {
		t.Fatalf("query updated status: %v", err)
	}

	if updatedStatus != task.StatusCompleted {
		t.Errorf("expected status %q, got %q", task.StatusCompleted, updatedStatus)
	}
}

func TestPostgresStorageCompleteTaskContext(t *testing.T) {
	if os.Getenv("POSTGRES_INTEGRATION") != "1" {
		t.Skip("PostgreSQL integration test is disabled")
	}

	db := newPostgresTestDB(t)
	var err error

	ctx := context.Background()
	storage := NewPostgresStorage(db)

	taskData := &task.Task{
		Name:   "complete-task-integration-test",
		Status: task.StatusPending,
	}

	if err := storage.Save(taskData); err != nil {
		t.Fatalf("save task: %v", err)
	}

	defer func() {
		if _, err := db.ExecContext(ctx,
			"DELETE FROM outbox_events WHERE aggregate_type = $1 AND aggregate_id = $2",
			"task", taskData.ID,
		); err != nil {
			t.Errorf("cleanup outbox event: %v", err)
		}

		if _, err := db.ExecContext(ctx,
			"DELETE FROM tasks WHERE id = $1", taskData.ID,
		); err != nil {
			t.Errorf("cleanup task: %v", err)
		}
	}()

	if err := storage.CompleteTaskContext(ctx, taskData.ID); err != nil {
		t.Fatalf("complete pending task: %v", err)
	}

	activities, activityTotal, err := storage.ListActivityForAdminContext(ctx, taskData.ID, 20, 0)
	if err != nil {
		t.Fatalf("list task completion activity: %v", err)
	}
	if activityTotal != 2 || len(activities) != 2 {
		t.Fatalf("task activity count = %d, items = %d, want 2", activityTotal, len(activities))
	}
	if activities[0].Action != task.ActivityStatusChanged {
		t.Fatalf("latest activity action = %q, want %q", activities[0].Action, task.ActivityStatusChanged)
	}
	if activities[0].ActorID != nil {
		t.Fatalf("system activity actor ID = %v, want nil", activities[0].ActorID)
	}
	if activities[0].Details["old_status"] != task.StatusPending ||
		activities[0].Details["new_status"] != task.StatusCompleted {
		t.Fatalf("completion activity details = %+v", activities[0].Details)
	}
	if activities[1].Action != task.ActivityCreated {
		t.Fatalf("creation activity action = %q, want %q", activities[1].Action, task.ActivityCreated)
	}

	var eventCount int
	err = db.QueryRowContext(ctx, `
		SELECT COUNT(*)
		FROM outbox_events
		WHERE aggregate_type = $1 AND aggregate_id = $2 AND event_type = $3
	`, "task", taskData.ID, "task.status_changed").Scan(&eventCount)
	if err != nil {
		t.Fatalf("count task status events: %v", err)
	}
	if eventCount != 1 {
		t.Fatalf("task status event count = %d, want 1", eventCount)
	}

	var payload []byte
	err = db.QueryRowContext(ctx, `
		SELECT payload
		FROM outbox_events
		WHERE aggregate_type = $1 AND aggregate_id = $2 AND event_type = $3
	`, "task", taskData.ID, "task.status_changed").Scan(&payload)
	if err != nil {
		t.Fatalf("get task status event payload: %v", err)
	}

	var event map[string]json.RawMessage
	if err := json.Unmarshal(payload, &event); err != nil {
		t.Fatalf("decode task status event payload: %v", err)
	}

	var eventID int64
	if err := json.Unmarshal(event["id"], &eventID); err != nil {
		t.Fatalf("decode event task ID: %v", err)
	}
	if eventID != taskData.ID {
		t.Errorf("event task ID = %d, want %d", eventID, taskData.ID)
	}
	if string(event["user_id"]) != "null" {
		t.Errorf("event user_id = %s, want null", event["user_id"])
	}

	var oldStatus, newStatus string
	if err := json.Unmarshal(event["old_status"], &oldStatus); err != nil {
		t.Fatalf("decode event old_status: %v", err)
	}
	if err := json.Unmarshal(event["new_status"], &newStatus); err != nil {
		t.Fatalf("decode event new_status: %v", err)
	}
	if oldStatus != task.StatusPending {
		t.Errorf("event old_status = %q, want %q", oldStatus, task.StatusPending)
	}
	if newStatus != task.StatusCompleted {
		t.Errorf("event new_status = %q, want %q", newStatus, task.StatusCompleted)
	}

	foundTask, err := storage.GetByIDContext(ctx, taskData.ID)
	if err != nil {
		t.Fatalf("get completed task: %v", err)
	}
	if foundTask.Status != task.StatusCompleted {
		t.Fatalf("task status = %q, want %q", foundTask.Status, task.StatusCompleted)
	}

	if err := storage.CompleteTaskContext(ctx, taskData.ID); err != nil {
		t.Fatalf("complete already completed task: %v", err)
	}

	err = db.QueryRowContext(ctx, `
		SELECT COUNT(*)
		FROM outbox_events
		WHERE aggregate_type = $1 AND aggregate_id = $2 AND event_type = $3
	`, "task", taskData.ID, "task.status_changed").Scan(&eventCount)
	if err != nil {
		t.Fatalf("count task status events after duplicate completion: %v", err)
	}
	if eventCount != 1 {
		t.Errorf("task status event count after duplicate completion = %d, want 1", eventCount)
	}

	if err := storage.UpdateStatus(taskData.ID, task.StatusProcessing); err != nil {
		t.Fatalf("set processing status: %v", err)
	}

	err = storage.CompleteTaskContext(ctx, taskData.ID)
	if !errors.Is(err, task.ErrInvalidTransition) {
		t.Fatalf("complete processing task error = %v, want ErrInvalidTransition", err)
	}

	err = storage.CompleteTaskContext(ctx, 9223372036854775807)
	if !errors.Is(err, task.ErrNotFound) {
		t.Fatalf("complete missing task error = %v, want ErrNotFound", err)
	}

	canceledCtx, cancel := context.WithCancel(ctx)
	cancel()

	err = storage.CompleteTaskContext(canceledCtx, taskData.ID)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("complete task with canceled context error = %v, want context.Canceled", err)
	}
}

func TestPostgresStorageCompleteTaskContextConcurrent(t *testing.T) {
	if os.Getenv("POSTGRES_INTEGRATION") != "1" {
		t.Skip("PostgreSQL integration test is disabled")
	}

	db := newPostgresTestDB(t)
	var err error

	ctx := context.Background()
	storage := NewPostgresStorage(db)

	taskData := &task.Task{
		Name:   "concurrent-complete-task-integration-test",
		Status: task.StatusPending,
	}

	if err := storage.Save(taskData); err != nil {
		t.Fatalf("save task: %v", err)
	}

	defer func() {
		if _, err := db.ExecContext(ctx,
			"DELETE FROM outbox_events WHERE aggregate_type = $1 AND aggregate_id = $2",
			"task", taskData.ID,
		); err != nil {
			t.Errorf("cleanup outbox event: %v", err)
		}

		if _, err := db.ExecContext(ctx,
			"DELETE FROM tasks WHERE id = $1", taskData.ID,
		); err != nil {
			t.Errorf("cleanup task: %v", err)
		}
	}()

	const concurrentCalls = 20

	start := make(chan struct{})
	errs := make(chan error, concurrentCalls)

	var wg sync.WaitGroup
	wg.Add(concurrentCalls)

	for i := 0; i < concurrentCalls; i++ {
		go func() {
			defer wg.Done()

			<-start
			errs <- storage.CompleteTaskContext(ctx, taskData.ID)
		}()
	}

	close(start)
	wg.Wait()
	close(errs)

	for err := range errs {
		if err != nil {
			t.Errorf("concurrent CompleteTaskContext() error = %v, want nil", err)
		}
	}

	foundTask, err := storage.GetByIDContext(ctx, taskData.ID)
	if err != nil {
		t.Fatalf("get concurrently completed task: %v", err)
	}

	if foundTask.Status != task.StatusCompleted {
		t.Fatalf("task status = %q, want %q", foundTask.Status, task.StatusCompleted)
	}
}

func TestPostgresStorageSaveRollsBackWhenOutboxInsertFails(t *testing.T) {
	if os.Getenv("POSTGRES_INTEGRATION") != "1" {
		t.Skip("PostgreSQL integration test is disabled")
	}

	db := newPostgresTestDB(t)
	var err error

	ctx := context.Background()

	_, err = db.ExecContext(ctx, `
                CREATE OR REPLACE FUNCTION test_fail_outbox_insert()
                RETURNS trigger AS $$
                BEGIN
                        RAISE EXCEPTION 'forced outbox insert failure';
                END;
                $$ LANGUAGE plpgsql
        `)
	if err != nil {
		t.Fatalf("create test trigger function: %v", err)
	}

	defer func() {
		_, err := db.ExecContext(ctx,
			"DROP FUNCTION IF EXISTS test_fail_outbox_insert()")
		if err != nil {
			t.Errorf("drop test trigger function: %v", err)
		}
	}()

	_, err = db.ExecContext(ctx, `
                CREATE TRIGGER test_fail_outbox_insert_trigger
                BEFORE INSERT ON outbox_events
                FOR EACH ROW
                EXECUTE FUNCTION test_fail_outbox_insert()
        `)
	if err != nil {
		t.Fatalf("create test trigger: %v", err)
	}

	defer func() {
		_, err := db.ExecContext(ctx, `
                        DROP TRIGGER IF EXISTS test_fail_outbox_insert_trigger
                        ON outbox_events
                `)
		if err != nil {
			t.Errorf("drop test trigger: %v", err)
		}
	}()

	taskData := &task.Task{
		Name:   "rollback-integration-test",
		Status: task.StatusPending,
		Tags:   []string{"rollback"},
	}

	storage := NewPostgresStorage(db)

	err = storage.Save(taskData)
	if err == nil {
		t.Fatal("expected Save to fail when outbox insert fails")
	}

	var count int

	err = db.QueryRowContext(ctx, `
                SELECT COUNT(*)
                FROM tasks
                WHERE name = $1
        `, taskData.Name).Scan(&count)

	if err != nil {
		t.Fatalf("query task after rollback: %v", err)
	}

	if count != 0 {
		t.Errorf("expected task to be rolled back, found %d records", count)
	}

	var activityCount int
	if err := db.QueryRowContext(ctx, `
		SELECT COUNT(*)
		FROM task_activity
		WHERE task_id = $1
	`, taskData.ID).Scan(&activityCount); err != nil {
		t.Fatalf("query task activity after rollback: %v", err)
	}
	if activityCount != 0 {
		t.Errorf("expected task activity to be rolled back, found %d records", activityCount)
	}
}

func TestPostgresStorageSaveTaskInSelectedBoard(t *testing.T) {
	if os.Getenv("POSTGRES_INTEGRATION") != "1" {
		t.Skip("PostgreSQL integration test is disabled")
	}

	db := newPostgresTestDB(t)
	ctx := context.Background()
	storage := NewPostgresStorage(db)

	userA := uuid.New()
	userB := uuid.New()

	for i, userID := range []uuid.UUID{userA, userB} {
		_, err := db.ExecContext(ctx, `
                        INSERT INTO users (id, email, name)
                        VALUES ($1, $2, $3)
                `, userID, fmt.Sprintf("selected-board-%d-%s@example.com", i, userID), "Selected Board Test")
		if err != nil {
			t.Fatalf("create test user %d: %v", i, err)
		}
	}

	var savedTaskID int64
	t.Cleanup(func() {
		if savedTaskID != 0 {
			if _, err := db.ExecContext(ctx, `
                                DELETE FROM outbox_events
                                WHERE aggregate_type = 'task' AND aggregate_id = $1
                        `, savedTaskID); err != nil {
				t.Errorf("cleanup task outbox event: %v", err)
			}
		}
		for _, userID := range []uuid.UUID{userA, userB} {
			if _, err := db.ExecContext(ctx, `
                                DELETE FROM users WHERE id = $1
                        `, userID); err != nil {
				t.Errorf("cleanup test user %s: %v", userID, err)
			}
		}
	})

	boardA, err := storage.CreateBoardForUserContext(ctx, userA, "User A board")
	if err != nil {
		t.Fatalf("create user A board: %v", err)
	}
	boardB, err := storage.CreateBoardForUserContext(ctx, userB, "User B board")
	if err != nil {
		t.Fatalf("create user B board: %v", err)
	}

	selectedBoardTask := &task.Task{
		UserID:      &userA,
		BoardID:     &boardA.ID,
		Name:        "task-in-selected-board",
		Description: "Selected board integration test",
		Status:      task.StatusPending,
	}
	if err := storage.SaveForUserContext(ctx, selectedBoardTask); err != nil {
		t.Fatalf("save task in selected board: %v", err)
	}
	savedTaskID = selectedBoardTask.ID

	var storedBoardID int64
	if err := db.QueryRowContext(ctx, `
                SELECT board_id FROM tasks WHERE id = $1 AND user_id = $2
        `, selectedBoardTask.ID, userA).Scan(&storedBoardID); err != nil {
		t.Fatalf("query task board: %v", err)
	}
	if storedBoardID != boardA.ID {
		t.Errorf("stored board_id = %d, want %d", storedBoardID, boardA.ID)
	}
	if selectedBoardTask.BoardID == nil || *selectedBoardTask.BoardID != boardA.ID {
		t.Errorf("task BoardID = %v, want %d", selectedBoardTask.BoardID, boardA.ID)
	}

	foreignBoardTask := &task.Task{
		UserID:  &userB,
		BoardID: &boardA.ID,
		Name:    "task-in-foreign-board",
		Status:  task.StatusPending,
	}
	if err := storage.SaveForUserContext(ctx, foreignBoardTask); !errors.Is(err, task.ErrBoardNotFound) {
		t.Fatalf("save task in another user's board error = %v, want %v", err, task.ErrBoardNotFound)
	}

	var foreignTaskCount int
	if err := db.QueryRowContext(ctx, `
                SELECT COUNT(*) FROM tasks WHERE name = $1
        `, foreignBoardTask.Name).Scan(&foreignTaskCount); err != nil {
		t.Fatalf("count task rejected for foreign board: %v", err)
	}
	if foreignTaskCount != 0 {
		t.Errorf("foreign-board task count = %d, want 0", foreignTaskCount)
	}

	if boardB.ID == boardA.ID {
		t.Fatalf("test boards unexpectedly share ID %d", boardA.ID)
	}
}

func TestPostgresStorageTaskOwnership(t *testing.T) {
	if os.Getenv("POSTGRES_INTEGRATION") != "1" {
		t.Skip("PostgreSQL integration test is disabled")
	}

	db := newPostgresTestDB(t)
	var err error

	ctx := context.Background()
	storage := NewPostgresStorage(db)

	userA := uuid.New()
	userB := uuid.New()

	for _, user := range []struct {
		id    uuid.UUID
		email string
	}{
		{id: userA, email: userA.String() + "@ownership-test.local"},
		{id: userB, email: userB.String() + "@ownership-test.local"},
	} {
		_, err := db.ExecContext(ctx, `
			INSERT INTO users (id, email, name)
			VALUES ($1, $2, $3)
		`, user.id, user.email, "Ownership Test")
		if err != nil {
			t.Fatalf("create test user: %v", err)
		}
	}

	defer func() {
		for _, userID := range []uuid.UUID{userA, userB} {
			if _, err := db.ExecContext(ctx,
				"DELETE FROM users WHERE id = $1", userID,
			); err != nil {
				t.Errorf("cleanup test user %s: %v", userID, err)
			}
		}
	}()

	taskA := &task.Task{
		UserID:      &userA,
		Name:        "ownership-test-user-a",
		Description: "Ownership test description",
		Status:      task.StatusPending,
	}
	taskB := &task.Task{
		UserID: &userB,
		Name:   "ownership-test-user-b",
		Status: task.StatusPending,
	}
	internalTask := &task.Task{
		Name:   "ownership-test-internal",
		Status: task.StatusPending,
	}

	for _, taskData := range []*task.Task{taskA, taskB} {
		if err := storage.SaveForUserContext(ctx, taskData); err != nil {
			t.Fatalf("save user task: %v", err)
		}
	}

	if err := storage.Save(internalTask); err != nil {
		t.Fatalf("save internal task: %v", err)
	}

	defer func() {
		for _, taskID := range []int64{taskA.ID, taskB.ID, internalTask.ID} {
			if _, err := db.ExecContext(ctx, `
				DELETE FROM outbox_events
				WHERE aggregate_type = $1 AND aggregate_id = $2
			`, "task", taskID); err != nil {
				t.Errorf("cleanup outbox events for task %d: %v", taskID, err)
			}

			if _, err := db.ExecContext(ctx,
				"DELETE FROM tasks WHERE id = $1", taskID,
			); err != nil {
				t.Errorf("cleanup task %d: %v", taskID, err)
			}
		}
	}()

	// Verify task.created events contain the correct owner.
	for _, expected := range []struct {
		taskID int64
		userID *uuid.UUID
	}{
		{taskA.ID, &userA},
		{taskB.ID, &userB},
		{internalTask.ID, nil},
	} {
		var payload []byte
		err := db.QueryRowContext(ctx, `
			SELECT payload FROM outbox_events
			WHERE aggregate_type = $1 AND aggregate_id = $2 AND event_type = $3
		`, "task", expected.taskID, "task.created").Scan(&payload)
		if err != nil {
			t.Fatalf("query task.created event for task %d: %v", expected.taskID, err)
		}

		var event map[string]json.RawMessage
		if err := json.Unmarshal(payload, &event); err != nil {
			t.Fatalf("unmarshal task.created payload: %v", err)
		}

		var got *uuid.UUID
		if string(event["user_id"]) != "null" {
			var value uuid.UUID
			if err := json.Unmarshal(event["user_id"], &value); err != nil {
				t.Fatalf("unmarshal user_id for task %d: %v", expected.taskID, err)
			}
			got = &value
		}

		if !reflect.DeepEqual(got, expected.userID) {
			t.Errorf("task.created user_id for task %d = %v, want %v", expected.taskID, got, expected.userID)
		}
	}

	// The owner can read their task.
	foundTask, err := storage.GetByIDForUserContext(ctx, userA, taskA.ID)
	if err != nil {
		t.Fatalf("owner cannot read own task: %v", err)
	}
	if foundTask.UserID == nil || *foundTask.UserID != userA {
		t.Fatalf("task owner = %v, want %s", foundTask.UserID, userA)
	}
	if foundTask.Description != taskA.Description {
		t.Fatalf("task description = %q, want %q", foundTask.Description, taskA.Description)
	}

	// Another user cannot read the task.
	_, err = storage.GetByIDForUserContext(ctx, userB, taskA.ID)
	if !errors.Is(err, task.ErrNotFound) {
		t.Fatalf("foreign task read error = %v, want ErrNotFound", err)
	}

	// An ordinary user cannot read an internal task without an owner.
	_, err = storage.GetByIDForUserContext(ctx, userA, internalTask.ID)
	if !errors.Is(err, task.ErrNotFound) {
		t.Fatalf("internal task read error = %v, want ErrNotFound", err)
	}

	// An administrator can read tasks regardless of ownership.
	adminTask, err := storage.GetByIDForAdminContext(ctx, taskA.ID)
	if err != nil {
		t.Fatalf("admin cannot read user task: %v", err)
	}
	if adminTask.Description != taskA.Description {
		t.Fatalf("admin task description = %q, want %q", adminTask.Description, taskA.Description)
	}
	if _, err := storage.GetByIDForAdminContext(ctx, internalTask.ID); err != nil {
		t.Fatalf("admin cannot read internal task: %v", err)
	}

	// The owner can update their task.
	if err := storage.UpdateStatusForUserContext(
		ctx, userA, taskA.ID, task.StatusProcessing,
	); err != nil {
		t.Fatalf("owner cannot update own task: %v", err)
	}

	// Another user cannot update the task.
	err = storage.UpdateStatusForUserContext(
		ctx, userB, taskA.ID, task.StatusFailed,
	)
	if !errors.Is(err, task.ErrNotFound) {
		t.Fatalf("foreign task update error = %v, want ErrNotFound", err)
	}

	// Verify the foreign update did not change the status.
	foundTask, err = storage.GetByIDForAdminContext(ctx, taskA.ID)
	if err != nil {
		t.Fatalf("get task after foreign update: %v", err)
	}
	if foundTask.Status != task.StatusProcessing {
		t.Fatalf("task status = %q, want %q", foundTask.Status, task.StatusProcessing)
	}

	// An administrator can update any task.
	if err := storage.UpdateStatusForAdminContext(
		ctx, internalTask.ID, task.StatusCompleted,
	); err != nil {
		t.Fatalf("admin cannot update internal task: %v", err)
	}

	// Activity records the administrator as the actor, not the task owner.
	if err := storage.UpdateStatusForAdminActorContext(
		ctx, userB, taskA.ID, task.StatusFailed,
	); err != nil {
		t.Fatalf("admin cannot update another user's task with actor: %v", err)
	}

	activities, total, err := storage.ListActivityForAdminContext(ctx, taskA.ID, 20, 0)
	if err != nil {
		t.Fatalf("list admin-updated task activity: %v", err)
	}
	if total != 3 || len(activities) != 3 {
		t.Fatalf("task activity count = %d, items = %d, want 3", total, len(activities))
	}
	if activities[0].Action != task.ActivityStatusChanged {
		t.Fatalf("admin activity action = %q, want %q", activities[0].Action, task.ActivityStatusChanged)
	}
	if activities[0].ActorID == nil || *activities[0].ActorID != userB {
		t.Fatalf("admin activity actor ID = %v, want %s", activities[0].ActorID, userB)
	}
	if activities[0].Details["old_status"] != task.StatusProcessing ||
		activities[0].Details["new_status"] != task.StatusFailed {
		t.Fatalf("admin status activity details = %+v", activities[0].Details)
	}
}

func TestPostgresStorageListTasks(t *testing.T) {
	if os.Getenv("POSTGRES_INTEGRATION") != "1" {
		t.Skip("PostgreSQL integration test is disabled")
	}

	db := newPostgresTestDB(t)
	var err error

	ctx := context.Background()
	storage := NewPostgresStorage(db)

	userA := uuid.New()
	userB := uuid.New()

	for _, user := range []struct {
		id    uuid.UUID
		email string
	}{
		{id: userA, email: userA.String() + "@list-test.local"},
		{id: userB, email: userB.String() + "@list-test.local"},
	} {
		_, err := db.ExecContext(ctx, `
			INSERT INTO users (id, email, name)
			VALUES ($1, $2, $3)
		`, user.id, user.email, "List Test")
		if err != nil {
			t.Fatalf("create test user: %v", err)
		}
	}

	defer func() {
		for _, userID := range []uuid.UUID{userA, userB} {
			if _, err := db.ExecContext(ctx,
				"DELETE FROM users WHERE id = $1", userID,
			); err != nil {
				t.Errorf("cleanup test user %s: %v", userID, err)
			}
		}
	}()

	taskA1 := &task.Task{
		UserID:      &userA,
		Name:        "list-test-user-a-1",
		Description: "First task description",
		Status:      task.StatusPending,
		Tags:        []string{"first"},
	}
	taskA2 := &task.Task{
		UserID:      &userA,
		Name:        "list-test-user-a-2",
		Description: "Second task description",
		Status:      task.StatusPending,
		Tags:        []string{"second"},
	}
	taskB := &task.Task{
		UserID: &userB,
		Name:   "list-test-user-b",
		Status: task.StatusPending,
	}
	internalTask := &task.Task{
		Name:   "list-test-internal",
		Status: task.StatusPending,
	}

	for _, taskData := range []*task.Task{taskA1, taskA2, taskB} {
		if err := storage.SaveForUserContext(ctx, taskData); err != nil {
			t.Fatalf("save user task: %v", err)
		}
	}
	if err := storage.Save(internalTask); err != nil {
		t.Fatalf("save internal task: %v", err)
	}

	defer func() {
		for _, taskID := range []int64{taskA1.ID, taskA2.ID, taskB.ID, internalTask.ID} {
			if _, err := db.ExecContext(ctx, `
				DELETE FROM outbox_events
				WHERE aggregate_type = $1 AND aggregate_id = $2
			`, "task", taskID); err != nil {
				t.Errorf("cleanup outbox events for task %d: %v", taskID, err)
			}
			if _, err := db.ExecContext(ctx,
				"DELETE FROM tasks WHERE id = $1", taskID,
			); err != nil {
				t.Errorf("cleanup task %d: %v", taskID, err)
			}
		}
	}()

	userItems, userTotal, err := storage.ListForUserContext(ctx, userA, 100, 0)
	if err != nil {
		t.Fatalf("list user tasks: %v", err)
	}
	if userTotal != 2 {
		t.Fatalf("user total = %d, want 2", userTotal)
	}
	if len(userItems) != 2 {
		t.Fatalf("user items length = %d, want 2", len(userItems))
	}
	for _, item := range userItems {
		if item.UserID == nil || *item.UserID != userA {
			t.Errorf("user list returned task %d with incorrect owner", item.ID)
		}
		if item.ID == taskA1.ID && item.Description != taskA1.Description {
			t.Errorf("task %d description = %q, want %q", item.ID, item.Description, taskA1.Description)
		}
		if item.ID == taskA2.ID && item.Description != taskA2.Description {
			t.Errorf("task %d description = %q, want %q", item.ID, item.Description, taskA2.Description)
		}
	}

	userPage, pageTotal, err := storage.ListForUserContext(ctx, userA, 1, 1)
	if err != nil {
		t.Fatalf("list user task page: %v", err)
	}
	if pageTotal != userTotal {
		t.Fatalf("page total = %d, want %d", pageTotal, userTotal)
	}
	if len(userPage) != 1 {
		t.Fatalf("user page length = %d, want 1", len(userPage))
	}
	if userPage[0].ID != userItems[1].ID {
		t.Fatalf("page task ID = %d, want %d", userPage[0].ID, userItems[1].ID)
	}
	if userPage[0].Description != userItems[1].Description {
		t.Fatalf("page description = %q, want %q", userPage[0].Description, userItems[1].Description)
	}

	adminItems, adminTotal, err := storage.ListForAdminContext(ctx, 100, 0)
	if err != nil {
		t.Fatalf("list admin tasks: %v", err)
	}
	if adminTotal < 4 {
		t.Fatalf("admin total = %d, want at least 4", adminTotal)
	}

	wantTaskIDs := map[int64]bool{
		taskA1.ID:       false,
		taskA2.ID:       false,
		taskB.ID:        false,
		internalTask.ID: false,
	}

	for _, item := range adminItems {
		if _, expected := wantTaskIDs[item.ID]; expected {
			wantTaskIDs[item.ID] = true
		}
		if item.ID == internalTask.ID && item.UserID != nil {
			t.Errorf("internal task owner = %v, want nil", item.UserID)
		}
		if item.ID == taskA1.ID && item.Description != taskA1.Description {
			t.Errorf("admin list task %d description = %q, want %q", item.ID, item.Description, taskA1.Description)
		}
		if item.ID == taskA2.ID && item.Description != taskA2.Description {
			t.Errorf("admin list task %d description = %q, want %q", item.ID, item.Description, taskA2.Description)
		}
	}

	for taskID, found := range wantTaskIDs {
		if !found {
			t.Errorf("admin list does not contain test task %d", taskID)
		}
	}
}

func TestPostgresStorageTaskCRUD(t *testing.T) {
	if os.Getenv("POSTGRES_INTEGRATION") != "1" {
		t.Skip("PostgreSQL integration test is disabled")
	}

	db := newPostgresTestDB(t)
	var err error

	ctx := context.Background()
	storage := NewPostgresStorage(db)
	userA := uuid.New()
	userB := uuid.New()

	for _, user := range []uuid.UUID{userA, userB} {
		_, err := db.ExecContext(ctx, `
			INSERT INTO users (id, email, name)
			VALUES ($1, $2, $3)
		`, user, user.String()+"@crud-test.local", "CRUD Test")
		if err != nil {
			t.Fatalf("create test user: %v", err)
		}
	}

	taskA := &task.Task{
		UserID:      &userA,
		Name:        "crud-test-user-task",
		Description: "original description",
		Status:      task.StatusPending,
	}
	internalTask := &task.Task{
		Name:   "crud-test-internal-task",
		Status: task.StatusPending,
	}

	if err := storage.SaveForUserContext(ctx, taskA); err != nil {
		t.Fatalf("save user task: %v", err)
	}
	if err := storage.Save(internalTask); err != nil {
		t.Fatalf("save internal task: %v", err)
	}

	defer func() {
		for _, id := range []int64{taskA.ID, internalTask.ID} {
			if _, err := db.ExecContext(ctx,
				"DELETE FROM outbox_events WHERE aggregate_type = $1 AND aggregate_id = $2",
				"task", id,
			); err != nil {
				t.Errorf("cleanup outbox for task %d: %v", id, err)
			}
			if _, err := db.ExecContext(ctx,
				"DELETE FROM tasks WHERE id = $1", id,
			); err != nil {
				t.Errorf("cleanup task %d: %v", id, err)
			}
		}
		for _, id := range []uuid.UUID{userA, userB} {
			if _, err := db.ExecContext(ctx,
				"DELETE FROM users WHERE id = $1", id,
			); err != nil {
				t.Errorf("cleanup user %s: %v", id, err)
			}
		}
	}()

	if err := storage.UpdateForUserContext(
		ctx, userA, taskA.ID, "crud-test-updated", "updated description",
	); err != nil {
		t.Fatalf("owner update: %v", err)
	}

	var name, description string
	if err := db.QueryRowContext(ctx,
		"SELECT name, description FROM tasks WHERE id = $1", taskA.ID,
	).Scan(&name, &description); err != nil {
		t.Fatalf("query updated task: %v", err)
	}
	if name != "crud-test-updated" || description != "updated description" {
		t.Fatalf("updated task = (%q, %q)", name, description)
	}

	var updatedPayload []byte
	if err := db.QueryRowContext(ctx, `
		SELECT payload FROM outbox_events
		WHERE aggregate_type = 'task' AND aggregate_id = $1
		  AND event_type = 'task.updated'
	`, taskA.ID).Scan(&updatedPayload); err != nil {
		t.Fatalf("query task.updated event: %v", err)
	}

	var updatedEvent struct {
		ID          int64     `json:"id"`
		UserID      uuid.UUID `json:"user_id"`
		Name        string    `json:"name"`
		Description string    `json:"description"`
	}
	if err := json.Unmarshal(updatedPayload, &updatedEvent); err != nil {
		t.Fatalf("decode task.updated event: %v", err)
	}
	if updatedEvent.ID != taskA.ID || updatedEvent.UserID != userA ||
		updatedEvent.Name != "crud-test-updated" ||
		updatedEvent.Description != "updated description" {
		t.Fatalf("task.updated event = %+v", updatedEvent)
	}

	activities, total, err := storage.ListActivityForUserContext(ctx, userA, taskA.ID, 20, 0)
	if err != nil {
		t.Fatalf("list owner task activity: %v", err)
	}
	if total != 2 || len(activities) != 2 {
		t.Fatalf("owner task activity count = %d, items = %d; want 2", total, len(activities))
	}
	if activities[0].Action != task.ActivityUpdated ||
		activities[0].ActorID == nil || *activities[0].ActorID != userA {
		t.Fatalf("task update activity = %+v", activities[0])
	}
	nameChanges, ok := activities[0].Details["name"].(map[string]any)
	if !ok || nameChanges["old"] != "crud-test-user-task" ||
		nameChanges["new"] != "crud-test-updated" {
		t.Fatalf("task update activity name details = %+v", activities[0].Details["name"])
	}
	if activities[1].Action != task.ActivityCreated ||
		activities[1].ActorID == nil || *activities[1].ActorID != userA {
		t.Fatalf("task creation activity = %+v", activities[1])
	}

	foreignActivities, foreignTotal, err := storage.ListActivityForUserContext(ctx, userB, taskA.ID, 20, 0)
	if err != nil {
		t.Fatalf("list foreign task activity: %v", err)
	}
	if foreignTotal != 0 || len(foreignActivities) != 0 {
		t.Fatalf("foreign task activity = %d items, want none", foreignTotal)
	}

	if err := storage.UpdateForUserContext(
		ctx, userB, taskA.ID, "unauthorized", "",
	); !errors.Is(err, task.ErrNotFound) {
		t.Fatalf("foreign update error = %v, want ErrNotFound", err)
	}

	if err := storage.UpdateForUserContext(
		ctx, userA, internalTask.ID, "unauthorized", "",
	); !errors.Is(err, task.ErrNotFound) {
		t.Fatalf("internal task update error = %v, want ErrNotFound", err)
	}

	if err := storage.UpdateForAdminActorContext(
		ctx, userB, internalTask.ID, "admin-updated", "admin description",
	); err != nil {
		t.Fatalf("admin update internal task: %v", err)
	}

	if err := storage.UpdateForAdminContext(
		ctx, 999999999, "missing", "",
	); !errors.Is(err, task.ErrNotFound) {
		t.Fatalf("missing update error = %v, want ErrNotFound", err)
	}

	if err := storage.UpdateStatus(taskA.ID, task.StatusProcessing); err != nil {
		t.Fatalf("set task processing: %v", err)
	}
	if err := storage.UpdateForUserContext(ctx, userA, taskA.ID, "invalid", ""); !errors.Is(err, task.ErrInvalidTransition) {
		t.Fatalf("processing task update error = %v, want ErrInvalidTransition", err)
	}
	if err := storage.DeleteForUserContext(ctx, userA, taskA.ID); err != nil {
		t.Fatalf("owner delete processing task: %v", err)
	}

	if err := storage.DeleteForUserContext(ctx, userB, internalTask.ID); !errors.Is(err, task.ErrNotFound) {
		t.Fatalf("foreign delete error = %v, want ErrNotFound", err)
	}
	if err := storage.DeleteForUserContext(ctx, userA, 999999999); !errors.Is(err, task.ErrNotFound) {
		t.Fatalf("missing delete error = %v, want ErrNotFound", err)
	}

	if err := storage.DeleteForUserContext(ctx, userA, taskA.ID); !errors.Is(err, task.ErrNotFound) {
		t.Fatalf("repeated processing task delete error = %v, want ErrNotFound", err)
	}

	if err := storage.DeleteForAdminActorContext(ctx, userB, internalTask.ID); err != nil {
		t.Fatalf("admin delete internal task: %v", err)
	}

	adminActivities, adminTotal, err := storage.ListActivityForAdminContext(
		ctx, internalTask.ID, 20, 0,
	)
	if err != nil {
		t.Fatalf("list deleted task activity: %v", err)
	}
	if adminTotal != 3 || len(adminActivities) != 3 {
		t.Fatalf("deleted task activity count = %d, items = %d; want 3", adminTotal, len(adminActivities))
	}
	if adminActivities[0].Action != task.ActivityDeleted ||
		adminActivities[0].ActorID == nil || *adminActivities[0].ActorID != userB {
		t.Fatalf("admin delete activity = %+v", adminActivities[0])
	}
	if adminActivities[1].Action != task.ActivityUpdated ||
		adminActivities[1].ActorID == nil || *adminActivities[1].ActorID != userB {
		t.Fatalf("admin update activity = %+v", adminActivities[1])
	}
	if adminActivities[2].Action != task.ActivityCreated {
		t.Fatalf("task creation activity = %+v", adminActivities[2])
	}

	var deletedPayload []byte
	if err := db.QueryRowContext(ctx, `
		SELECT payload FROM outbox_events
		WHERE aggregate_type = 'task' AND aggregate_id = $1
		  AND event_type = 'task.deleted'
	`, internalTask.ID).Scan(&deletedPayload); err != nil {
		t.Fatalf("query task.deleted event: %v", err)
	}

	var deletedEvent struct {
		ID     int64      `json:"id"`
		UserID *uuid.UUID `json:"user_id"`
	}
	if err := json.Unmarshal(deletedPayload, &deletedEvent); err != nil {
		t.Fatalf("decode task.deleted event: %v", err)
	}
	if deletedEvent.ID != internalTask.ID || deletedEvent.UserID != nil {
		t.Fatalf("task.deleted event = %+v, want internal task with null user_id", deletedEvent)
	}

	var remaining int
	if err := db.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM tasks WHERE id = $1", internalTask.ID,
	).Scan(&remaining); err != nil {
		t.Fatalf("check deleted task: %v", err)
	}
	if remaining != 0 {
		t.Fatalf("deleted task still exists: count = %d", remaining)
	}

	for _, status := range []string{
		task.StatusCompleted,
		task.StatusFailed,
		task.StatusRejected,
	} {
		t.Run("owner deletes "+status, func(t *testing.T) {
			owned := &task.Task{
				UserID: &userA,
				Name:   "crud-owner-delete-" + status,
				Status: status,
			}
			if err := storage.SaveForUserContext(ctx, owned); err != nil {
				t.Fatalf("save owner task: %v", err)
			}
			defer func() {
				_, _ = db.ExecContext(ctx,
					"DELETE FROM outbox_events WHERE aggregate_type = 'task' AND aggregate_id = $1",
					owned.ID,
				)
				_, _ = db.ExecContext(ctx, "DELETE FROM tasks WHERE id = $1", owned.ID)
			}()

			if err := storage.DeleteForUserContext(ctx, userA, owned.ID); err != nil {
				t.Fatalf("owner delete task with status %s: %v", status, err)
			}
			var remaining int
			if err := db.QueryRowContext(ctx,
				"SELECT COUNT(*) FROM tasks WHERE id = $1", owned.ID,
			).Scan(&remaining); err != nil {
				t.Fatalf("check deleted owner task: %v", err)
			}
			if remaining != 0 {
				t.Fatalf("owner-deleted task still exists: count = %d", remaining)
			}
		})

		t.Run("admin deletes "+status, func(t *testing.T) {
			internal := &task.Task{
				Name:   "crud-admin-delete-" + status,
				Status: status,
			}
			if err := storage.Save(internal); err != nil {
				t.Fatalf("save internal task: %v", err)
			}
			defer func() {
				_, _ = db.ExecContext(ctx,
					"DELETE FROM outbox_events WHERE aggregate_type = 'task' AND aggregate_id = $1",
					internal.ID,
				)
				_, _ = db.ExecContext(ctx, "DELETE FROM tasks WHERE id = $1", internal.ID)
			}()

			if err := storage.DeleteForAdminContext(ctx, internal.ID); err != nil {
				t.Fatalf("admin delete task with status %s: %v", status, err)
			}
			var remaining int
			if err := db.QueryRowContext(ctx,
				"SELECT COUNT(*) FROM tasks WHERE id = $1", internal.ID,
			).Scan(&remaining); err != nil {
				t.Fatalf("check deleted internal task: %v", err)
			}
			if remaining != 0 {
				t.Fatalf("admin-deleted task still exists: count = %d", remaining)
			}
		})
	}

	canceledCtx, cancel := context.WithCancel(ctx)
	cancel()
	if err := storage.UpdateForUserContext(canceledCtx, userA, taskA.ID, "canceled", ""); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled update error = %v, want context.Canceled", err)
	}
	if err := storage.DeleteForAdminContext(canceledCtx, taskA.ID); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled delete error = %v, want context.Canceled", err)
	}
}

func TestPostgresStorageTaskCRUDRollsBackWhenOutboxInsertFails(t *testing.T) {
	if os.Getenv("POSTGRES_INTEGRATION") != "1" {
		t.Skip("PostgreSQL integration test is disabled")
	}

	db := newPostgresTestDB(t)
	var err error

	ctx := context.Background()
	storage := NewPostgresStorage(db)
	userID := uuid.New()

	_, err = db.ExecContext(ctx, `
		INSERT INTO users (id, email, name)
		VALUES ($1, $2, $3)
	`, userID, userID.String()+"@crud-rollback-test.local", "CRUD Rollback Test")
	if err != nil {
		t.Fatalf("create test user: %v", err)
	}

	defer func() {
		if _, err := db.ExecContext(ctx, "DELETE FROM users WHERE id = $1", userID); err != nil {
			t.Errorf("cleanup test user: %v", err)
		}
	}()

	updateTask := &task.Task{
		UserID:      &userID,
		Name:        "crud-rollback-update",
		Description: "original description",
		Status:      task.StatusPending,
	}
	deleteTask := &task.Task{
		UserID:      &userID,
		Name:        "crud-rollback-delete",
		Description: "keep this task",
		Status:      task.StatusPending,
	}

	if err := storage.SaveForUserContext(ctx, updateTask); err != nil {
		t.Fatalf("save update test task: %v", err)
	}
	if err := storage.SaveForUserContext(ctx, deleteTask); err != nil {
		t.Fatalf("save delete test task: %v", err)
	}

	defer func() {
		for _, id := range []int64{updateTask.ID, deleteTask.ID} {
			if _, err := db.ExecContext(ctx,
				"DELETE FROM outbox_events WHERE aggregate_type = 'task' AND aggregate_id = $1", id,
			); err != nil {
				t.Errorf("cleanup outbox for task %d: %v", id, err)
			}
			if _, err := db.ExecContext(ctx, "DELETE FROM tasks WHERE id = $1", id); err != nil {
				t.Errorf("cleanup task %d: %v", id, err)
			}
		}
	}()

	_, err = db.ExecContext(ctx, `
		CREATE OR REPLACE FUNCTION test_fail_task_crud_outbox()
		RETURNS trigger AS $$
		BEGIN
			IF NEW.event_type IN ('task.updated', 'task.deleted') THEN
				RAISE EXCEPTION 'forced task CRUD outbox failure';
			END IF;
			RETURN NEW;
		END;
		$$ LANGUAGE plpgsql
	`)
	if err != nil {
		t.Fatalf("create test trigger function: %v", err)
	}
	defer func() {
		if _, err := db.ExecContext(ctx, "DROP FUNCTION IF EXISTS test_fail_task_crud_outbox()"); err != nil {
			t.Errorf("drop test trigger function: %v", err)
		}
	}()

	_, err = db.ExecContext(ctx, `
		CREATE TRIGGER test_fail_task_crud_outbox_trigger
		BEFORE INSERT ON outbox_events
		FOR EACH ROW
		EXECUTE FUNCTION test_fail_task_crud_outbox()
	`)
	if err != nil {
		t.Fatalf("create test trigger: %v", err)
	}
	defer func() {
		if _, err := db.ExecContext(ctx, `
			DROP TRIGGER IF EXISTS test_fail_task_crud_outbox_trigger ON outbox_events
		`); err != nil {
			t.Errorf("drop test trigger: %v", err)
		}
	}()

	if err := storage.UpdateForUserContext(
		ctx, userID, updateTask.ID, "should-rollback", "should also rollback",
	); err == nil {
		t.Fatal("expected update to fail when outbox insert fails")
	}

	var name, description string
	if err := db.QueryRowContext(ctx,
		"SELECT name, description FROM tasks WHERE id = $1", updateTask.ID,
	).Scan(&name, &description); err != nil {
		t.Fatalf("query task after failed update: %v", err)
	}
	if name != updateTask.Name || description != updateTask.Description {
		t.Fatalf("task changed despite failed update: name=%q description=%q", name, description)
	}

	if err := storage.DeleteForUserContext(ctx, userID, deleteTask.ID); err == nil {
		t.Fatal("expected delete to fail when outbox insert fails")
	}

	var count int
	if err := db.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM tasks WHERE id = $1", deleteTask.ID,
	).Scan(&count); err != nil {
		t.Fatalf("query task after failed delete: %v", err)
	}
	if count != 1 {
		t.Fatalf("task was deleted despite failed outbox insert: count=%d", count)
	}

	for _, id := range []int64{updateTask.ID, deleteTask.ID} {
		activities, total, err := storage.ListActivityForAdminContext(ctx, id, 20, 0)
		if err != nil {
			t.Fatalf("list activity after failed CRUD operation for task %d: %v", id, err)
		}
		if total != 1 || len(activities) != 1 {
			t.Fatalf("activity count after failed CRUD operation for task %d = %d, items = %d, want 1", id, total, len(activities))
		}
		if activities[0].Action != task.ActivityCreated {
			t.Fatalf("activity after failed CRUD operation for task %d = %q, want %q", id, activities[0].Action, task.ActivityCreated)
		}
	}
}

func newPostgresTestDB(t *testing.T, maxMigration ...int) *sql.DB {
	t.Helper()

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}

	adminDB, err := database.NewPostgresDB(cfg)
	if err != nil {
		t.Fatalf("connect to PostgreSQL: %v", err)
	}

	schema := "storage_test_" + strconv.FormatInt(time.Now().UnixNano(), 10)
	if _, err := adminDB.Exec("CREATE SCHEMA " + schema); err != nil {
		adminDB.Close()
		t.Fatalf("create test schema: %v", err)
	}

	t.Cleanup(func() {
		if _, err := adminDB.Exec(
			"DROP SCHEMA " + schema + " CASCADE",
		); err != nil {
			t.Errorf("drop test schema: %v", err)
		}
		if err := adminDB.Close(); err != nil {
			t.Errorf("close admin database connection: %v", err)
		}
	})

	db, err := database.NewPostgresDB(cfg)
	if err != nil {
		t.Fatalf("connect to test schema: %v", err)
	}
	db.SetMaxOpenConns(1)

	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("close test database connection: %v", err)
		}
	})

	if _, err := db.Exec("SET search_path TO " + schema); err != nil {
		t.Fatalf("set test schema search_path: %v", err)
	}

	migrations, err := filepath.Glob("../../migrations/*.up.sql")
	if err != nil {
		t.Fatalf("find migrations: %v", err)
	}
	migrationCount := len(migrations)
	if len(maxMigration) > 1 {
		t.Fatal("newPostgresTestDB accepts at most one migration limit")
	}
	if len(maxMigration) == 1 {
		migrationCount = maxMigration[0]
	}
	if migrationCount < 1 || migrationCount > len(migrations) {
		t.Fatalf("migration limit = %d, want between 1 and %d", migrationCount, len(migrations))
	}

	for _, migration := range migrations[:migrationCount] {
		content, err := os.ReadFile(migration)
		if err != nil {
			t.Fatalf("read migration %s: %v", migration, err)
		}
		if _, err := db.Exec(string(content)); err != nil {
			t.Fatalf("apply migration %s: %v", migration, err)
		}
	}

	return db
}

func TestPostgresStorageReorderTasksForUser(t *testing.T) {
	if os.Getenv("POSTGRES_INTEGRATION") != "1" {
		t.Skip("PostgreSQL integration test is disabled")
	}

	db := newPostgresTestDB(t)
	ctx := context.Background()
	storage := NewPostgresStorage(db)
	userID := uuid.New()

	if _, err := db.ExecContext(ctx, `
		INSERT INTO users (id, email, name)
		VALUES ($1, $2, $3)
	`, userID, fmt.Sprintf("reorder-%s@example.com", userID), "Reorder Test"); err != nil {
		t.Fatalf("create test user: %v", err)
	}

	board, err := storage.CreateBoardForUserContext(ctx, userID, "Reorder test board")
	if err != nil {
		t.Fatalf("create test board: %v", err)
	}

	tasks := make([]*task.Task, 3)
	for i := range tasks {
		tasks[i] = &task.Task{
			UserID:  &userID,
			BoardID: &board.ID,
			Name:    fmt.Sprintf("reorder-task-%d", i),
			Status:  task.StatusPending,
		}
		if err := storage.SaveForUserContext(ctx, tasks[i]); err != nil {
			t.Fatalf("save task %d: %v", i, err)
		}
	}

	processingTask := &task.Task{
		UserID:  &userID,
		BoardID: &board.ID,
		Name:    "reorder-processing-task",
		Status:  task.StatusProcessing,
	}
	if err := storage.SaveForUserContext(ctx, processingTask); err != nil {
		t.Fatalf("save processing task: %v", err)
	}

	orderedIDs := []int64{tasks[2].ID, tasks[0].ID, tasks[1].ID}
	if err := storage.ReorderTasksForUserContext(
		ctx, userID, board.ID, task.StatusPending, orderedIDs,
	); err != nil {
		t.Fatalf("reorder tasks: %v", err)
	}

	assertPositions := func(wantIDs []int64) {
		t.Helper()

		rows, err := db.QueryContext(ctx, `
			SELECT id, position
			FROM tasks
			WHERE board_id = $1 AND user_id = $2 AND status = $3
			ORDER BY position ASC, id ASC
		`, board.ID, userID, task.StatusPending)
		if err != nil {
			t.Fatalf("query task positions: %v", err)
		}
		defer rows.Close()

		var gotIDs []int64
		for rows.Next() {
			var id, position int64
			if err := rows.Scan(&id, &position); err != nil {
				t.Fatalf("scan task position: %v", err)
			}
			if position != int64(len(gotIDs)) {
				t.Errorf("task %d position = %d, want %d", id, position, len(gotIDs))
			}
			gotIDs = append(gotIDs, id)
		}
		if err := rows.Err(); err != nil {
			t.Fatalf("iterate task positions: %v", err)
		}

		if len(gotIDs) != len(wantIDs) {
			t.Fatalf("ordered task count = %d, want %d", len(gotIDs), len(wantIDs))
		}
		for i := range wantIDs {
			if gotIDs[i] != wantIDs[i] {
				t.Errorf("task at position %d = %d, want %d", i, gotIDs[i], wantIDs[i])
			}
		}
	}

	assertPositions(orderedIDs)

	var processingStatus string
	var processingPosition int64
	if err := db.QueryRowContext(ctx, `
		SELECT status, position
		FROM tasks
		WHERE id = $1 AND board_id = $2 AND user_id = $3
	`, processingTask.ID, board.ID, userID).Scan(&processingStatus, &processingPosition); err != nil {
		t.Fatalf("query processing task: %v", err)
	}
	if processingStatus != task.StatusProcessing {
		t.Errorf("processing task status = %q, want %q", processingStatus, task.StatusProcessing)
	}
	if processingPosition != 0 {
		t.Errorf("processing task position = %d, want 0", processingPosition)
	}

	invalidOrders := []struct {
		name string
		ids  []int64
	}{
		{name: "duplicate ID", ids: []int64{tasks[2].ID, tasks[2].ID, tasks[1].ID}},
		{name: "incomplete list", ids: []int64{tasks[2].ID, tasks[0].ID}},
		{name: "unknown ID", ids: []int64{tasks[2].ID, tasks[0].ID, 999999999}},
	}

	for _, test := range invalidOrders {
		t.Run(test.name, func(t *testing.T) {
			if err := storage.ReorderTasksForUserContext(
				ctx, userID, board.ID, task.StatusPending, test.ids,
			); err == nil {
				t.Fatal("expected reorder to fail")
			}
			assertPositions(orderedIDs)
		})
	}
}

func TestPostgresStorageReorderTasksRejectsForeignBoard(t *testing.T) {
	if os.Getenv("POSTGRES_INTEGRATION") != "1" {
		t.Skip("PostgreSQL integration test is disabled")
	}

	db := newPostgresTestDB(t)
	ctx := context.Background()
	storage := NewPostgresStorage(db)
	userA := uuid.New()
	userB := uuid.New()

	for i, userID := range []uuid.UUID{userA, userB} {
		if _, err := db.ExecContext(ctx, `
			INSERT INTO users (id, email, name)
			VALUES ($1, $2, $3)
		`, userID, fmt.Sprintf("reorder-foreign-%d-%s@example.com", i, userID), "Reorder Foreign Board Test"); err != nil {
			t.Fatalf("create test user %d: %v", i, err)
		}
	}

	board, err := storage.CreateBoardForUserContext(ctx, userA, "User A board")
	if err != nil {
		t.Fatalf("create user A board: %v", err)
	}

	if err := storage.ReorderTasksForUserContext(
		ctx, userB, board.ID, task.StatusPending, []int64{},
	); !errors.Is(err, task.ErrBoardNotFound) {
		t.Fatalf("reorder foreign board error = %v, want %v", err, task.ErrBoardNotFound)
	}
}
