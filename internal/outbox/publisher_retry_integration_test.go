package outbox

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/Arman9128/go-backend-engineering/internal/config"
	"github.com/Arman9128/go-backend-engineering/internal/database"
)

// failingPublisher fails the events listed in failing and records the
// order in which the other events were published.
type failingPublisher struct {
	mu        sync.Mutex
	failing   map[int64]bool
	published []int64
}

func (p *failingPublisher) publish(eventID int64) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.failing[eventID] {
		return errors.New("forced publish failure")
	}
	p.published = append(p.published, eventID)
	return nil
}

func (p *failingPublisher) Publish(ctx context.Context, stream string, eventID int64, eventType string, payload []byte) (string, error) {
	return "0-1", p.publish(eventID)
}

func (p *failingPublisher) PublishNotification(ctx context.Context, channel string, eventID int64, eventType string, payload []byte) error {
	return p.publish(eventID)
}

func (p *failingPublisher) setFailing(eventID int64, failing bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.failing[eventID] = failing
}

func (p *failingPublisher) publishedIDs() []int64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]int64(nil), p.published...)
}

// applyOutboxMigrations applies every migration to db, whose search_path
// must point at an empty test schema.
func applyOutboxMigrations(t *testing.T, db *sql.DB) {
	t.Helper()

	migrations, err := filepath.Glob("../../migrations/*.up.sql")
	if err != nil || len(migrations) == 0 {
		t.Fatalf("find migrations: %v (found %d)", err, len(migrations))
	}
	for _, migration := range migrations {
		content, err := os.ReadFile(migration)
		if err != nil {
			t.Fatalf("read migration %s: %v", migration, err)
		}
		if _, err := db.Exec(string(content)); err != nil {
			t.Fatalf("apply migration %s: %v", migration, err)
		}
	}
}

// newOutboxTestDB returns a single-connection pool on a fresh schema with
// all migrations applied; the schema is dropped when the test ends.
func newOutboxTestDB(t *testing.T) *sql.DB {
	t.Helper()

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}

	adminDB, err := database.NewPostgresDB(cfg)
	if err != nil {
		t.Fatalf("connect to PostgreSQL: %v", err)
	}
	schema := fmt.Sprintf("outbox_retry_test_%d", time.Now().UnixNano())
	if _, err := adminDB.Exec("CREATE SCHEMA " + schema); err != nil {
		adminDB.Close()
		t.Fatalf("create test schema: %v", err)
	}
	t.Cleanup(func() {
		if _, err := adminDB.Exec("DROP SCHEMA " + schema + " CASCADE"); err != nil {
			t.Errorf("drop test schema: %v", err)
		}
		adminDB.Close()
	})

	db, err := database.NewPostgresDB(cfg)
	if err != nil {
		t.Fatalf("connect to test schema: %v", err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })

	if _, err := db.Exec("SET search_path TO " + schema); err != nil {
		t.Fatalf("set test schema search_path: %v", err)
	}
	applyOutboxMigrations(t, db)
	return db
}

func insertOutboxEvent(t *testing.T, db *sql.DB, aggregateID int64, eventType string) int64 {
	t.Helper()

	var id int64
	if err := db.QueryRow(`
		INSERT INTO outbox_events (aggregate_type, aggregate_id, event_type, payload)
		VALUES ('task', $1, $2, $3)
		RETURNING id
	`, aggregateID, eventType, fmt.Sprintf(`{"id":%d}`, aggregateID)).Scan(&id); err != nil {
		t.Fatalf("insert outbox event: %v", err)
	}
	return id
}

// makeDue moves an event's retry time into the past, standing in for the
// passage of time.
func makeDue(t *testing.T, db *sql.DB, eventID int64) {
	t.Helper()

	if _, err := db.Exec(`
		UPDATE outbox_events SET next_attempt_at = NOW() - INTERVAL '1 second' WHERE id = $1
	`, eventID); err != nil {
		t.Fatalf("make event %d due: %v", eventID, err)
	}
}

type outboxEventState struct {
	published   bool
	failed      bool
	attempts    int
	lastError   sql.NullString
	retryLaterS float64
}

func readOutboxEvent(t *testing.T, db *sql.DB, eventID int64) outboxEventState {
	t.Helper()

	var state outboxEventState
	if err := db.QueryRow(`
		SELECT published_at IS NOT NULL,
		       failed_at IS NOT NULL,
		       attempts,
		       last_error,
		       EXTRACT(EPOCH FROM next_attempt_at - NOW())
		FROM outbox_events
		WHERE id = $1
	`, eventID).Scan(&state.published, &state.failed, &state.attempts, &state.lastError, &state.retryLaterS); err != nil {
		t.Fatalf("read outbox event %d: %v", eventID, err)
	}
	return state
}

func publishNext(t *testing.T, publisher *Publisher) (bool, error) {
	t.Helper()
	return publisher.PublishNext(context.Background())
}

