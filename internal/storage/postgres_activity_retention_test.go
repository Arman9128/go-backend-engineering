package storage

import (
	"context"
	"testing"
	"time"
)

func TestPostgresStorageDeleteActivityBefore(t *testing.T) {
	f := newStorageFixture(t)
	actorID := f.createUser("retention-actor")

	insert := func(table, idColumn, action string, rows, ageDays int) {
		t.Helper()
		if _, err := f.db.ExecContext(f.ctx, `
			INSERT INTO `+table+` (`+idColumn+`, actor_id, action, details, created_at)
			SELECT 1, $1, $2, '{}', NOW() - make_interval(days => $3::int)
			FROM generate_series(1, $4::int)
		`, actorID, action, ageDays, rows); err != nil {
			t.Fatalf("insert %s rows: %v", table, err)
		}
	}
	count := func(table string) int {
		t.Helper()
		var n int
		if err := f.db.QueryRowContext(f.ctx, `SELECT COUNT(*) FROM `+table).Scan(&n); err != nil {
			t.Fatalf("count %s: %v", table, err)
		}
		return n
	}

	// More old rows than one batch holds, in both tables, next to recent
	// rows that must stay.
	insert("task_activity", "task_id", "created", ActivityCleanupBatchSize+250, 40)
	insert("task_activity", "task_id", "created", 3, 1)
	insert("board_activity", "board_id", "status_created", ActivityCleanupBatchSize+5, 31)
	insert("board_activity", "board_id", "status_created", 2, 29)
	taskBefore, boardBefore := count("task_activity"), count("board_activity")

	cutoff := time.Now().Add(-30 * 24 * time.Hour)
	result, err := f.storage.DeleteActivityBefore(f.ctx, cutoff, 0)
	if err != nil {
		t.Fatalf("delete old activity: %v", err)
	}
	if result.TaskActivity != int64(ActivityCleanupBatchSize+250) || result.BoardActivity != int64(ActivityCleanupBatchSize+5) {
		t.Errorf("deleted = %+v, want %d task and %d board rows", result, ActivityCleanupBatchSize+250, ActivityCleanupBatchSize+5)
	}
	if got := count("task_activity"); got != taskBefore-(ActivityCleanupBatchSize+250) {
		t.Errorf("task activity left = %d, want %d", got, taskBefore-(ActivityCleanupBatchSize+250))
	}
	if got := count("board_activity"); got != boardBefore-(ActivityCleanupBatchSize+5) {
		t.Errorf("board activity left = %d, want %d", got, boardBefore-(ActivityCleanupBatchSize+5))
	}

	var oldest int
	if err := f.db.QueryRowContext(f.ctx, `
		SELECT (SELECT COUNT(*) FROM task_activity WHERE created_at < $1)
		     + (SELECT COUNT(*) FROM board_activity WHERE created_at < $1)
	`, cutoff).Scan(&oldest); err != nil {
		t.Fatalf("count old rows: %v", err)
	}
	if oldest != 0 {
		t.Errorf("rows older than the cutoff left = %d, want 0", oldest)
	}

	// Nothing left to delete: a second run deletes nothing.
	result, err = f.storage.DeleteActivityBefore(f.ctx, cutoff, 0)
	if err != nil || result != (ActivityCleanupResult{}) {
		t.Fatalf("second cleanup = %+v, %v; want nothing deleted", result, err)
	}
}

func TestPostgresStorageDeleteActivityBeforeSmallBatches(t *testing.T) {
	f := newStorageFixture(t)

	if _, err := f.db.ExecContext(f.ctx, `
		INSERT INTO board_activity (board_id, action, created_at)
		SELECT 1, 'statuses_reordered', NOW() - INTERVAL '10 days' FROM generate_series(1, 7)
	`); err != nil {
		t.Fatalf("insert board activity: %v", err)
	}

	result, err := f.storage.DeleteActivityBefore(f.ctx, time.Now().Add(-24*time.Hour), 3)
	if err != nil {
		t.Fatalf("delete old activity: %v", err)
	}
	// One batch deletes at most 3 rows, so all 7 means three batches ran.
	if result.BoardActivity != 7 || result.TaskActivity != 0 {
		t.Errorf("deleted = %+v, want 7 board rows in batches of 3", result)
	}

	// An exact multiple of the batch size: the full batches go on until a
	// short (empty) one.
	if _, err := f.db.ExecContext(f.ctx, `
		INSERT INTO board_activity (board_id, action, created_at)
		SELECT 1, 'statuses_reordered', NOW() - INTERVAL '10 days' FROM generate_series(1, 6)
	`); err != nil {
		t.Fatalf("insert board activity: %v", err)
	}
	result, err = f.storage.DeleteActivityBefore(f.ctx, time.Now().Add(-24*time.Hour), 3)
	if err != nil || result.BoardActivity != 6 {
		t.Fatalf("deleted = %+v, %v; want 6 board rows", result, err)
	}
	var left int
	if err := f.db.QueryRowContext(f.ctx, `SELECT COUNT(*) FROM board_activity`).Scan(&left); err != nil || left != 0 {
		t.Fatalf("board activity left = %d, %v; want 0", left, err)
	}
}

func TestPostgresStorageDeleteActivityBeforeCanceled(t *testing.T) {
	f := newStorageFixture(t)

	ctx, cancel := context.WithCancel(f.ctx)
	cancel()
	if _, err := f.storage.DeleteActivityBefore(ctx, time.Now(), 0); err == nil {
		t.Fatal("cleanup with a canceled context error = nil, want an error")
	}
}
