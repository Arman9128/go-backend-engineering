package outbox

import (
	"context"
	"errors"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

// recordFailureSQL matches the UPDATE that records a failed publication. Its
// times must come from clock_timestamp(), so that a retry delay counts from
// the failure and not from the start of a long batch transaction.
var recordFailureSQL = "(?s)" + regexp.QuoteMeta("UPDATE outbox_events") + ".*" +
	regexp.QuoteMeta("next_attempt_at = clock_timestamp() + $4 * INTERVAL '1 millisecond'") + ".*" +
	regexp.QuoteMeta("failed_at = CASE WHEN $5::boolean THEN clock_timestamp() END")

type mockEventPublisher struct {
	entryID string
	err     error
	called  bool
	eventID int64
	stream  string
	payload []byte
}

func (m *mockEventPublisher) Publish(
	ctx context.Context,
	stream string,
	eventID int64,
	eventType string,
	payload []byte,
) (string, error) {
	m.called = true
	m.stream = stream
	m.eventID = eventID
	m.payload = payload

	return m.entryID, m.err
}

func TestPublisherPublishNextSuccess(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create sqlmock: %v", err)
	}
	defer db.Close()

	redis := &mockEventPublisher{
		entryID: "1234567890-0",
	}
	notifications := &mockNotificationPublisher{}
	combined := &mockCombinedPublisher{
		mockEventPublisher:        redis,
		mockNotificationPublisher: notifications,
	}

	publisher := NewPublisher(db, combined, "tasks:events")

	mock.ExpectBegin()

	mock.ExpectQuery("SELECT id, event_type, payload").
		WillReturnRows(
			sqlmock.NewRows([]string{"id", "event_type", "payload", "attempts"}).
				AddRow(int64(42), "task.created", []byte(`{"id":42}`), 0),
		)

	mock.ExpectExec(regexp.QuoteMeta(`
		UPDATE outbox_events
		SET published_at = clock_timestamp(),
		    last_error = NULL
		WHERE id = ANY($1::bigint[])
	`)).
		WithArgs("{42}").
		WillReturnResult(sqlmock.NewResult(0, 1))

	mock.ExpectCommit()

	published, err := publisher.PublishNext(context.Background())
	if err != nil {
		t.Fatalf("PublishNext returned error: %v", err)
	}

	if !published {
		t.Fatal("expected published to be true")
	}

	if !redis.called {
		t.Fatal("expected Redis Publish to be called")
	}

	if redis.eventID != 42 {
		t.Errorf("event ID = %d, want 42", redis.eventID)
	}

	if redis.stream != "tasks:events" {
		t.Errorf("stream = %q, want tasks:events", redis.stream)
	}

	if string(redis.payload) != `{"id":42}` {
		t.Errorf("payload = %s, want %s", redis.payload, `{"id":42}`)
	}

	if !notifications.called {
		t.Fatal("expected notification publisher to be called")
	}

	if notifications.channel != "tasks:status" {
		t.Errorf("notification channel = %q, want tasks:status", notifications.channel)
	}

	if notifications.eventID != 42 {
		t.Errorf("notification event ID = %d, want 42", notifications.eventID)
	}

	if notifications.eventType != "task.created" {
		t.Errorf("notification event type = %q, want task.created", notifications.eventType)
	}

	if string(notifications.payload) != `{"id":42}` {
		t.Errorf("notification payload = %s, want %s", notifications.payload, `{"id":42}`)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet SQL expectations: %v", err)
	}
}

func TestPublisherPublishNextRedisError(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create sqlmock: %v", err)
	}
	defer db.Close()

	redis := &mockEventPublisher{
		err: errors.New("Redis unavailable"),
	}

	publisher := NewPublisher(db, redis, "tasks:events")

	mock.ExpectBegin()

	mock.ExpectQuery("SELECT id, event_type, payload").
		WillReturnRows(
			sqlmock.NewRows([]string{"id", "event_type", "payload", "attempts"}).
				AddRow(int64(42), "task.created", []byte(`{"id":42}`), 0),
		)

	mock.ExpectExec(recordFailureSQL).
		WithArgs(int64(42), 1, "Redis unavailable", int64(1000), false).
		WillReturnResult(sqlmock.NewResult(0, 1))

	mock.ExpectCommit()

	published, err := publisher.PublishNext(context.Background())
	if err == nil {
		t.Fatal("expected Redis publish error")
	}

	if !published {
		t.Fatal("expected published to be true because an event was processed")
	}

	if !redis.called {
		t.Fatal("expected Redis Publish to be called")
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet SQL expectations: %v", err)
	}
}

