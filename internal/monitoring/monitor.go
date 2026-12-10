// Package monitoring reports the state of the background job pipeline:
// the transactional outbox in PostgreSQL, the Redis stream the publisher
// writes to, and the worker pool that consumes it.
package monitoring

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/Arman9128/go-backend-engineering/internal/queue"
)

// recentFailureLimit bounds the failed and retrying outbox events and the
// dead letters a snapshot lists.
const recentFailureLimit = 20

// StreamInspector reads Redis stream statistics; *queue.RedisClient
// implements it.
type StreamInspector interface {
	StreamStats(ctx context.Context, stream, group string) (queue.StreamStats, error)
	RecentDeadLetters(ctx context.Context, stream string, count int64) (int64, []queue.DeadLetter, error)
}

// Config names what the monitor watches.
type Config struct {
	Stream           string
	Group            string
	DeadLetterStream string
	// WorkerCount is the number of workers the pool was started with.
	WorkerCount int
}

// Monitor builds snapshots of the job pipeline.
type Monitor struct {
	db     *sql.DB
	redis  StreamInspector
	config Config
}

func NewMonitor(db *sql.DB, redis StreamInspector, config Config) *Monitor {
	return &Monitor{db: db, redis: redis, config: config}
}

// Snapshot is the pipeline's state at one moment. The PostgreSQL figures
// come from one transaction snapshot; the Redis figures are read right
// after, so the two can differ by the events handled in between.
type Snapshot struct {
	GeneratedAt time.Time
	Outbox      OutboxStats
	Processing  ProcessingStats
	// Hourly counts the events created in each of the last 24 hours,
	// oldest first; the last hour is the current, partial one.
	Hourly []HourCount
	// ByType counts the events created in the last 24 hours by type,
	// most frequent first.
	ByType []TypeCount
	// Failures lists the newest outbox events that gave up or are waiting
	// for a retry, newest first.
	Failures []OutboxFailure

	Stream StreamStats

	DeadLetterStream string
	DeadLetterCount  int64
	DeadLetters      []queue.DeadLetter

	WorkerCount int
}

// StreamStats is the Redis part of a snapshot. Error is set, and the rest
// is empty, when Redis could not be read; the PostgreSQL figures are still
// reported.
type StreamStats struct {
	queue.StreamStats
	Error string
}

type OutboxStats struct {
	// Pending events wait for publication, including those due for a
	// retry; Retrying is the part that has failed at least once.
	Pending  int
	Retrying int
	// Failed events exhausted their retries and are no longer published.
	Failed int
	// OldestPendingAt is when the oldest pending event was created.
	OldestPendingAt *time.Time
	// PublishedLastHour counts events published in the last hour, and the
	// latencies are percentiles of their time from creation to publication.
	PublishedLastHour int
	PublishLatencyP50 *time.Duration
	PublishLatencyP95 *time.Duration
}

type ProcessingStats struct {
	// InProgress events are being processed by a worker; Stale ones have
	// a lease that ran out, which means a worker stopped while holding them.
	InProgress int
	Stale      int
	// ProcessedLastHour counts events the workers completed in the last
	// hour; the latencies measure from the event's creation to completion.
	ProcessedLastHour int
	EndToEndP50       *time.Duration
	EndToEndP95       *time.Duration
}

type HourCount struct {
	Hour      time.Time
	Created   int
	Published int
}

type TypeCount struct {
	EventType string
	Count     int
}

type OutboxFailure struct {
	ID            int64
	AggregateType string
	AggregateID   int64
	EventType     string
	Attempts      int
	LastError     string
	CreatedAt     time.Time
	NextAttemptAt *time.Time
	FailedAt      *time.Time
}

