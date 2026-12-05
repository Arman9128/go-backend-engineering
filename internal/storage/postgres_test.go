package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/Arman9128/go-backend-engineering/internal/config"
	"github.com/Arman9128/go-backend-engineering/internal/database"
	"github.com/Arman9128/go-backend-engineering/internal/task"
)

func TestPostgresStorageSaveAndUpdateStatus(t *testing.T) {
	if os.Getenv("POSTGRES_INTEGRATION") != "1" {
		t.Skip("PostgreSQL integration test is disabled")
	}

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}

	db, err := database.NewPostgresDB(cfg)
	if err != nil {
		t.Fatalf("connect to PostgreSQL: %v", err)
	}
	defer db.Close()

	storage := NewPostgresStorage(db)

	taskData := &task.Task{
		Name:   "integration-test-task",
		Status: task.StatusPending,
		Tags:   []string{"go", "postgres"},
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
		name      string
		status    string
		tags      []string
		createdAt sql.NullTime
	)

	err = db.QueryRowContext(
		context.Background(),
		`SELECT name, status, tags, created_at FROM tasks WHERE id = $1`,
		taskData.ID,
	).Scan(&name, &status, &tags, &createdAt)

	if err != nil {
		t.Fatalf("query saved task: %v", err)
	}

	if name != taskData.Name {
		t.Errorf("expected name %q, got %q", taskData.Name, name)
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

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}

	db, err := database.NewPostgresDB(cfg)
	if err != nil {
		t.Fatalf("connect to PostgreSQL: %v", err)
	}
	defer db.Close()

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

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}

	db, err := database.NewPostgresDB(cfg)
	if err != nil {
		t.Fatalf("connect to PostgreSQL: %v", err)
	}
	defer db.Close()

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

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}

	db, err := database.NewPostgresDB(cfg)
	if err != nil {
		t.Fatalf("connect to PostgreSQL: %v", err)
	}
	defer db.Close()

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
}

func TestPostgresStorageTaskOwnership(t *testing.T) {
	if os.Getenv("POSTGRES_INTEGRATION") != "1" {
		t.Skip("PostgreSQL integration test is disabled")
	}

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}

	db, err := database.NewPostgresDB(cfg)
	if err != nil {
		t.Fatalf("connect to PostgreSQL: %v", err)
	}
	defer db.Close()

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
		UserID: &userA,
		Name:   "ownership-test-user-a",
		Status: task.StatusPending,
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
	if _, err := storage.GetByIDForAdminContext(ctx, taskA.ID); err != nil {
		t.Fatalf("admin cannot read user task: %v", err)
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
}

func TestPostgresStorageListTasks(t *testing.T) {
	if os.Getenv("POSTGRES_INTEGRATION") != "1" {
		t.Skip("PostgreSQL integration test is disabled")
	}

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}

	db, err := database.NewPostgresDB(cfg)
	if err != nil {
		t.Fatalf("connect to PostgreSQL: %v", err)
	}
	defer db.Close()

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
		UserID: &userA,
		Name:   "list-test-user-a-1",
		Status: task.StatusPending,
		Tags:   []string{"first"},
	}
	taskA2 := &task.Task{
		UserID: &userA,
		Name:   "list-test-user-a-2",
		Status: task.StatusPending,
		Tags:   []string{"second"},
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
	}

	for taskID, found := range wantTaskIDs {
		if !found {
			t.Errorf("admin list does not contain test task %d", taskID)
		}
	}
}
