package outbox

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/Arman9128/go-backend-engineering/internal/config"
	"github.com/Arman9128/go-backend-engineering/internal/queue"
)

// These tests break the publisher's path between PostgreSQL and Redis and
// check that no event is lost: an event stays in the outbox until it is
// both in Redis and marked published. Delivery is at least once; a
// duplicate in the stream is absorbed by the worker's idempotency store
// (see TestWorkerIdempotencyRedisPostgresIntegration).

type outboxRow struct {
	published, failed bool
	attempts          int
	lastError         sql.NullString
	due               bool
}

func readOutboxRow(t *testing.T, db *sql.DB, eventID int64) outboxRow {
	t.Helper()
	var row outboxRow
	if err := db.QueryRow(`
		SELECT published_at IS NOT NULL, failed_at IS NOT NULL, attempts, last_error, next_attempt_at <= NOW()
		FROM outbox_events WHERE id = $1
	`, eventID).Scan(&row.published, &row.failed, &row.attempts, &row.lastError, &row.due); err != nil {
		t.Fatalf("read outbox event %d: %v", eventID, err)
	}
	return row
}

// newFailureRedis connects to Redis with a stream and a channel of the
// test's own, deleted when it ends.
func newFailureRedis(t *testing.T) (*queue.RedisClient, *redis.Client, string, string) {
	t.Helper()
	if os.Getenv("POSTGRES_INTEGRATION") != "1" || os.Getenv("REDIS_INTEGRATION") != "1" {
		t.Skip("set POSTGRES_INTEGRATION=1 and REDIS_INTEGRATION=1 to run")
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	client, err := queue.NewRedisClient(cfg.RedisAddr)
	if err != nil {
		t.Fatalf("connect to Redis: %v", err)
	}
	t.Cleanup(func() { client.Close() })

	stream := fmt.Sprintf("test:outbox-failure:%d", time.Now().UnixNano())
	raw := redis.NewClient(&redis.Options{Addr: cfg.RedisAddr})
	t.Cleanup(func() {
		if err := raw.Del(context.Background(), stream).Err(); err != nil {
			t.Errorf("delete test stream: %v", err)
		}
		raw.Close()
	})
	return client, raw, stream, stream + ":status"
}

// streamEventIDs returns the event_id of every entry of the stream.
func streamEventIDs(t *testing.T, raw *redis.Client, stream string) []string {
	t.Helper()
	entries, err := raw.XRange(context.Background(), stream, "-", "+").Result()
	if err != nil {
		t.Fatalf("read stream: %v", err)
	}
	ids := make([]string, 0, len(entries))
	for _, entry := range entries {
		ids = append(ids, fmt.Sprint(entry.Values["event_id"]))
	}
	return ids
}

func TestPublisherKeepsEventsWhileRedisIsDown(t *testing.T) {
	_, raw, stream, channel := newFailureRedis(t)
	db := newOutboxTestDB(t)
	eventID := insertOutboxEvent(t, db, 7, "task.created")

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	down, err := queue.NewRedisClient(cfg.RedisAddr)
	if err != nil {
		t.Fatalf("connect to Redis: %v", err)
	}
	// A closed client fails every command, as Redis does while it is down.
	down.Close()

	publisher := NewPublisher(db, down, stream)
	if err := publisher.SetNotificationChannel(channel); err != nil {
		t.Fatal(err)
	}
	processed, err := publisher.PublishNext(context.Background())
	if !processed || err == nil {
		t.Fatalf("PublishNext with Redis down = %v, %v; want a recorded failure", processed, err)
	}
	row := readOutboxRow(t, db, eventID)
	if row.published || row.failed || row.attempts != 1 || !row.lastError.Valid || row.due {
		t.Errorf("event after the failure = %+v, want unpublished, scheduled for a retry, with the error", row)
	}

	// Redis is back once the retry is due.
	up, _, _, _ := newFailureRedis(t)
	publisher = NewPublisher(db, up, stream)
	if err := publisher.SetNotificationChannel(channel); err != nil {
		t.Fatal(err)
	}
	if processed, err := publisher.PublishNext(context.Background()); processed || err != nil {
		t.Fatalf("PublishNext before the retry is due = %v, %v; want nothing to do", processed, err)
	}
	makeDue(t, db, eventID)
	if processed, err := publisher.PublishNext(context.Background()); !processed || err != nil {
		t.Fatalf("PublishNext after Redis is back = %v, %v", processed, err)
	}
	if row := readOutboxRow(t, db, eventID); !row.published {
		t.Errorf("event after the retry = %+v, want published", row)
	}
	if got := streamEventIDs(t, raw, stream); len(got) != 1 || got[0] != fmt.Sprint(eventID) {
		t.Errorf("stream event IDs = %v, want [%d]", got, eventID)
	}
}

func TestPublisherRepublishesWhenMarkingFails(t *testing.T) {
	client, raw, stream, channel := newFailureRedis(t)
	db := newOutboxTestDB(t)
	eventID := insertOutboxEvent(t, db, 8, "task.created")

	// The event reaches Redis, but the process dies before PostgreSQL
	// records it: marking it published fails.
	for _, statement := range []string{
		`CREATE FUNCTION test_fail_mark() RETURNS trigger AS $$
		 BEGIN RAISE EXCEPTION 'injected crash before marking'; END;
		 $$ LANGUAGE plpgsql`,
		`CREATE TRIGGER test_fail_mark BEFORE UPDATE ON outbox_events
		 FOR EACH ROW WHEN (NEW.published_at IS NOT NULL) EXECUTE FUNCTION test_fail_mark()`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatalf("inject failure: %v", err)
		}
	}

	publisher := NewPublisher(db, client, stream)
	if err := publisher.SetNotificationChannel(channel); err != nil {
		t.Fatal(err)
	}
	if _, err := publisher.PublishNext(context.Background()); err == nil {
		t.Fatal("PublishNext succeeded although marking the event failed")
	}
	if row := readOutboxRow(t, db, eventID); row.published || row.failed {
		t.Errorf("event after the crash = %+v, want it still pending", row)
	}
	if got := streamEventIDs(t, raw, stream); len(got) != 1 {
		t.Fatalf("stream after the crash = %v, want the event once", got)
	}

	if _, err := db.Exec(`DROP FUNCTION test_fail_mark() CASCADE`); err != nil {
		t.Fatalf("remove failure: %v", err)
	}
	makeDue(t, db, eventID)
	if processed, err := publisher.PublishNext(context.Background()); !processed || err != nil {
		t.Fatalf("PublishNext after the restart = %v, %v", processed, err)
	}
	if row := readOutboxRow(t, db, eventID); !row.published {
		t.Errorf("event after the restart = %+v, want published", row)
	}
	// Published again rather than lost: the stream holds it twice.
	want := fmt.Sprint(eventID)
	if got := streamEventIDs(t, raw, stream); len(got) != 2 || got[0] != want || got[1] != want {
		t.Errorf("stream event IDs = %v, want [%s %s]", got, want, want)
	}
	if processed, err := publisher.PublishNext(context.Background()); processed || err != nil {
		t.Errorf("PublishNext with nothing pending = %v, %v", processed, err)
	}
}