func TestPublisherPublishNextNoEvents(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create sqlmock: %v", err)
	}
	defer db.Close()

	redis := &mockEventPublisher{}
	publisher := NewPublisher(db, redis, "tasks:events")

	mock.ExpectBegin()

	mock.ExpectQuery("SELECT id, event_type, payload").
		WillReturnRows(
			sqlmock.NewRows([]string{"id", "event_type", "payload", "attempts"}),
		)

	mock.ExpectRollback()

	published, err := publisher.PublishNext(context.Background())
	if err != nil {
		t.Fatalf("PublishNext returned error: %v", err)
	}

	if published {
		t.Fatal("expected published to be false")
	}

	if redis.called {
		t.Fatal("Redis Publish should not be called when there are no events")
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet SQL expectations: %v", err)
	}
}

type mockNotificationPublisher struct {
	channel   string
	eventID   int64
	eventType string
	payload   []byte
	called    bool
	err       error
}

func (m *mockNotificationPublisher) PublishNotification(
	ctx context.Context,
	channel string,
	eventID int64,
	eventType string,
	payload []byte,
) error {
	m.called = true
	m.channel = channel
	m.eventID = eventID
	m.eventType = eventType
	m.payload = payload

	return m.err
}

type mockCombinedPublisher struct {
	*mockEventPublisher
	*mockNotificationPublisher
}

func TestPublisherPublishNextNotificationError(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create sqlmock: %v", err)
	}
	defer db.Close()

	notificationErr := errors.New("Pub/Sub unavailable")
	redis := &mockEventPublisher{
		entryID: "1234567890-0",
	}
	notifications := &mockNotificationPublisher{
		err: notificationErr,
	}
	combined := &mockCombinedPublisher{
		mockEventPublisher:        redis,
		mockNotificationPublisher: notifications,
	}

	publisher := NewPublisher(db, combined, "tasks:events")

	payload := []byte(`{"id":42,"user_id":"user-1","name":"Example","status":"pending"}`)

	mock.ExpectBegin()
	mock.ExpectQuery("SELECT id, event_type, payload").
		WillReturnRows(
			sqlmock.NewRows([]string{"id", "event_type", "payload", "attempts"}).
				AddRow(int64(42), "task.created", payload, 0),
		)
	mock.ExpectExec(recordFailureSQL).
		WithArgs(int64(42), 1, notificationErr.Error(), int64(1000), false).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	published, err := publisher.PublishNext(context.Background())
	if err == nil {
		t.Fatal("expected notification publish error")
	}
	if !errors.Is(err, notificationErr) {
		t.Errorf("error = %v, want wrapped %v", err, notificationErr)
	}
	if !published {
		t.Fatal("expected published to be true because an event was processed")
	}
	if !redis.called {
		t.Fatal("expected Redis Stream Publish to be called")
	}
	if !notifications.called {
		t.Fatal("expected notification publisher to be called")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet SQL expectations: %v", err)
	}
}

