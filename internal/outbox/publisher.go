package outbox

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

type EventPublisher interface {
	Publish(
		ctx context.Context,
		stream string,
		eventID int64,
		eventType string,
		payload []byte,
	) (string, error)
}

type NotificationPublisher interface {
	PublishNotification(
		ctx context.Context,
		channel string,
		eventID int64,
		eventType string,
		payload []byte,
	) error
}

// RetryPolicy controls how failed publications are retried. Attempt n
// waits BaseDelay * 2^(n-1), capped at MaxDelay; after MaxAttempts failed
// attempts the event is marked failed and no longer retried.
type RetryPolicy struct {
	MaxAttempts int
	BaseDelay   time.Duration
	MaxDelay    time.Duration
}

// DefaultRetryPolicy retries for about an hour before giving up, which
// covers a typical Redis restart or network outage.
func DefaultRetryPolicy() RetryPolicy {
	return RetryPolicy{
		MaxAttempts: 20,
		BaseDelay:   time.Second,
		MaxDelay:    5 * time.Minute,
	}
}

func (p RetryPolicy) validate() error {
	if p.MaxAttempts < 1 {
		return errors.New("retry policy: max attempts must be positive")
	}
	if p.BaseDelay <= 0 || p.MaxDelay < p.BaseDelay {
		return errors.New("retry policy: delays must be positive and max delay must not be below base delay")
	}
	return nil
}

// delay returns the wait before the next attempt after the given number of
// failed attempts.
func (p RetryPolicy) delay(failedAttempts int) time.Duration {
	delay := p.BaseDelay
	for i := 1; i < failedAttempts; i++ {
		if delay >= p.MaxDelay/2 {
			return p.MaxDelay
		}
		delay *= 2
	}
	return min(delay, p.MaxDelay)
}

// permanentError marks a publication failure that retrying cannot fix.
type permanentError struct {
	err error
}

func (e permanentError) Error() string { return e.err.Error() }
func (e permanentError) Unwrap() error { return e.err }

// NotificationChannel is the Redis Pub/Sub channel that carries events to
// the API's WebSocket hub, unless SetNotificationChannel names another.
const NotificationChannel = "tasks:status"

type Publisher struct {
	db            *sql.DB
	redis         EventPublisher
	notifications NotificationPublisher
	channel       string
	stream        string
	retry         RetryPolicy
}

func NewPublisher(
	db *sql.DB,
	redis EventPublisher,
	stream string,
) *Publisher {
	notifications, _ := redis.(NotificationPublisher)

	return &Publisher{
		db:            db,
		redis:         redis,
		notifications: notifications,
		channel:       NotificationChannel,
		stream:        stream,
		retry:         DefaultRetryPolicy(),
	}
}

// SetNotificationChannel changes the Pub/Sub channel for notifications, so
// that tests sharing a Redis server do not reach a running API.
func (p *Publisher) SetNotificationChannel(channel string) error {
	if channel == "" {
		return errors.New("notification channel is empty")
	}
	p.channel = channel
	return nil
}

func (p *Publisher) SetRetryPolicy(policy RetryPolicy) error {
	if err := policy.validate(); err != nil {
		return err
	}
	p.retry = policy
	return nil
}

func (p *Publisher) PublishNext(ctx context.Context) (bool, error) {
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("begin outbox transaction: %w", err)
	}
	defer tx.Rollback()

	var (
		eventID   int64
		eventType string
		payload   []byte
		attempts  int
	)

	// Pick the oldest event that is due. An event waiting for a retry holds
	// back the later events of the same aggregate, so each task's events
	// are still delivered in order, while other aggregates keep flowing.
	err = tx.QueryRowContext(ctx, `
		SELECT id, event_type, payload, attempts
		FROM outbox_events AS e
		WHERE e.published_at IS NULL
		  AND e.failed_at IS NULL
		  AND e.next_attempt_at <= NOW()
		  AND NOT EXISTS (
		      SELECT 1
		      FROM outbox_events AS earlier
		      WHERE earlier.aggregate_type = e.aggregate_type
		        AND earlier.aggregate_id = e.aggregate_id
		        AND earlier.id < e.id
		        AND earlier.published_at IS NULL
		        AND earlier.failed_at IS NULL
		  )
		ORDER BY e.id
		LIMIT 1
		FOR UPDATE SKIP LOCKED
	`).Scan(&eventID, &eventType, &payload, &attempts)

	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("select outbox event: %w", err)
	}

	var publishErr error

	switch eventType {
	case "task.created":
		_, publishErr = p.redis.Publish(
			ctx,
			p.stream,
			eventID,
			eventType,
			payload,
		)
		if publishErr == nil {
			if p.notifications == nil {
				publishErr = errors.New("notification publisher is not configured")
			} else {
				publishErr = p.notifications.PublishNotification(
					ctx,
					p.channel,
					eventID,
					eventType,
					payload,
				)
			}
		}
	case "task.moved", "task.updated", "task.deleted", "task.comments_changed",
		"board.workflow_changed", "board.labels_changed", "board.updated", "board.deleted":
		if p.notifications == nil {
			publishErr = errors.New("notification publisher is not configured")
		} else {
			publishErr = p.notifications.PublishNotification(
				ctx,
				p.channel,
				eventID,
				eventType,
				payload,
			)
		}
	default:
		publishErr = permanentError{fmt.Errorf("unsupported outbox event type %q", eventType)}
	}

	if publishErr != nil {
		attempts++
		var permanent permanentError
		failed := errors.As(publishErr, &permanent) || attempts >= p.retry.MaxAttempts
		retryDelay := p.retry.delay(attempts)

		_, err = tx.ExecContext(ctx, `
			UPDATE outbox_events
			SET attempts = $2,
			    last_error = $3,
			    next_attempt_at = NOW() + $4 * INTERVAL '1 millisecond',
			    failed_at = CASE WHEN $5::boolean THEN NOW() END
			WHERE id = $1
		`, eventID, attempts, publishErr.Error(), retryDelay.Milliseconds(), failed)

		if err != nil {
			return false, fmt.Errorf(
				"record outbox publish failure: %w",
				err,
			)
		}

		if err := tx.Commit(); err != nil {
			return false, fmt.Errorf(
				"commit outbox publish failure: %w",
				err,
			)
		}

		if failed {
			return true, fmt.Errorf(
				"publish outbox event %d: giving up after %d attempt(s): %w",
				eventID,
				attempts,
				publishErr,
			)
		}
		return true, fmt.Errorf(
			"publish outbox event %d: attempt %d failed, retrying in %s: %w",
			eventID,
			attempts,
			retryDelay,
			publishErr,
		)
	}

	_, err = tx.ExecContext(ctx, `
		UPDATE outbox_events
		SET published_at = NOW(),
		    last_error = NULL
		WHERE id = $1
	`, eventID)

	if err != nil {
		return false, fmt.Errorf("mark outbox event as published: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("commit published outbox event: %w", err)
	}

	return true, nil
}