// Snapshot reads the pipeline's current state.
func (m *Monitor) Snapshot(ctx context.Context) (Snapshot, error) {
	snapshot := Snapshot{
		GeneratedAt:      time.Now().UTC(),
		Hourly:           []HourCount{},
		ByType:           []TypeCount{},
		Failures:         []OutboxFailure{},
		DeadLetterStream: m.config.DeadLetterStream,
		DeadLetters:      []queue.DeadLetter{},
		WorkerCount:      m.config.WorkerCount,
	}

	if err := m.readDatabase(ctx, &snapshot); err != nil {
		return Snapshot{}, err
	}

	// Redis being down is a state to show, not a reason to hide the rest.
	stream, err := m.redis.StreamStats(ctx, m.config.Stream, m.config.Group)
	if err != nil {
		snapshot.Stream = StreamStats{
			StreamStats: queue.StreamStats{Stream: m.config.Stream, Group: m.config.Group, Lag: -1, Consumers: []queue.ConsumerStats{}},
			Error:       err.Error(),
		}
	} else {
		snapshot.Stream = StreamStats{StreamStats: stream}
	}
	if err == nil {
		count, letters, deadErr := m.redis.RecentDeadLetters(ctx, m.config.DeadLetterStream, recentFailureLimit)
		if deadErr != nil {
			snapshot.Stream.Error = deadErr.Error()
		} else {
			snapshot.DeadLetterCount = count
			snapshot.DeadLetters = letters
		}
	}

	return snapshot, nil
}

// recentEvents selects the outbox events created in the last 24 hours. Ids
// grow with creation time, so it finds the newest older event by walking
// the primary key backwards, and takes the ids after it: this reads only
// the last day's rows, without an index on created_at. Transactions that
// commit out of order can shift the boundary by an event or two.
const recentEvents = `
	WITH boundary AS (
		SELECT COALESCE((
			SELECT id FROM outbox_events
			WHERE created_at < now() - INTERVAL '24 hours'
			ORDER BY id DESC
			LIMIT 1
		), 0) AS id
	), recent AS (
		SELECT o.* FROM outbox_events o, boundary
		WHERE o.id > boundary.id AND o.created_at >= now() - INTERVAL '24 hours'
	)
`

