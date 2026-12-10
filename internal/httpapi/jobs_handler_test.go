package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Arman9128/go-backend-engineering/internal/identity"
	"github.com/Arman9128/go-backend-engineering/internal/monitoring"
	"github.com/Arman9128/go-backend-engineering/internal/queue"
)

var _ JobMonitor = (*monitoring.Monitor)(nil)

type mockJobMonitor struct {
	snapshot monitoring.Snapshot
	err      error
	calls    int
}

func (m *mockJobMonitor) Snapshot(context.Context) (monitoring.Snapshot, error) {
	m.calls++
	return m.snapshot, m.err
}

func newJobTestHandler(role string, monitor *mockJobMonitor) http.Handler {
	identityService := newMockIdentityService()
	identityService.user.Role = role
	handler := NewHandler(newMockOwnedTaskService(), &mockHealthChecker{})
	handler.SetJobMonitor(monitor)
	return handler.ProtectedRoutes(newTestIdentityHandler(identityService, false))
}

func TestJobSnapshotRoute(t *testing.T) {
	latency := 1500 * time.Millisecond
	failedAt := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	monitor := &mockJobMonitor{snapshot: monitoring.Snapshot{
		Outbox:  monitoring.OutboxStats{Pending: 3, Failed: 1, PublishLatencyP50: &latency},
		Hourly:  []monitoring.HourCount{{Created: 2, Published: 2}},
		ByType:  []monitoring.TypeCount{{EventType: "task.created", Count: 2}},
		Stream: monitoring.StreamStats{StreamStats: queue.StreamStats{
			Stream: "tasks:events", Group: "task-workers", GroupExists: true, Length: 9, Lag: 0,
			Consumers: []queue.ConsumerStats{{Name: "worker-1", Idle: 2 * time.Second}},
		}},
		DeadLetterCount: 1,
		DeadLetters:     []queue.DeadLetter{{ID: "1-0", EventID: 7, FailedAt: failedAt}, {ID: "2-0"}},
		WorkerCount:     4,
	}}

	t.Run("admin reads the snapshot", func(t *testing.T) {
		recorder := serveMemberRequest(newJobTestHandler(identity.RoleAdmin, monitor), http.MethodGet, "/admin/jobs", "", "")
		if recorder.Code != http.StatusOK {
			t.Fatalf("status = %d: %s", recorder.Code, recorder.Body.String())
		}
		var response jobSnapshotResponse
		if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if response.Outbox.Pending != 3 || *response.Outbox.PublishLatencyP50 != 1500 ||
			response.Outbox.PublishLatencyP95 != nil {
			t.Errorf("outbox = %+v", response.Outbox)
		}
		if response.Stream.Lag == nil || *response.Stream.Lag != 0 || len(response.Stream.Consumers) != 1 ||
			response.Stream.Consumers[0].IdleMS != 2000 || response.Workers.Configured != 4 {
			t.Errorf("stream = %+v, workers = %+v", response.Stream, response.Workers)
		}
		if response.DeadLetters.Count != 1 || len(response.DeadLetters.Recent) != 2 ||
			response.DeadLetters.Recent[0].FailedAt == nil || response.DeadLetters.Recent[1].FailedAt != nil {
			t.Errorf("dead letters = %+v", response.DeadLetters)
		}
		if response.Failures == nil || len(response.Hourly) != 1 || len(response.ByType) != 1 {
			t.Errorf("lists = %+v", response)
		}
	})

	t.Run("users are refused", func(t *testing.T) {
		before := monitor.calls
		recorder := serveMemberRequest(newJobTestHandler(identity.RoleUser, monitor), http.MethodGet, "/admin/jobs", "", "")
		if recorder.Code != http.StatusForbidden || monitor.calls != before {
			t.Fatalf("status = %d, calls %d", recorder.Code, monitor.calls-before)
		}
	})

	t.Run("anonymous requests are refused", func(t *testing.T) {
		recorder := httptest.NewRecorder()
		newJobTestHandler(identity.RoleAdmin, monitor).ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/admin/jobs", nil))
		if recorder.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d", recorder.Code)
		}
	})

	t.Run("an unknown lag is null", func(t *testing.T) {
		lagless := &mockJobMonitor{snapshot: monitoring.Snapshot{Stream: monitoring.StreamStats{
			StreamStats: queue.StreamStats{GroupExists: true, Lag: -1},
		}}}
		recorder := serveMemberRequest(newJobTestHandler(identity.RoleAdmin, lagless), http.MethodGet, "/admin/jobs", "", "")
		var response jobSnapshotResponse
		if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil || response.Stream.Lag != nil {
			t.Fatalf("lag = %v, %v", response.Stream.Lag, err)
		}
	})

	t.Run("monitor failure", func(t *testing.T) {
		failing := &mockJobMonitor{err: errors.New("database down")}
		recorder := serveMemberRequest(newJobTestHandler(identity.RoleAdmin, failing), http.MethodGet, "/admin/jobs", "", "")
		if recorder.Code != http.StatusInternalServerError {
			t.Fatalf("status = %d", recorder.Code)
		}
	})
}
