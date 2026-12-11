package outbox

import (
	"context"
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

func TestListenWakesOnCommittedOutboxInsert(t *testing.T) {
	if os.Getenv("POSTGRES_INTEGRATION") != "1" {
		t.Skip("PostgreSQL integration test is disabled")
	}

	db := newOutboxTestDB(t)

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
		Listen(ctx, listenDB, wake)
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

	insertOutboxEvent(t, db, 1, "task.created")
	waitForWake("after a committed insert")
}
