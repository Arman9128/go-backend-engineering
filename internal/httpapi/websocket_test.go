package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"
)

const testWebSocketOrigin = "http://localhost:8080"

func newWebSocketTestServer(t *testing.T) (*httptest.Server, *mockIdentityService, *WebSocketHub) {
	t.Helper()

	identityService := newMockIdentityService()
	identityHandler := newTestIdentityHandler(identityService, false)

	handler := NewHandler(newMockOwnedTaskService(), &mockHealthChecker{})
	hub := NewWebSocketHub()
	handler.SetWebSocketHub(hub)

	server := httptest.NewServer(handler.ProtectedRoutes(identityHandler))
	t.Cleanup(server.Close)

	return server, identityService, hub
}

func TestStatusWebSocketAcceptsAuthenticatedClient(t *testing.T) {
	server, _, _ := newWebSocketTestServer(t)

	headers := http.Header{}
	headers.Set("Origin", testWebSocketOrigin)
	headers.Set("Cookie", (&http.Cookie{
		Name:  sessionCookieName,
		Value: "test-session-token",
	}).String())

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	url := "ws" + strings.TrimPrefix(server.URL, "http") + "/ws"
	conn, response, err := websocket.Dial(ctx, url, &websocket.DialOptions{
		HTTPHeader: headers,
	})
	if err != nil {
		if response != nil {
			t.Fatalf("WebSocket connection failed with HTTP %d: %v", response.StatusCode, err)
		}
		t.Fatalf("WebSocket connection failed: %v", err)
	}
	defer conn.Close(websocket.StatusNormalClosure, "")

	if response.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("HTTP status = %d, want %d", response.StatusCode, http.StatusSwitchingProtocols)
	}
}

func TestStatusWebSocketRejectsInvalidHandshake(t *testing.T) {
	tests := []struct {
		name           string
		origin         string
		includeCookie  bool
		expectedStatus int
	}{
		{
			name:           "missing session cookie",
			origin:         testWebSocketOrigin,
			expectedStatus: http.StatusUnauthorized,
		},
		{
			name:           "invalid origin",
			origin:         "https://attacker.example",
			includeCookie:  true,
			expectedStatus: http.StatusForbidden,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server, _, _ := newWebSocketTestServer(t)

			headers := http.Header{}
			headers.Set("Origin", test.origin)

			if test.includeCookie {
				headers.Set("Cookie", (&http.Cookie{
					Name:  sessionCookieName,
					Value: "test-session-token",
				}).String())
			}

			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()

			url := "ws" + strings.TrimPrefix(server.URL, "http") + "/ws"
			conn, response, err := websocket.Dial(ctx, url, &websocket.DialOptions{
				HTTPHeader: headers,
			})
			if conn != nil {
				conn.Close(websocket.StatusNormalClosure, "")
				t.Fatal("expected WebSocket handshake to be rejected")
			}
			if err == nil {
				t.Fatal("expected WebSocket handshake error")
			}
			if response == nil {
				t.Fatalf("expected HTTP response, got error: %v", err)
			}
			if response.StatusCode != test.expectedStatus {
				t.Fatalf("HTTP status = %d, want %d", response.StatusCode, test.expectedStatus)
			}
		})
	}
}

func TestStatusWebSocketReceivesTaskStatusChangedEvent(t *testing.T) {
	server, identityService, hub := newWebSocketTestServer(t)

	headers := http.Header{}
	headers.Set("Origin", testWebSocketOrigin)
	headers.Set("Cookie", (&http.Cookie{
		Name:  sessionCookieName,
		Value: "test-session-token",
	}).String())

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	url := "ws" + strings.TrimPrefix(server.URL, "http") + "/ws"
	conn, _, err := websocket.Dial(ctx, url, &websocket.DialOptions{
		HTTPHeader: headers,
	})
	if err != nil {
		t.Fatalf("connect WebSocket: %v", err)
	}
	defer conn.Close(websocket.StatusNormalClosure, "")

	// Wait until the handler has registered the client after the handshake.
	for {
		hub.mu.Lock()
		clientCount := len(hub.clients)
		hub.mu.Unlock()

		if clientCount == 1 {
			break
		}

		select {
		case <-ctx.Done():
			t.Fatal("WebSocket client was not registered")
		case <-time.After(10 * time.Millisecond):
		}
	}

	taskID := int64(42)
	userID := identityService.user.ID

	payload, err := json.Marshal(taskStatusChangedPayload{
		ID:        taskID,
		UserID:    &userID,
		OldStatus: "pending",
		NewStatus: "completed",
	})
	if err != nil {
		t.Fatalf("marshal notification payload: %v", err)
	}

	if err := hub.Broadcast(123, "task.status_changed", payload); err != nil {
		t.Fatalf("broadcast task status event: %v", err)
	}

	_, message, err := conn.Read(ctx)
	if err != nil {
		t.Fatalf("read WebSocket event: %v", err)
	}

	var event statusNotificationEnvelope
	if err := json.Unmarshal(message, &event); err != nil {
		t.Fatalf("decode WebSocket event: %v", err)
	}

	if event.EventID != 123 {
		t.Fatalf("event ID = %d, want 123", event.EventID)
	}
	if event.EventType != "task.status_changed" {
		t.Fatalf("event type = %q, want task.status_changed", event.EventType)
	}

	var received taskStatusChangedPayload
	if err := json.Unmarshal(event.Payload, &received); err != nil {
		t.Fatalf("decode task status payload: %v", err)
	}
	if received.ID != taskID {
		t.Fatalf("task ID = %d, want %d", received.ID, taskID)
	}
	if received.UserID == nil || *received.UserID != userID {
		t.Fatalf("task owner = %v, want %s", received.UserID, uuid.UUID(userID))
	}
	if received.OldStatus != "pending" || received.NewStatus != "completed" {
		t.Fatalf("status transition = %q -> %q, want pending -> completed",
			received.OldStatus, received.NewStatus)
	}
}
