package outbox

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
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

// notify sends the event to the browsers' Pub/Sub channel.
func (p *Publisher) notify(ctx context.Context, eventID int64, eventType string, payload []byte) error {
	if p.notifications == nil {
		return errors.New("notification publisher is not configured")
	}
	return p.notifications.PublishNotification(ctx, p.channel, eventID, eventType, payload)
}

// DefaultBatchSize is how many events PublishBatch takes at most in one
// transaction.
const DefaultBatchSize = 100

// pendingEvent is an outbox event locked for publication.
type pendingEvent struct {
	id        int64
	eventType string
	payload   []byte
	attempts  int
}

// PublishNext publishes the oldest due event. It reports whether there was
// one; a failed publication is recorded, rescheduled and returned as the
// error.
func (p *Publisher) PublishNext(ctx context.Context) (bool, error) {
	processed, err := p.PublishBatch(ctx, 1)
	return processed > 0, err
}

// PublishBatch publishes up to limit due events in one transaction, oldest
// first, and returns how many it took. One commit for the whole batch is
// what makes a busy outbox cheap: the load test saw one event per
// transaction fall behind at 100% CPU. Each failed publication is recorded
// and rescheduled on its own; the failures are returned joined.
//
// Timestamps written here use clock_timestamp(), not NOW(): NOW() is the
// start of the transaction, and a batch against a slow Redis can run longer
// than a retry delay, so a retry time measured from NOW() would already be
// due at commit.
func (p *Publisher) PublishBatch(ctx context.Context, limit int) (int, error) {
	if limit < 1 {
		return 0, errors.New("publish outbox events: limit must be positive")
	}
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("begin outbox transaction: %w", err)
	}
	defer tx.Rollback()

	// Pick the oldest events that are due. An event waiting for a retry
	// holds back the later events of the same aggregate, and so does any
	// earlier pending event: a batch takes at most one event per aggregate,
	// so each task's events are still delivered in order while other
	// aggregates keep flowing.
	rows, err := tx.QueryContext(ctx, `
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
		LIMIT $1
		FOR UPDATE SKIP LOCKED
	`, limit)
	if err != nil {
		return 0, fmt.Errorf("select outbox events: %w", err)
	}
	var events []pendingEvent
	for rows.Next() {
		var event pendingEvent
		if err := rows.Scan(&event.id, &event.eventType, &event.payload, &event.attempts); err != nil {
			rows.Close()
			return 0, fmt.Errorf("scan outbox event: %w", err)
		}
		events = append(events, event)
	}
	if err := rows.Err(); err != nil {
		return 0, fmt.Errorf("select outbox events: %w", err)
	}
	rows.Close()
	if len(events) == 0 {
		return 0, nil
	}

	var (
		published []string
		failures  []error
	)
	for _, event := range events {
		publishErr := p.publish(ctx, event)
		if publishErr == nil {
			published = append(published, strconv.FormatInt(event.id, 10))
			continue
		}
		failure, err := p.recordFailure(ctx, tx, event, publishErr)
		if err != nil {
			return 0, err
		}
		failures = append(failures, failure)
	}

	if len(published) > 0 {
		if _, err := tx.ExecContext(ctx, `
		UPDATE outbox_events
		SET published_at = clock_timestamp(),
		    last_error = NULL
		WHERE id = ANY($1::bigint[])
	`, "{"+strings.Join(published, ",")+"}"); err != nil {
			return 0, fmt.Errorf("mark outbox events as published: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit outbox batch: %w", err)
	}
	return len(events), errors.Join(failures...)
}

// publish sends one event: new tasks to the worker stream and to the
// browsers, every other change to the browsers only.
func (p *Publisher) publish(ctx context.Context, event pendingEvent) error {
	switch event.eventType {
	case "task.created":
		if _, err := p.redis.Publish(ctx, p.stream, event.id, event.eventType, event.payload); err != nil {
			return err
		}
		return p.notify(ctx, event.id, event.eventType, event.payload)
	case "task.moved", "task.updated", "task.deleted", "task.comments_changed",
		"task.archived", "task.restored",
		"board.workflow_changed", "board.labels_changed", "board.updated", "board.deleted":
		return p.notify(ctx, event.id, event.eventType, event.payload)
	default:
		return permanentError{fmt.Errorf("unsupported outbox event type %q", event.eventType)}
	}
}

// recordFailure reschedules a failed event, or gives up on it after the
// last attempt or a permanent error. It returns the failure to report, or
// an error when the failure could not be recorded. The retry delay counts
// from clock_timestamp(), the moment the failure is recorded, not from the
// start of the batch transaction.
func (p *Publisher) recordFailure(ctx context.Context, tx *sql.Tx, event pendingEvent, publishErr error) (error, error) {
	attempts := event.attempts + 1
	var permanent permanentError
	failed := errors.As(publishErr, &permanent) || attempts >= p.retry.MaxAttempts
	retryDelay := p.retry.delay(attempts)

	if _, err := tx.ExecContext(ctx, `
			UPDATE outbox_events
			SET attempts = $2,
			    last_error = $3,
			    next_attempt_at = clock_timestamp() + $4 * INTERVAL '1 millisecond',
			    failed_at = CASE WHEN $5::boolean THEN clock_timestamp() END
			WHERE id = $1
		`, event.id, attempts, publishErr.Error(), retryDelay.Milliseconds(), failed); err != nil {
		return nil, fmt.Errorf("record outbox publish failure: %w", err)
	}

	if failed {
		return fmt.Errorf("publish outbox event %d: giving up after %d attempt(s): %w",
			event.id, attempts, publishErr), nil
	}
	return fmt.Errorf("publish outbox event %d: attempt %d failed, retrying in %s: %w",
		event.id, attempts, retryDelay, publishErr), nil
}
