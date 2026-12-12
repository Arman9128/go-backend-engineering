package outbox

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/Arman9128/go-backend-engineering/internal/config"
	"github.com/Arman9128/go-backend-engineering/internal/database"
)

func publishBatch(t *testing.T, publisher *Publisher) (int, error) {
	t.Helper()
	return publisher.PublishBatch(context.Background(), DefaultBatchSize)
}

func TestPublishBatchTakesOneEventPerTaskInOrder(t *testing.T) {
	if os.Getenv("POSTGRES_INTEGRATION") != "1" {
		t.Skip("PostgreSQL integration test is disabled")
	}

	db := newOutboxTestDB(t)
	fake := &failingPublisher{failing: map[int64]bool{}}
	publisher := NewPublisher(db, fake, "tasks:events")

	// Task 1 has three events; tasks 2 to 5 have one each.
	task1 := []int64{insertOutboxEvent(t, db, 1, "task.updated")}
	others := make([]int64, 0, 4)
	for aggregateID := int64(2); aggregateID <= 5; aggregateID++ {
		others = append(others, insertOutboxEvent(t, db, aggregateID, "task.updated"))
	}
	task1 = append(task1,
		insertOutboxEvent(t, db, 1, "task.updated"),
		insertOutboxEvent(t, db, 1, "task.updated"),
	)

	// The first batch publishes every task's oldest event in one go; each
	// later batch takes task 1's next event only after the one before it.
	for i, want := range []int{5, 1, 1, 0} {
		processed, err := publishBatch(t, publisher)
		if err != nil || processed != want {
			t.Fatalf("batch %d = (%d, %v), want (%d, nil)", i+1, processed, err, want)
		}
	}

	want := append([]int64{task1[0]}, others...)
	want = append(want, task1[1], task1[2])
	assertPublishedOrder(t, fake.publishedIDs(), want...)

	for _, id := range want {
		if state := readOutboxEvent(t, db, id); !state.published || state.attempts != 0 {
			t.Fatalf("event %d state = %+v, want published on the first attempt", id, state)
		}
	}
}

func TestPublishBatchFailureDoesNotBlockTheRestOfTheBatch(t *testing.T) {
	if os.Getenv("POSTGRES_INTEGRATION") != "1" {
		t.Skip("PostgreSQL integration test is disabled")
	}

	db := newOutboxTestDB(t)
	fake := &failingPublisher{failing: map[int64]bool{}}
	publisher := NewPublisher(db, fake, "tasks:events")

	first := insertOutboxEvent(t, db, 1, "task.updated")
	failing := insertOutboxEvent(t, db, 2, "task.updated")
	last := insertOutboxEvent(t, db, 3, "task.updated")
	fake.setFailing(failing, true)

	processed, err := publishBatch(t, publisher)
	if processed != 3 || err == nil {
		t.Fatalf("PublishBatch = (%d, %v), want 3 processed and the failure reported", processed, err)
	}
	assertPublishedOrder(t, fake.publishedIDs(), first, last)

	for _, id := range []int64{first, last} {
		if state := readOutboxEvent(t, db, id); !state.published {
			t.Fatalf("event %d state = %+v, want published", id, state)
		}
	}
	state := readOutboxEvent(t, db, failing)
	if state.published || state.failed || state.attempts != 1 || !state.lastError.Valid || state.retryLaterS <= 0 {
		t.Fatalf("failed event state = %+v, want one attempt scheduled for retry", state)
	}

	// The rescheduled event is not picked again before its retry is due.
	if processed, err := publishBatch(t, publisher); processed != 0 || err != nil {
		t.Fatalf("PublishBatch after failure = (%d, %v), want (0, nil)", processed, err)
	}
}

// slowFailingPublisher fails every publication after a delay, standing in
// for a Redis that times out.
type slowFailingPublisher struct {
	delay time.Duration
}

func (p *slowFailingPublisher) fail(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(p.delay):
	}
	return errors.New("forced slow publish failure")
}

func (p *slowFailingPublisher) Publish(ctx context.Context, stream string, eventID int64, eventType string, payload []byte) (string, error) {
	return "", p.fail(ctx)
}

