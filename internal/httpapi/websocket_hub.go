package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/Arman9128/go-backend-engineering/internal/identity"
	"github.com/Arman9128/go-backend-engineering/internal/task"
)

const (
	statusClientBufferSize  = 16
	membershipLookupTimeout = 2 * time.Second
)

// BoardMembershipResolver returns the IDs of a board's members, who all
// receive the events of the board's tasks.
type BoardMembershipResolver func(ctx context.Context, boardID int64) ([]uuid.UUID, error)

type WebSocketHub struct {
	mu      sync.Mutex
	clients map[*WebSocketClient]struct{}
	members BoardMembershipResolver
}

type WebSocketClient struct {
	userID uuid.UUID
	role   string
	send   chan []byte
}

type taskStatusChangedPayload struct {
	ID        int64      `json:"id"`
	UserID    *uuid.UUID `json:"user_id"`
	BoardID   *int64     `json:"board_id"`
	OldStatus string     `json:"old_status"`
	NewStatus string     `json:"new_status"`
}

type taskMovedPayload struct {
	ID        int64      `json:"id"`
	UserID    *uuid.UUID `json:"user_id"`
	BoardID   int64      `json:"board_id"`
	OldStatus string     `json:"old_status"`
	NewStatus string     `json:"new_status"`
	TaskIDs   []int64    `json:"task_ids"`
}

type taskCreatedPayload struct {
	ID          int64      `json:"id"`
	UserID      *uuid.UUID `json:"user_id"`
	Name        string     `json:"name"`
	Description string     `json:"description"`
	BoardID     *int64     `json:"board_id"`
	Status      string     `json:"status"`
	CreatedAt   time.Time  `json:"created_at"`
	Tags        []string   `json:"tags"`
}

type taskUpdatedPayload struct {
	ID          int64      `json:"id"`
	UserID      *uuid.UUID `json:"user_id"`
	BoardID     *int64     `json:"board_id"`
	Name        string     `json:"name"`
	Description string     `json:"description"`
}

type taskDeletedPayload struct {
	ID      int64      `json:"id"`
	UserID  *uuid.UUID `json:"user_id"`
	BoardID *int64     `json:"board_id"`
}

type statusNotificationEnvelope struct {
	EventID   int64           `json:"event_id"`
	EventType string          `json:"event_type"`
	Payload   json.RawMessage `json:"payload"`
}

func NewWebSocketHub() *WebSocketHub {
	return &WebSocketHub{
		clients: make(map[*WebSocketClient]struct{}),
	}
}

// SetMembershipResolver makes the hub deliver events of board tasks to all
// members of the board. Without it, only the task's owner and
// administrators receive them.
func (h *WebSocketHub) SetMembershipResolver(resolver BoardMembershipResolver) {
	h.mu.Lock()
	h.members = resolver
	h.mu.Unlock()
}

func (h *WebSocketHub) Register(user identity.User) (*WebSocketClient, error) {
	if user.ID == uuid.Nil {
		return nil, fmt.Errorf("register WebSocket client: valid user ID is required")
	}
	if user.Role != identity.RoleUser && user.Role != identity.RoleAdmin {
		return nil, fmt.Errorf("register WebSocket client: unsupported role %q", user.Role)
	}

	client := &WebSocketClient{
		userID: user.ID,
		role:   user.Role,
		send:   make(chan []byte, statusClientBufferSize),
	}

	h.mu.Lock()
	h.clients[client] = struct{}{}
	h.mu.Unlock()

	return client, nil
}

