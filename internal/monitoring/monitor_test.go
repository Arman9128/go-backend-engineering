package monitoring

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/Arman9128/go-backend-engineering/internal/config"
	"github.com/Arman9128/go-backend-engineering/internal/database"
	"github.com/Arman9128/go-backend-engineering/internal/queue"
)

type fakeInspector struct {
	stats   queue.StreamStats
	letters []queue.DeadLetter
	err     error
}

func (f fakeInspector) StreamStats(context.Context, string, string) (queue.StreamStats, error) {
	return f.stats, f.err
}

func (f fakeInspector) RecentDeadLetters(context.Context, string, int64) (int64, []queue.DeadLetter, error) {
	return int64(len(f.letters)), f.letters, f.err
}

func newTestDB(t *testing.T) *sql.DB {
	t.Helper()
	if os.Getenv("POSTGRES_INTEGRATION") != "1" {
		t.Skip("set POSTGRES_INTEGRATION=1 to run PostgreSQL integration tests")
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	adminDB, err := database.NewPostgresDB(cfg)
	if err != nil {
		t.Fatalf("connect to PostgreSQL: %v", err)
	}
	schema := "monitoring_test_" + strconv.FormatInt(time.Now().UnixNano(), 10)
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
		t.Fatalf("set search_path: %v", err)
	}

	migrations, err := filepath.Glob("../../migrations/*.up.sql")
	if err != nil {
		t.Fatalf("find migrations: %v", err)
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
	return db
}

// insertEvent adds an outbox event created age ago and returns its id.
func insertEvent(t *testing.T, db *sql.DB, eventType string, age time.Duration, state string) int64 {
	t.Helper()
	var id int64
	query := `
		INSERT INTO outbox_events (aggregate_type, aggregate_id, event_type, payload, created_at)
		VALUES ('task', 1, $1, '{}', now() - $2 * INTERVAL '1 second')
		RETURNING id`
	if err := db.QueryRow(query, eventType, age.Seconds()).Scan(&id); err != nil {
		t.Fatalf("insert outbox event: %v", err)
	}
	var update string
	switch state {
	case "published":
		update = `UPDATE outbox_events SET published_at = created_at + INTERVAL '2 seconds' WHERE id = $1`
	case "retrying":
		update = `UPDATE outbox_events SET attempts = 2, last_error = 'redis down', next_attempt_at = now() + INTERVAL '1 minute' WHERE id = $1`
	case "failed":
		update = `UPDATE outbox_events SET attempts = 10, last_error = 'gave up', failed_at = now() WHERE id = $1`
	case "pending":
		return id
	default:
		t.Fatalf("unknown state %q", state)
	}
	if _, err := db.Exec(update, id); err != nil {
		t.Fatalf("set event state: %v", err)
	}
	return id
}

func TestMonitorSnapshot(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()

	// Two days old: outside every 24-hour figure but still failed.
	oldFailed := insertEvent(t, db, "task.created", 48*time.Hour, "failed")
	insertEvent(t, db, "task.created", 30*time.Hour, "published")
	published := insertEvent(t, db, "task.created", 10*time.Minute, "published")
	insertEvent(t, db, "task.updated", 5*time.Minute, "published")
	insertEvent(t, db, "task.updated", 3*time.Hour, "published")
	retrying := insertEvent(t, db, "task.moved", time.Minute, "retrying")
	insertEvent(t, db, "task.created", 30*time.Second, "pending")

	if _, err := db.Exec(`
		INSERT INTO processed_events (event_id, status, attempts, processed_at)
		VALUES ($1, 'completed', 1, (SELECT created_at + INTERVAL '3 seconds' FROM outbox_events WHERE id = $1))
	`, published); err != nil {
		t.Fatalf("insert processed event: %v", err)
	}
	if _, err := db.Exec(`
		INSERT INTO processed_events (event_id, status, lock_token, locked_until)
		VALUES ($1, 'processing', gen_random_uuid(), now() - INTERVAL '1 minute'),
		       ($2, 'processing', gen_random_uuid(), now() + INTERVAL '1 minute')
	`, retrying, oldFailed); err != nil {
		t.Fatalf("insert processing events: %v", err)
	}

	monitor := NewMonitor(db, fakeInspector{
		stats:   queue.StreamStats{Stream: "s", Group: "g", GroupExists: true, Length: 7, Pending: 1, Lag: 0},
		letters: []queue.DeadLetter{{ID: "1-0", EventID: 9, EventType: "task.created", Reason: "boom"}},
	}, Config{Stream: "s", Group: "g", DeadLetterStream: "s:dead", WorkerCount: 4})

	snapshot, err := monitor.Snapshot(ctx)
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}

	outbox := snapshot.Outbox
	if outbox.Pending != 2 || outbox.Retrying != 1 || outbox.Failed != 1 {
		t.Errorf("outbox = pending %d retrying %d failed %d, want 2 1 1", outbox.Pending, outbox.Retrying, outbox.Failed)
	}
	if outbox.OldestPendingAt == nil || time.Since(*outbox.OldestPendingAt) < 50*time.Second {
		t.Errorf("oldest pending = %v, want about a minute ago", outbox.OldestPendingAt)
	}
	if outbox.PublishedLastHour != 2 || outbox.PublishLatencyP50 == nil || *outbox.PublishLatencyP50 != 2*time.Second {
		t.Errorf("publication = %d, p50 %v; want 2, 2s", outbox.PublishedLastHour, outbox.PublishLatencyP50)
	}

	processing := snapshot.Processing
	if processing.InProgress != 2 || processing.Stale != 1 {
		t.Errorf("processing = %d in progress, %d stale; want 2, 1", processing.InProgress, processing.Stale)
	}
	if processing.ProcessedLastHour != 1 || processing.EndToEndP95 == nil || *processing.EndToEndP95 != 3*time.Second {
		t.Errorf("processed = %d, p95 %v; want 1, 3s", processing.ProcessedLastHour, processing.EndToEndP95)
	}

	if len(snapshot.Hourly) != 24 {
		t.Fatalf("hourly buckets = %d, want 24", len(snapshot.Hourly))
	}
	created, publishedInHours := 0, 0
	for _, hour := range snapshot.Hourly {
		created += hour.Created
		publishedInHours += hour.Published
	}
	if created != 5 || publishedInHours != 3 {
		t.Errorf("hourly totals = %d created, %d published; want 5, 3", created, publishedInHours)
	}

	wantTypes := []TypeCount{{"task.created", 2}, {"task.updated", 2}, {"task.moved", 1}}
	if len(snapshot.ByType) != len(wantTypes) {
		t.Fatalf("by type = %+v, want %+v", snapshot.ByType, wantTypes)
	}
	for i, want := range wantTypes {
		if snapshot.ByType[i] != want {
			t.Errorf("by type[%d] = %+v, want %+v", i, snapshot.ByType[i], want)
		}
	}

	if len(snapshot.Failures) != 2 || snapshot.Failures[0].ID != retrying || snapshot.Failures[1].ID != oldFailed {
		t.Fatalf("failures = %+v, want retrying then failed", snapshot.Failures)
	}
	if snapshot.Failures[0].NextAttemptAt == nil || snapshot.Failures[0].FailedAt != nil ||
		snapshot.Failures[1].FailedAt == nil || snapshot.Failures[1].LastError != "gave up" {
		t.Errorf("failure details = %+v", snapshot.Failures)
	}

	if snapshot.Stream.Length != 7 || snapshot.Stream.Error != "" || snapshot.DeadLetterCount != 1 || snapshot.WorkerCount != 4 {
		t.Errorf("stream part = %+v, dead letters %d", snapshot.Stream, snapshot.DeadLetterCount)
	}
}