func TestPublisherRoutesWorkflowChangesToNotifications(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create sqlmock: %v", err)
	}
	defer db.Close()

	redis := &mockEventPublisher{}
	notifications := &mockNotificationPublisher{}
	combined := &mockCombinedPublisher{
		mockEventPublisher:        redis,
		mockNotificationPublisher: notifications,
	}

	publisher := NewPublisher(db, combined, "tasks:events")

	payload := []byte(`{"board_id":7,"actor_id":"user-1","change":"status_created","status_id":9}`)

	mock.ExpectBegin()

	mock.ExpectQuery("SELECT id, event_type, payload").
		WillReturnRows(
			sqlmock.NewRows([]string{"id", "event_type", "payload", "attempts"}).
				AddRow(int64(42), "board.workflow_changed", payload, 0),
		)

	mock.ExpectExec(regexp.QuoteMeta(`
                UPDATE outbox_events
                SET published_at = clock_timestamp(),
                    last_error = NULL
                WHERE id = ANY($1::bigint[])
        `)).
		WithArgs("{42}").
		WillReturnResult(sqlmock.NewResult(0, 1))

	mock.ExpectCommit()

	published, err := publisher.PublishNext(context.Background())
	if err != nil {
		t.Fatalf("PublishNext returned error: %v", err)
	}

	if !published {
		t.Fatal("expected published to be true")
	}

	if !notifications.called {
		t.Fatal("expected notification publisher to be called")
	}

	if notifications.channel != "tasks:status" {
		t.Errorf("channel = %q, want tasks:status", notifications.channel)
	}

	if notifications.eventID != 42 {
		t.Errorf("event ID = %d, want 42", notifications.eventID)
	}

	if notifications.eventType != "board.workflow_changed" {
		t.Errorf("event type = %q, want board.workflow_changed", notifications.eventType)
	}

	if string(notifications.payload) != string(payload) {
		t.Errorf("payload = %s, want %s", notifications.payload, payload)
	}

	if redis.called {
		t.Error("Redis Streams Publish should not be called for board.workflow_changed")
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet SQL expectations: %v", err)
	}
}