func (h *WebSocketHub) Unregister(client *WebSocketClient) {
	if client == nil {
		return
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	if _, exists := h.clients[client]; exists {
		delete(h.clients, client)
		close(client.send)
	}
}

func (c *WebSocketClient) Messages() <-chan []byte {
	return c.send
}

func (h *WebSocketHub) Broadcast(eventID int64, eventType string, payload []byte) error {
	if eventID <= 0 {
		return fmt.Errorf("broadcast task notification: event ID must be positive")
	}

	var (
		userID  *uuid.UUID
		boardID *int64
	)

	switch eventType {
	case "task.status_changed":
		var status taskStatusChangedPayload
		if err := json.Unmarshal(payload, &status); err != nil {
			return fmt.Errorf("decode task status notification: %w", err)
		}
		if status.ID <= 0 || status.OldStatus == "" || status.NewStatus == "" {
			return fmt.Errorf("broadcast status notification: incomplete task status payload")
		}
		userID = status.UserID
		boardID = status.BoardID

	case "task.moved":
		var moved taskMovedPayload
		if err := json.Unmarshal(payload, &moved); err != nil {
			return fmt.Errorf("decode task moved notification: %w", err)
		}
		if moved.ID <= 0 ||
			moved.BoardID <= 0 ||
			(moved.UserID != nil && *moved.UserID == uuid.Nil) ||
			!task.IsValidStatus(moved.OldStatus) ||
			!task.IsValidStatus(moved.NewStatus) ||
			!slices.Contains(moved.TaskIDs, moved.ID) {
			return fmt.Errorf("broadcast task moved notification: incomplete or invalid payload")
		}
		userID = moved.UserID
		boardID = &moved.BoardID

	case "task.created":
		var created taskCreatedPayload
		if err := json.Unmarshal(payload, &created); err != nil {
			return fmt.Errorf("decode task created notification: %w", err)
		}
		if created.ID <= 0 ||
			(created.UserID != nil && *created.UserID == uuid.Nil) ||
			strings.TrimSpace(created.Name) == "" ||
			!task.IsValidStatus(created.Status) ||
			created.CreatedAt.IsZero() ||
			created.Tags == nil {
			return fmt.Errorf("broadcast task created notification: incomplete or invalid payload")
		}
		userID = created.UserID
		boardID = created.BoardID

	case "task.updated":
		var updated taskUpdatedPayload
		if err := json.Unmarshal(payload, &updated); err != nil {
			return fmt.Errorf("decode task updated notification: %w", err)
		}
		if updated.ID <= 0 ||
			(updated.UserID != nil && *updated.UserID == uuid.Nil) ||
			strings.TrimSpace(updated.Name) == "" {
			return fmt.Errorf("broadcast task updated notification: incomplete or invalid payload")
		}
		userID = updated.UserID
		boardID = updated.BoardID

	case "task.deleted":
		var deleted taskDeletedPayload
		if err := json.Unmarshal(payload, &deleted); err != nil {
			return fmt.Errorf("decode task deleted notification: %w", err)
		}
		if deleted.ID <= 0 ||
			(deleted.UserID != nil && *deleted.UserID == uuid.Nil) {
			return fmt.Errorf("broadcast task deleted notification: incomplete or invalid payload")
		}
		userID = deleted.UserID
		boardID = deleted.BoardID

	default:
		return fmt.Errorf("broadcast task notification: unsupported event type %q", eventType)
	}

	message, err := json.Marshal(statusNotificationEnvelope{
		EventID:   eventID,
		EventType: eventType,
		Payload:   json.RawMessage(payload),
	})
	if err != nil {
		return fmt.Errorf("encode task notification: %w", err)
	}

	recipients, resolveErr := h.recipients(userID, boardID)

	h.mu.Lock()
	defer h.mu.Unlock()

	for client := range h.clients {
		if client.role != identity.RoleAdmin {
			if _, ok := recipients[client.userID]; !ok {
				continue
			}
		}

		select {
		case client.send <- message:
		default:
			delete(h.clients, client)
			close(client.send)
		}
	}

	return resolveErr
}

// recipients returns the non-admin users who receive an event: the task's
// owner and, for a task on a board, every member of the board. The member
// lookup runs before the hub's lock is taken. If it fails, the event still
// reaches the owner and the error is returned for logging.
func (h *WebSocketHub) recipients(userID *uuid.UUID, boardID *int64) (map[uuid.UUID]struct{}, error) {
	recipients := make(map[uuid.UUID]struct{})
	if userID != nil {
		recipients[*userID] = struct{}{}
	}

	h.mu.Lock()
	resolver := h.members
	h.mu.Unlock()
	if resolver == nil || boardID == nil || *boardID <= 0 {
		return recipients, nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), membershipLookupTimeout)
	defer cancel()
	members, err := resolver(ctx, *boardID)
	if err != nil {
		return recipients, fmt.Errorf("resolve members of board %d; delivered to the task owner only: %w", *boardID, err)
	}
	for _, member := range members {
		recipients[member] = struct{}{}
	}
	return recipients, nil
}