func TestMonitorSnapshotWithoutRedis(t *testing.T) {
	db := newTestDB(t)
	monitor := NewMonitor(db, fakeInspector{err: errors.New("connection refused")},
		Config{Stream: "s", Group: "g", DeadLetterStream: "s:dead", WorkerCount: 2})

	snapshot, err := monitor.Snapshot(context.Background())
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if snapshot.Stream.Error == "" || snapshot.Stream.Stream != "s" || snapshot.Stream.Consumers == nil {
		t.Errorf("stream = %+v, want the error reported", snapshot.Stream)
	}
	if len(snapshot.Hourly) != 24 || snapshot.Outbox.Pending != 0 {
		t.Errorf("database part missing: %+v", snapshot)
	}
}

type fakeDeadLetters struct {
	fakeInspector
	replayed  []string
	discarded []string
	missing   bool
}

func (f *fakeDeadLetters) ReplayDeadLetter(_ context.Context, dead, stream, id string) (string, error) {
	if f.missing {
		return "", queue.ErrDeadLetterNotFound
	}
	f.replayed = append(f.replayed, dead+">"+stream+":"+id)
	return "9-0", nil
}

func (f *fakeDeadLetters) DiscardDeadLetter(_ context.Context, dead, id string) error {
	if f.missing {
		return queue.ErrDeadLetterNotFound
	}
	f.discarded = append(f.discarded, dead+":"+id)
	return nil
}

