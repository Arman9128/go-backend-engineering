package storage

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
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

	userID := uuid.New()
	if _, err := db.ExecContext(ctx, `
		INSERT INTO users (id, email, name) VALUES ($1, $2, 'Rollback Test')
	`, userID, userID.String()+"@rollback-test.local"); err != nil {
		t.Fatalf("create test user: %v", err)
	}

	taskData := &task.Task{
		UserID: &userID,
		Name:   "rollback-integration-test",
	}

	storage := NewPostgresStorage(db)

	err = storage.SaveForUserContext(ctx, taskData)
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
	}
	deleteTask := &task.Task{
		UserID:      &userID,
		Name:        "crud-rollback-delete",
		Description: "keep this task",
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
		ctx, userID, updateTask.ID, task.TaskEdit{Name: "should-rollback", Description: "should also rollback"},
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
	if os.Getenv("POSTGRES_INTEGRATION") != "1" {
		t.Skip("PostgreSQL integration test is disabled")
	}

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
