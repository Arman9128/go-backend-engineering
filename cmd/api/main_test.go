package main

import (
	"context"
	"testing"
	"time"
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