func TestPublisherRoutesTaskMutationsToNotifications(t *testing.T) {
	tests := []struct {
		name      string
		eventType string
		payload   string
	}{
		{
			name:      "task updated",
			eventType: "task.updated",
			payload:   `{"id":42,"user_id":"user-1","name":"Updated","description":"New description"}`,
		},
		{
			name:      "task deleted",
			eventType: "task.deleted",
			payload:   `{"id":42,"user_id":"user-1"}`,
		},
		{
			name:      "task moved",
			eventType: "task.moved",
			payload:   `{"id":42,"user_id":"user-1","board_id":7,"old_status_id":1,"new_status_id":2,"task_ids":[42]}`,
		},
		{
			// An archived or restored task is not new work for the workers.
			name:      "task archived",
			eventType: "task.archived",
			payload:   `{"id":42,"user_id":"user-1","board_id":7,"status_id":2,"archived_at":"2026-12-14T10:00:00Z","archived_by":"user-2"}`,
		},
		{
			name:      "task restored",
			eventType: "task.restored",
			payload:   `{"id":42,"user_id":"user-1","board_id":7,"status_id":2,"position":3}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			if err != nil {
				t.Fatalf("create sqlmock: %v", err)
			}
			defer db.Close()

			redis := &mockEventPublisher{}
			notifications := &mockNotificationPublisher{}
			combined := &mockCombinedPublisher{
				mockEventPublisher:        redis,
				mockNotificationPublisher: notifications,
			}

			publisher := NewPublisher(db, combined, "tasks:events")

			payload := []byte(tt.payload)

			mock.ExpectBegin()
			mock.ExpectQuery("SELECT id, event_type, payload").
				WillReturnRows(
					sqlmock.NewRows([]string{"id", "event_type", "payload", "attempts"}).
						AddRow(int64(42), tt.eventType, payload, 0),
				)
			mock.ExpectExec(regexp.QuoteMeta(`
				UPDATE outbox_events
				SET published_at = clock_timestamp(),
				    last_error = NULL
				WHERE id = ANY($1::bigint[])
			`)).
				WithArgs("{42}").
				WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectCommit()

			published, err := publisher.PublishNext(context.Background())
			if err != nil {
				t.Fatalf("PublishNext returned error: %v", err)
			}
			if !published {
				t.Fatal("expected published to be true")
			}

			if !notifications.called {
				t.Fatal("expected notification publisher to be called")
			}
			if notifications.channel != "tasks:status" {
				t.Errorf("channel = %q, want tasks:status", notifications.channel)
			}
			if notifications.eventID != 42 {
				t.Errorf("event ID = %d, want 42", notifications.eventID)
			}
			if notifications.eventType != tt.eventType {
				t.Errorf("event type = %q, want %q", notifications.eventType, tt.eventType)
			}
			if string(notifications.payload) != tt.payload {
				t.Errorf("payload = %s, want %s", notifications.payload, tt.payload)
			}
			if redis.called {
				t.Error("Redis Streams Publish should not be called for task mutation events")
			}

			if err := mock.ExpectationsWereMet(); err != nil {
				t.Errorf("unmet SQL expectations: %v", err)
			}
		})
	}
}

func TestRetryPolicyDelayGrowsExponentiallyUpToMax(t *testing.T) {
	policy := RetryPolicy{MaxAttempts: 20, BaseDelay: time.Second, MaxDelay: 5 * time.Minute}

	tests := []struct {
		failedAttempts int
		want           time.Duration
	}{
		{1, time.Second},
		{2, 2 * time.Second},
		{3, 4 * time.Second},
		{9, 256 * time.Second},
		{10, 5 * time.Minute},
		{1000, 5 * time.Minute},
	}

	for _, test := range tests {
		if got := policy.delay(test.failedAttempts); got != test.want {
			t.Errorf("delay(%d) = %s, want %s", test.failedAttempts, got, test.want)
		}
	}
}

func TestPublisherRejectsInvalidRetryPolicy(t *testing.T) {
	publisher := NewPublisher(nil, &mockEventPublisher{}, "tasks:events")

	for _, policy := range []RetryPolicy{
		{MaxAttempts: 0, BaseDelay: time.Second, MaxDelay: time.Minute},
		{MaxAttempts: 3, BaseDelay: 0, MaxDelay: time.Minute},
		{MaxAttempts: 3, BaseDelay: time.Minute, MaxDelay: time.Second},
	} {
		if err := publisher.SetRetryPolicy(policy); err == nil {
			t.Errorf("SetRetryPolicy(%+v) succeeded, want error", policy)
		}
	}
}

func TestPublisherMarksEventFailedAfterMaxAttempts(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create sqlmock: %v", err)
	}
	defer db.Close()

	redis := &mockEventPublisher{err: errors.New("Redis unavailable")}
	publisher := NewPublisher(db, redis, "tasks:events")
	if err := publisher.SetRetryPolicy(RetryPolicy{MaxAttempts: 3, BaseDelay: time.Second, MaxDelay: time.Minute}); err != nil {
		t.Fatalf("set retry policy: %v", err)
	}

	mock.ExpectBegin()
	mock.ExpectQuery("SELECT id, event_type, payload, attempts").
		WillReturnRows(
			sqlmock.NewRows([]string{"id", "event_type", "payload", "attempts"}).
				AddRow(int64(42), "task.created", []byte(`{"id":42}`), 2),
		)
	mock.ExpectExec(recordFailureSQL).
		WithArgs(int64(42), 3, "Redis unavailable", int64(4000), true).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	processed, err := publisher.PublishNext(context.Background())
	if err == nil {
		t.Fatal("expected publish error")
	}
	if !processed {
		t.Fatal("expected the failure to be recorded as processed")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet SQL expectations: %v", err)
	}
}

func TestPublisherFailsUnsupportedEventWithoutRetry(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("create sqlmock: %v", err)
	}
	defer db.Close()

	redis := &mockEventPublisher{}
	publisher := NewPublisher(db, redis, "tasks:events")

	mock.ExpectBegin()
	mock.ExpectQuery("SELECT id, event_type, payload, attempts").
		WillReturnRows(
			sqlmock.NewRows([]string{"id", "event_type", "payload", "attempts"}).
				AddRow(int64(42), "task.unknown", []byte(`{"id":42}`), 0),
		)
	mock.ExpectExec(recordFailureSQL).
		WithArgs(int64(42), 1, `unsupported outbox event type "task.unknown"`, int64(1000), true).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	processed, err := publisher.PublishNext(context.Background())
	if err == nil || !processed {
		t.Fatalf("PublishNext = (%t, %v), want (true, error)", processed, err)
	}
	if redis.called {
		t.Error("an unsupported event must not be published")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet SQL expectations: %v", err)
	}
}

func TestPublishBatchRejectsNonPositiveLimit(t *testing.T) {
	publisher := NewPublisher(nil, &mockEventPublisher{}, "tasks:events")

	for _, limit := range []int{0, -1} {
		if processed, err := publisher.PublishBatch(context.Background(), limit); processed != 0 || err == nil {
			t.Errorf("PublishBatch(%d) = (%d, %v), want an error", limit, processed, err)
		}
	}
}
