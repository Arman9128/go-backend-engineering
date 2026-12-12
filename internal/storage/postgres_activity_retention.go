package storage

import (
	"context"
	"fmt"
	"time"
)

// ActivityCleanupBatchSize is how many history rows one cleanup statement
// deletes. Each batch is its own short statement, so the cleanup never
// holds locks on many rows at once.
const ActivityCleanupBatchSize = 1000

// activityTables are the history tables the retention cleanup trims.
var activityTables = []string{"task_activity", "board_activity"}

// ActivityCleanupResult counts the history rows a cleanup deleted.
type ActivityCleanupResult struct {
	TaskActivity  int64
	BoardActivity int64
}

// DeleteActivityBefore deletes task and board activity created before
// cutoff, oldest first, batchSize rows per statement, until a batch deletes
// fewer than batchSize rows. Several API instances may run it at once. A
// non-positive batchSize means ActivityCleanupBatchSize. On error it returns
// what was deleted so far.
func (s *PostgresStorage) DeleteActivityBefore(
	ctx context.Context,
	cutoff time.Time,
	batchSize int,
) (ActivityCleanupResult, error) {
	if batchSize <= 0 {
		batchSize = ActivityCleanupBatchSize
	}

	var result ActivityCleanupResult
	for _, table := range activityTables {
		deleted, err := s.deleteActivityBatches(ctx, table, cutoff, batchSize)
		switch table {
		case "task_activity":
			result.TaskActivity = deleted
		case "board_activity":
			result.BoardActivity = deleted
		}
		if err != nil {
			return result, err
		}
	}
	return result, nil
}

func (s *PostgresStorage) deleteActivityBatches(
	ctx context.Context,
	table string,
	cutoff time.Time,
	batchSize int,
) (int64, error) {
	// table comes from activityTables, never from input. Each batch locks
	// the oldest rows it can get and skips rows another API instance is
	// already deleting, so concurrent cleanups neither wait for nor
	// deadlock with each other.
	query := `
		DELETE FROM ` + table + `
		WHERE id IN (
		    SELECT id FROM ` + table + `
		    WHERE created_at < $1
		    ORDER BY created_at, id
		    LIMIT $2
		    FOR UPDATE SKIP LOCKED
		)
	`

	var total int64
	for {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		result, err := s.db.ExecContext(ctx, query, cutoff, batchSize)
		if err != nil {
			return total, fmt.Errorf("delete old rows from %s: %w", table, err)
		}
		deleted, err := result.RowsAffected()
		if err != nil {
			return total, fmt.Errorf("count deleted rows of %s: %w", table, err)
		}
		total += deleted
		// A short batch means no old rows were left, or the rest are being
		// deleted by another instance.
		if deleted < int64(batchSize) {
			return total, nil
		}
	}
}