func (m *Monitor) readDatabase(ctx context.Context, snapshot *Snapshot) (err error) {
	tx, err := m.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return fmt.Errorf("begin monitoring transaction: %w", err)
	}
	defer func() {
		if rollbackErr := tx.Rollback(); rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
			err = errors.Join(err, fmt.Errorf("roll back monitoring transaction: %w", rollbackErr))
		}
	}()

	outbox := &snapshot.Outbox
	if err := tx.QueryRowContext(ctx, `
		SELECT COUNT(*), COUNT(*) FILTER (WHERE attempts > 0), MIN(created_at)
		FROM outbox_events
		WHERE published_at IS NULL AND failed_at IS NULL
	`).Scan(&outbox.Pending, &outbox.Retrying, &outbox.OldestPendingAt); err != nil {
		return fmt.Errorf("count pending outbox events: %w", err)
	}
	if err := tx.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM outbox_events WHERE failed_at IS NOT NULL
	`).Scan(&outbox.Failed); err != nil {
		return fmt.Errorf("count failed outbox events: %w", err)
	}

	var publishP50, publishP95 sql.NullFloat64
	if err := tx.QueryRowContext(ctx, recentEvents+`
		SELECT COUNT(*),
		       percentile_cont(0.5) WITHIN GROUP (ORDER BY EXTRACT(EPOCH FROM published_at - created_at)),
		       percentile_cont(0.95) WITHIN GROUP (ORDER BY EXTRACT(EPOCH FROM published_at - created_at))
		FROM recent
		WHERE published_at >= now() - INTERVAL '1 hour'
	`).Scan(&outbox.PublishedLastHour, &publishP50, &publishP95); err != nil {
		return fmt.Errorf("measure outbox publication: %w", err)
	}
	outbox.PublishLatencyP50 = seconds(publishP50)
	outbox.PublishLatencyP95 = seconds(publishP95)

	processing := &snapshot.Processing
	if err := tx.QueryRowContext(ctx, `
		SELECT COUNT(*), COUNT(*) FILTER (WHERE locked_until < now())
		FROM processed_events
		WHERE status = 'processing'
	`).Scan(&processing.InProgress, &processing.Stale); err != nil {
		return fmt.Errorf("count events in processing: %w", err)
	}

	var endToEndP50, endToEndP95 sql.NullFloat64
	if err := tx.QueryRowContext(ctx, recentEvents+`
		SELECT COUNT(*),
		       percentile_cont(0.5) WITHIN GROUP (ORDER BY EXTRACT(EPOCH FROM p.processed_at - r.created_at)),
		       percentile_cont(0.95) WITHIN GROUP (ORDER BY EXTRACT(EPOCH FROM p.processed_at - r.created_at))
		FROM recent r
		JOIN processed_events p ON p.event_id = r.id
		WHERE p.status = 'completed' AND p.processed_at >= now() - INTERVAL '1 hour'
	`).Scan(&processing.ProcessedLastHour, &endToEndP50, &endToEndP95); err != nil {
		return fmt.Errorf("measure event processing: %w", err)
	}
	processing.EndToEndP50 = seconds(endToEndP50)
	processing.EndToEndP95 = seconds(endToEndP95)

	if err := eachRow(ctx, tx, recentEvents+`
		SELECT hour,
		       COUNT(r.id),
		       COUNT(r.id) FILTER (WHERE r.published_at IS NOT NULL)
		FROM generate_series(
			date_trunc('hour', now()) - INTERVAL '23 hours',
			date_trunc('hour', now()),
			INTERVAL '1 hour'
		) AS hour
		LEFT JOIN recent r ON r.created_at >= hour AND r.created_at < hour + INTERVAL '1 hour'
		GROUP BY hour
		ORDER BY hour
	`, func(rows *sql.Rows) error {
		var item HourCount
		if err := rows.Scan(&item.Hour, &item.Created, &item.Published); err != nil {
			return err
		}
		item.Hour = item.Hour.UTC()
		snapshot.Hourly = append(snapshot.Hourly, item)
		return nil
	}); err != nil {
		return fmt.Errorf("count events by hour: %w", err)
	}

	if err := eachRow(ctx, tx, recentEvents+`
		SELECT event_type, COUNT(*)
		FROM recent
		GROUP BY event_type
		ORDER BY COUNT(*) DESC, event_type
	`, func(rows *sql.Rows) error {
		var item TypeCount
		if err := rows.Scan(&item.EventType, &item.Count); err != nil {
			return err
		}
		snapshot.ByType = append(snapshot.ByType, item)
		return nil
	}); err != nil {
		return fmt.Errorf("count events by type: %w", err)
	}

	// Two index scans, one per partial index, merged by id.
	if err := eachRow(ctx, tx, `
		SELECT * FROM (
			(SELECT id, aggregate_type, aggregate_id, event_type, attempts,
			        COALESCE(last_error, ''), created_at, NULL::timestamptz, failed_at
			 FROM outbox_events
			 WHERE failed_at IS NOT NULL
			 ORDER BY id DESC
			 LIMIT $1)
			UNION ALL
			(SELECT id, aggregate_type, aggregate_id, event_type, attempts,
			        COALESCE(last_error, ''), created_at, next_attempt_at, NULL::timestamptz
			 FROM outbox_events
			 WHERE published_at IS NULL AND failed_at IS NULL AND attempts > 0
			 ORDER BY id DESC
			 LIMIT $1)
		) failures
		ORDER BY id DESC
		LIMIT $1
	`, func(rows *sql.Rows) error {
		var item OutboxFailure
		if err := rows.Scan(&item.ID, &item.AggregateType, &item.AggregateID, &item.EventType,
			&item.Attempts, &item.LastError, &item.CreatedAt, &item.NextAttemptAt, &item.FailedAt); err != nil {
			return err
		}
		snapshot.Failures = append(snapshot.Failures, item)
		return nil
	}, recentFailureLimit); err != nil {
		return fmt.Errorf("list outbox failures: %w", err)
	}

	return nil
}

func eachRow(ctx context.Context, tx *sql.Tx, query string, scan func(*sql.Rows) error, args ...any) error {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := scan(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

func seconds(value sql.NullFloat64) *time.Duration {
	if !value.Valid {
		return nil
	}
	duration := time.Duration(value.Float64 * float64(time.Second))
	return &duration
}