func (p *slowFailingPublisher) PublishNotification(ctx context.Context, channel string, eventID int64, eventType string, payload []byte) error {
	return p.fail(ctx)
}

func TestPublishBatchRetryDelayCountsFromTheFailure(t *testing.T) {
	if os.Getenv("POSTGRES_INTEGRATION") != "1" {
		t.Skip("PostgreSQL integration test is disabled")
	}

	db := newOutboxTestDB(t)
	// The publication takes longer than the first retry delay, so a retry
	// time measured from the start of the batch transaction would already
	// be due when the batch commits.
	const retryDelay = 400 * time.Millisecond
	publisher := NewPublisher(db, &slowFailingPublisher{delay: 1000 * time.Millisecond}, "tasks:events")
	if err := publisher.SetRetryPolicy(RetryPolicy{MaxAttempts: 5, BaseDelay: retryDelay, MaxDelay: time.Second}); err != nil {
		t.Fatalf("set retry policy: %v", err)
	}

	failing := insertOutboxEvent(t, db, 1, "task.updated")

	processed, err := publishBatch(t, publisher)
	if processed != 1 || err == nil {
		t.Fatalf("PublishBatch = (%d, %v), want 1 processed and the failure reported", processed, err)
	}

	state := readOutboxEvent(t, db, failing)
	if state.published || state.failed || state.attempts != 1 {
		t.Fatalf("failed event state = %+v, want one attempt scheduled for retry", state)
	}
	if state.retryLaterS <= 0 {
		t.Fatalf("failed event retry is due in %.3fs, want a future time measured from the failure", state.retryLaterS)
	}

	// The retry is not due yet, so the publisher does not try again at once.
	if processed, err := publishBatch(t, publisher); processed != 0 || err != nil {
		t.Fatalf("PublishBatch right after the failure = (%d, %v), want (0, nil)", processed, err)
	}
}

func TestListenWakesOnCommittedOutboxInsert(t *testing.T) {
	if os.Getenv("POSTGRES_INTEGRATION") != "1" {
		t.Skip("PostgreSQL integration test is disabled")
	}

	db := newOutboxTestDB(t)

	// The outbox_events channel is shared by the whole database, so inserts
	// by other tests or a running API would wake the listener too. Make the
	// test schema's trigger notify a channel of this test's own instead.
	channel := fmt.Sprintf("outbox_events_test_%d", time.Now().UnixNano())
	if _, err := db.Exec(fmt.Sprintf(`
		CREATE OR REPLACE FUNCTION notify_outbox_event() RETURNS trigger AS $$
		BEGIN
		    PERFORM pg_notify('%s', '');
		    RETURN NULL;
		END;
		$$ LANGUAGE plpgsql
	`, channel)); err != nil {
		t.Fatalf("point the outbox trigger at the test channel: %v", err)
	}

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	listenDB, err := database.NewPostgresDB(cfg)
	if err != nil {
		t.Fatalf("connect listener pool: %v", err)
	}
	defer listenDB.Close()

	ctx, cancel := context.WithCancel(context.Background())
	wake := make(chan struct{}, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		listen(ctx, listenDB, channel, wake)
	}()
	defer func() {
		cancel()
		<-done
	}()

	waitForWake := func(what string) {
		t.Helper()
		select {
		case <-wake:
		case <-time.After(5 * time.Second):
			t.Fatalf("no wakeup %s", what)
		}
	}

	// The listener signals once it listens, so events written while it
	// was not listening are picked up.
	waitForWake("after the listener connected")

	// A rolled-back insert sends no notification.
	tx, err := db.Begin()
	if err != nil {
		t.Fatalf("begin transaction: %v", err)
	}
	if _, err := tx.Exec(`
		INSERT INTO outbox_events (aggregate_type, aggregate_id, event_type, payload)
		VALUES ('task', 1, 'task.created', '{"id":1}')
	`); err != nil {
		_ = tx.Rollback()
		t.Fatalf("insert outbox event in transaction: %v", err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatalf("roll back transaction: %v", err)
	}
	select {
	case <-wake:
		t.Fatal("rolled-back insert woke the listener")
	case <-time.After(300 * time.Millisecond):
	}

	insertOutboxEvent(t, db, 1, "task.created")
	waitForWake("after a committed insert")
}
