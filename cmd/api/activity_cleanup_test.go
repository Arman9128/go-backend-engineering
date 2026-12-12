package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Arman9128/go-backend-engineering/internal/storage"
)

type activityCleanupCall struct {
	cutoff    time.Time
	batchSize int
}

type mockActivityCleaner struct {
	calls chan activityCleanupCall
	err   error
}

func (m *mockActivityCleaner) DeleteActivityBefore(ctx context.Context, cutoff time.Time, batchSize int) (storage.ActivityCleanupResult, error) {
	select {
	case m.calls <- activityCleanupCall{cutoff: cutoff, batchSize: batchSize}:
	case <-ctx.Done():
		return storage.ActivityCleanupResult{}, ctx.Err()
	}
	if m.err != nil {
		return storage.ActivityCleanupResult{}, m.err
	}
	return storage.ActivityCleanupResult{TaskActivity: 2, BoardActivity: 1}, nil
}

func TestRunActivityCleanup(t *testing.T) {
	for name, cleanerErr := range map[string]error{
		"deletes":                  nil,
		"keeps running on failure": errors.New("database unavailable"),
	} {
		t.Run(name, func(t *testing.T) {
			cleaner := &mockActivityCleaner{calls: make(chan activityCleanupCall, 3), err: cleanerErr}
			ctx, cancel := context.WithCancel(context.Background())
			done := make(chan struct{})

			go func() {
				defer close(done)
				runActivityCleanup(ctx, cleaner, 30, 20*time.Millisecond)
			}()

			waitForCleanup := func() activityCleanupCall {
				t.Helper()
				select {
				case call := <-cleaner.calls:
					return call
				case <-time.After(time.Second):
					t.Fatal("timed out waiting for activity cleanup")
					return activityCleanupCall{}
				}
			}

			// The first cleanup runs at once, deleting what is older than
			// the retention period, in batches.
			first := waitForCleanup()
			wantCutoff := time.Now().AddDate(0, 0, -30)
			if diff := first.cutoff.Sub(wantCutoff); diff < -time.Minute || diff > time.Minute {
				t.Errorf("cutoff = %v, want about %v", first.cutoff, wantCutoff)
			}
			if first.batchSize != storage.ActivityCleanupBatchSize {
				t.Errorf("batch size = %d, want %d", first.batchSize, storage.ActivityCleanupBatchSize)
			}

			// The next one runs after the interval.
			waitForCleanup()

			cancel()
			select {
			case <-done:
			case <-time.After(time.Second):
				t.Fatal("activity cleanup did not stop after context cancellation")
			}
		})
	}
}

// TestRunActivityCleanupLongRetention checks that the longest allowed
// retention still puts the cutoff about 100 years in the past.
func TestRunActivityCleanupLongRetention(t *testing.T) {
	cleaner := &mockActivityCleaner{calls: make(chan activityCleanupCall, 1)}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		runActivityCleanup(ctx, cleaner, 36500, time.Hour)
	}()

	select {
	case call := <-cleaner.calls:
		now := time.Now()
		if !call.cutoff.Before(now.AddDate(-99, 0, 0)) || call.cutoff.Before(now.AddDate(-101, 0, 0)) {
			t.Errorf("cutoff = %v, want about 100 years ago", call.cutoff)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for activity cleanup")
	}
	cancel()
	<-done
}

func TestRunActivityCleanupDisabled(t *testing.T) {
	for _, days := range []int{0, -1} {
		cleaner := &mockActivityCleaner{calls: make(chan activityCleanupCall, 1)}
		done := make(chan struct{})
		go func() {
			defer close(done)
			runActivityCleanup(context.Background(), cleaner, days, time.Millisecond)
		}()

		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatalf("activity cleanup with %d days did not return at once", days)
		}
		if len(cleaner.calls) != 0 {
			t.Errorf("activity cleanup with %d days deleted history", days)
		}
	}
}