func TestPublisherFailedEventDoesNotBlockOtherAggregates(t *testing.T) {
	if os.Getenv("POSTGRES_INTEGRATION") != "1" {
		t.Skip("PostgreSQL integration test is disabled")
	}

	db := newOutboxTestDB(t)
	fake := &failingPublisher{failing: map[int64]bool{}}
	publisher := NewPublisher(db, fake, "tasks:events")

	// Task 1 has two events, the first of which fails; task 2 has one.
	task1First := insertOutboxEvent(t, db, 1, "task.updated")
	task1Second := insertOutboxEvent(t, db, 1, "task.deleted")
	task2 := insertOutboxEvent(t, db, 2, "task.updated")
	fake.setFailing(task1First, true)

	processed, err := publishNext(t, publisher)
	if !processed || err == nil {
		t.Fatalf("first PublishNext = (%t, %v), want a recorded failure", processed, err)
	}
	state := readOutboxEvent(t, db, task1First)
	if state.published || state.failed || state.attempts != 1 || !state.lastError.Valid {
		t.Fatalf("failed event state = %+v, want one attempt scheduled for retry", state)
	}
	if state.retryLaterS <= 0 {
		t.Fatalf("failed event retry is due in %.2fs, want a future time", state.retryLaterS)
	}

	// The failed event no longer blocks the queue: task 2 is published,
	// while task 1's second event waits for its first one.
	processed, err = publishNext(t, publisher)
	if !processed || err != nil {
		t.Fatalf("second PublishNext = (%t, %v), want a published event", processed, err)
	}
	processed, err = publishNext(t, publisher)
	if processed || err != nil {
		t.Fatalf("third PublishNext = (%t, %v), want nothing due", processed, err)
	}
	assertPublishedOrder(t, fake.publishedIDs(), task2)

	// Once the retry is due and succeeds, task 1's events follow in order.
	fake.setFailing(task1First, false)
	makeDue(t, db, task1First)
	for range 2 {
		if processed, err := publishNext(t, publisher); !processed || err != nil {
			t.Fatalf("PublishNext after retry = (%t, %v), want a published event", processed, err)
		}
	}
	assertPublishedOrder(t, fake.publishedIDs(), task2, task1First, task1Second)

	if state := readOutboxEvent(t, db, task1First); !state.published || state.lastError.Valid {
		t.Fatalf("retried event state = %+v, want published with no error", state)
	}
}

func TestPublisherGivesUpAfterMaxAttempts(t *testing.T) {
	if os.Getenv("POSTGRES_INTEGRATION") != "1" {
		t.Skip("PostgreSQL integration test is disabled")
	}

	db := newOutboxTestDB(t)
	fake := &failingPublisher{failing: map[int64]bool{}}
	publisher := NewPublisher(db, fake, "tasks:events")
	if err := publisher.SetRetryPolicy(RetryPolicy{MaxAttempts: 2, BaseDelay: time.Second, MaxDelay: time.Minute}); err != nil {
		t.Fatalf("set retry policy: %v", err)
	}

	broken := insertOutboxEvent(t, db, 1, "task.updated")
	next := insertOutboxEvent(t, db, 1, "task.deleted")
	fake.setFailing(broken, true)

	if processed, err := publishNext(t, publisher); !processed || err == nil {
		t.Fatalf("attempt 1 = (%t, %v), want a recorded failure", processed, err)
	}
	if state := readOutboxEvent(t, db, broken); state.failed {
		t.Fatalf("event failed after 1 of 2 attempts: %+v", state)
	}

	makeDue(t, db, broken)
	if processed, err := publishNext(t, publisher); !processed || err == nil {
		t.Fatalf("attempt 2 = (%t, %v), want a recorded failure", processed, err)
	}
	if state := readOutboxEvent(t, db, broken); !state.failed || state.published || state.attempts != 2 {
		t.Fatalf("event state after max attempts = %+v, want failed after 2 attempts", state)
	}

	// The failed event is never picked again, and it no longer holds back
	// the later event of the same task.
	makeDue(t, db, broken)
	if processed, err := publishNext(t, publisher); !processed || err != nil {
		t.Fatalf("PublishNext after giving up = (%t, %v), want the next event published", processed, err)
	}
	assertPublishedOrder(t, fake.publishedIDs(), next)
	if processed, err := publishNext(t, publisher); processed || err != nil {
		t.Fatalf("final PublishNext = (%t, %v), want nothing due", processed, err)
	}
}

func TestPublisherFailsUnsupportedEventImmediately(t *testing.T) {
	if os.Getenv("POSTGRES_INTEGRATION") != "1" {
		t.Skip("PostgreSQL integration test is disabled")
	}

	db := newOutboxTestDB(t)
	fake := &failingPublisher{failing: map[int64]bool{}}
	publisher := NewPublisher(db, fake, "tasks:events")

	unsupported := insertOutboxEvent(t, db, 1, "task.archived")
	valid := insertOutboxEvent(t, db, 2, "task.updated")

	if processed, err := publishNext(t, publisher); !processed || err == nil {
		t.Fatalf("PublishNext = (%t, %v), want a recorded failure", processed, err)
	}
	if state := readOutboxEvent(t, db, unsupported); !state.failed || state.attempts != 1 {
		t.Fatalf("unsupported event state = %+v, want failed after 1 attempt", state)
	}

	if processed, err := publishNext(t, publisher); !processed || err != nil {
		t.Fatalf("PublishNext = (%t, %v), want the valid event published", processed, err)
	}
	assertPublishedOrder(t, fake.publishedIDs(), valid)
}

func assertPublishedOrder(t *testing.T, got []int64, want ...int64) {
	t.Helper()

	if len(got) != len(want) {
		t.Fatalf("published events = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("published events = %v, want %v", got, want)
		}
	}
}