func TestMonitorRetryOutboxEvents(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	monitor := NewMonitor(db, fakeInspector{}, Config{Stream: "s", Group: "g", DeadLetterStream: "s:dead"})

	failed := insertEvent(t, db, "task.created", time.Hour, "failed")
	otherFailed := insertEvent(t, db, "task.created", time.Hour, "failed")
	retrying := insertEvent(t, db, "task.moved", time.Minute, "retrying")
	published := insertEvent(t, db, "task.created", time.Minute, "published")
	pending := insertEvent(t, db, "task.created", time.Second, "pending")

	state := func(id int64) (attempts int, failedAt sql.NullTime, due bool) {
		t.Helper()
		if err := db.QueryRow(`
			SELECT attempts, failed_at, next_attempt_at <= now() FROM outbox_events WHERE id = $1
		`, id).Scan(&attempts, &failedAt, &due); err != nil {
			t.Fatalf("read event %d: %v", id, err)
		}
		return
	}

	for _, id := range []int64{failed, retrying} {
		if err := monitor.RetryOutboxEvent(ctx, id); err != nil {
			t.Fatalf("retry %d: %v", id, err)
		}
		if attempts, failedAt, due := state(id); attempts != 0 || failedAt.Valid || !due {
			t.Errorf("event %d after retry: attempts %d, failed %v, due %v", id, attempts, failedAt.Valid, due)
		}
	}

	// Published, never-failed and unknown events have nothing to retry.
	for _, id := range []int64{published, pending, 999999} {
		if err := monitor.RetryOutboxEvent(ctx, id); !errors.Is(err, ErrNotFound) {
			t.Errorf("retry %d error = %v, want ErrNotFound", id, err)
		}
	}

	count, err := monitor.RetryFailedOutboxEvents(ctx)
	if err != nil || count != 1 {
		t.Fatalf("retry all failed = %d, %v; want 1", count, err)
	}
	if _, failedAt, _ := state(otherFailed); failedAt.Valid {
		t.Error("failed event still failed after retrying all")
	}
}

func TestMonitorDeadLetterActions(t *testing.T) {
	redis := &fakeDeadLetters{}
	monitor := NewMonitor(nil, redis, Config{Stream: "s", Group: "g", DeadLetterStream: "s:dead"})
	ctx := context.Background()

	if err := monitor.ReplayDeadLetter(ctx, "1-0"); err != nil {
		t.Fatalf("replay: %v", err)
	}
	if err := monitor.DiscardDeadLetter(ctx, "2-0"); err != nil {
		t.Fatalf("discard: %v", err)
	}
	if len(redis.replayed) != 1 || redis.replayed[0] != "s:dead>s:1-0" ||
		len(redis.discarded) != 1 || redis.discarded[0] != "s:dead:2-0" {
		t.Fatalf("replayed %v, discarded %v", redis.replayed, redis.discarded)
	}

	redis.missing = true
	if err := monitor.ReplayDeadLetter(ctx, "1-0"); !errors.Is(err, ErrNotFound) {
		t.Errorf("replay missing = %v, want ErrNotFound", err)
	}
	if err := monitor.DiscardDeadLetter(ctx, "1-0"); !errors.Is(err, ErrNotFound) {
		t.Errorf("discard missing = %v, want ErrNotFound", err)
	}
}
