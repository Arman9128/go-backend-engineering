package monitoring

import (
	"context"
	"errors"
	"fmt"

	"github.com/Arman9128/go-backend-engineering/internal/queue"
)

// ErrNotFound means there is no outbox event to retry, or no dead letter,
// with the given ID.
var ErrNotFound = errors.New("job not found")

// DeadLetterManager moves dead letters back to the stream or deletes them;
// *queue.RedisClient implements it.
type DeadLetterManager interface {
	ReplayDeadLetter(ctx context.Context, deadLetterStream, stream, entryID string) (string, error)
	DiscardDeadLetter(ctx context.Context, deadLetterStream, entryID string) error
}

// RetryOutboxEvent makes an event that gave up, or is waiting for a retry,
// due now with a fresh attempt count. last_error is kept until the next
// attempt replaces or clears it.
func (m *Monitor) RetryOutboxEvent(ctx context.Context, id int64) error {
	result, err := m.db.ExecContext(ctx, `
		UPDATE outbox_events
		SET failed_at = NULL, attempts = 0, next_attempt_at = now()
		WHERE id = $1
		  AND published_at IS NULL
		  AND (failed_at IS NOT NULL OR attempts > 0)
	`, id)
	if err != nil {
		return fmt.Errorf("retry outbox event %d: %w", id, err)
	}
	updated, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("retry outbox event %d: %w", id, err)
	}
	if updated == 0 {
		return ErrNotFound
	}
	return nil
}

// RetryFailedOutboxEvents queues every event that gave up again and
// returns how many there were.
func (m *Monitor) RetryFailedOutboxEvents(ctx context.Context) (int, error) {
	result, err := m.db.ExecContext(ctx, `
		UPDATE outbox_events
		SET failed_at = NULL, attempts = 0, next_attempt_at = now()
		WHERE failed_at IS NOT NULL
	`)
	if err != nil {
		return 0, fmt.Errorf("retry failed outbox events: %w", err)
	}
	updated, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("retry failed outbox events: %w", err)
	}
	return int(updated), nil
}

// ReplayDeadLetter sends a dead letter back to the workers' stream. The
// worker's idempotency check skips it if the event was processed after all.
func (m *Monitor) ReplayDeadLetter(ctx context.Context, entryID string) error {
	manager, err := m.deadLetterManager()
	if err != nil {
		return err
	}
	if _, err := manager.ReplayDeadLetter(ctx, m.config.DeadLetterStream, m.config.Stream, entryID); err != nil {
		if errors.Is(err, queue.ErrDeadLetterNotFound) {
			return ErrNotFound
		}
		return err
	}
	return nil
}

// DiscardDeadLetter deletes a dead letter for good.
func (m *Monitor) DiscardDeadLetter(ctx context.Context, entryID string) error {
	manager, err := m.deadLetterManager()
	if err != nil {
		return err
	}
	if err := manager.DiscardDeadLetter(ctx, m.config.DeadLetterStream, entryID); err != nil {
		if errors.Is(err, queue.ErrDeadLetterNotFound) {
			return ErrNotFound
		}
		return err
	}
	return nil
}

func (m *Monitor) deadLetterManager() (DeadLetterManager, error) {
	manager, ok := m.redis.(DeadLetterManager)
	if !ok {
		return nil, errors.New("dead letters cannot be managed: Redis client does not support it")
	}
	return manager, nil
}
