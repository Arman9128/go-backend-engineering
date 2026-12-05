package main

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/Arman9128/go-backend-engineering/internal/httpapi"
	"github.com/Arman9128/go-backend-engineering/internal/identity"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

type mockSessionCleanupRepository struct {
	calls chan struct{}
}

func (m *mockSessionCleanupRepository) DeleteExpiredSessions(ctx context.Context) (int64, error) {
	select {
	case m.calls <- struct{}{}:
	case <-ctx.Done():
		return 0, ctx.Err()
	}

	return 1, nil
}

func TestRunSessionCleanup(t *testing.T) {
	repository := &mockSessionCleanupRepository{
		calls: make(chan struct{}, 3),
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})

	go func() {
		defer close(done)
		runSessionCleanup(ctx, repository, 20*time.Millisecond)
	}()

	waitForCleanup := func() {
		t.Helper()

		select {
		case <-repository.calls:
		case <-time.After(time.Second):
			t.Fatal("timed out waiting for session cleanup")
		}
	}

	// The first cleanup must run immediately.
	waitForCleanup()

	// The next cleanup must run after the ticker interval.
	waitForCleanup()

	cancel()

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("session cleanup did not stop after context cancellation")
	}
}

type mockStatusNotificationSource struct {
	messages chan *redis.Message
}

func (s *mockStatusNotificationSource) Channel(...redis.ChannelOption) <-chan *redis.Message {
	return s.messages
}

func TestRunStatusNotifications(t *testing.T) {
	userID := uuid.New()
	hub := httpapi.NewWebSocketHub()

	client, err := hub.Register(identity.User{
		ID:   userID,
		Role: identity.RoleUser,
	})
	if err != nil {
		t.Fatalf("register WebSocket client: %v", err)
	}
	defer hub.Unregister(client)

	payload, err := json.Marshal(map[string]any{
		"id":         42,
		"user_id":    userID,
		"old_status": "pending",
		"new_status": "completed",
	})
	if err != nil {
		t.Fatalf("marshal status payload: %v", err)
	}

	event, err := json.Marshal(map[string]any{
		"event_id":   123,
		"event_type": "task.status_changed",
		"payload":    json.RawMessage(payload),
	})
	if err != nil {
		t.Fatalf("marshal notification envelope: %v", err)
	}

	source := &mockStatusNotificationSource{
		messages: make(chan *redis.Message, 1),
	}
	source.messages <- &redis.Message{
		Channel: "tasks:status",
		Payload: string(event),
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})

	go func() {
		defer close(done)
		runStatusNotifications(ctx, source, hub)
	}()

	select {
	case message, open := <-client.Messages():
		if !open {
			t.Fatal("WebSocket client channel closed unexpectedly")
		}

		var got struct {
			EventID   int64           `json:"event_id"`
			EventType string          `json:"event_type"`
			Payload   json.RawMessage `json:"payload"`
		}
		if err := json.Unmarshal(message, &got); err != nil {
			t.Fatalf("decode WebSocket message: %v", err)
		}

		if got.EventID != 123 {
			t.Errorf("event ID = %d, want 123", got.EventID)
		}
		if got.EventType != "task.status_changed" {
			t.Errorf("event type = %q, want task.status_changed", got.EventType)
		}

		var gotPayload struct {
			ID        int64  `json:"id"`
			UserID    string `json:"user_id"`
			OldStatus string `json:"old_status"`
			NewStatus string `json:"new_status"`
		}
		if err := json.Unmarshal(got.Payload, &gotPayload); err != nil {
			t.Fatalf("decode WebSocket payload: %v", err)
		}

		if gotPayload.ID != 42 {
			t.Errorf("task ID = %d, want 42", gotPayload.ID)
		}
		if gotPayload.UserID != userID.String() {
			t.Errorf("user ID = %q, want %q", gotPayload.UserID, userID)
		}
		if gotPayload.OldStatus != "pending" || gotPayload.NewStatus != "completed" {
			t.Errorf(
				"status transition = %q -> %q, want pending -> completed",
				gotPayload.OldStatus,
				gotPayload.NewStatus,
			)
		}

	case <-time.After(time.Second):
		t.Fatal("timed out waiting for WebSocket status notification")
	}

	cancel()

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("status notification subscriber did not stop after cancellation")
	}
}
