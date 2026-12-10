package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Arman9128/go-backend-engineering/internal/task"
)

type mockHealthChecker struct {
	err   error
	calls int
}

func (m *mockHealthChecker) PingContext(ctx context.Context) error {
	m.calls++
	return m.err
}

func serveHealth(t *testing.T, db *mockHealthChecker) *httptest.ResponseRecorder {
	t.Helper()

	identityHandler := newTestIdentityHandler(newMockIdentityService(), false)
	handler := NewHandler(newMockOwnedTaskService(), db).ProtectedRoutes(identityHandler)

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/health", nil))
	return recorder
}

func TestHealth(t *testing.T) {
	db := &mockHealthChecker{}
	recorder := serveHealth(t, db)

	if recorder.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", recorder.Code)
	}
	if db.calls != 1 {
		t.Errorf("expected 1 database ping, got %d", db.calls)
	}
}

func TestHealthDatabaseUnavailable(t *testing.T) {
	recorder := serveHealth(t, &mockHealthChecker{err: errors.New("database unavailable")})

	if recorder.Code != http.StatusServiceUnavailable {
		t.Errorf("expected status 503, got %d", recorder.Code)
	}
}

func TestProtectedRoutesUnavailableWithoutTaskService(t *testing.T) {
	identityHandler := newTestIdentityHandler(newMockIdentityService(), false)
	handler := NewHandler(nil, &mockHealthChecker{}).ProtectedRoutes(identityHandler)

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/health", nil))

	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected status 503, got %d", recorder.Code)
	}
}

func TestTaskResponseIncludesStatusAndProcessing(t *testing.T) {
	processedAt := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	userID := uuid.New()
	assigneeID := uuid.New()
	response := newTaskResponse(&task.Task{
		ID:          5,
		UserID:      &userID,
		BoardID:     3,
		Name:        "write docs",
		Status:      task.StatusRef{ID: 9, Name: "Review", Color: "#5b67e8"},
		ProcessedAt: &processedAt,
		Assignee:    &task.Assignee{ID: assigneeID, Name: "Ann", Email: "ann@example.com"},
	})

	encoded, err := json.Marshal(response)
	if err != nil {
		t.Fatalf("encode response: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("decode response: %v", err)
	}

	status, _ := decoded["status"].(map[string]any)
	if decoded["status_id"] != float64(9) || status["name"] != "Review" || status["color"] != "#5b67e8" {
		t.Errorf("status fields = %v / %v", decoded["status_id"], status)
	}
	assignee, _ := decoded["assignee"].(map[string]any)
	if assignee["id"] != assigneeID.String() || assignee["name"] != "Ann" {
		t.Errorf("assignee = %v", decoded["assignee"])
	}
	if decoded["board_id"] != float64(3) || decoded["processed_at"] == nil {
		t.Errorf("board_id = %v, processed_at = %v", decoded["board_id"], decoded["processed_at"])
	}
	if labels, ok := decoded["labels"].([]any); !ok || len(labels) != 0 {
		t.Errorf("labels = %v, want an empty list", decoded["labels"])
	}
}
