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
)

const (
	statusClientBufferSize  = 16
	membershipLookupTimeout = 2 * time.Second
)

// BoardMembershipResolver returns the IDs of a board's members, who all
// receive the events of the board's tasks.
type BoardMembershipResolver func(ctx context.Context, boardID int64) ([]uuid.UUID, error)

// WebSocketHub delivers events to the connected clients. Clients are
// indexed by user, so an event costs as much as its recipients, not as the
// number of connections; administrators receive every event.
type WebSocketHub struct {
	mu      sync.Mutex
	clients map[*WebSocketClient]struct{}
	byUser  map[uuid.UUID]map[*WebSocketClient]struct{}
	admins  map[*WebSocketClient]struct{}
	members BoardMembershipResolver
}

type WebSocketClient struct {
	userID uuid.UUID
	role   string
	send   chan []byte
}

type taskMovedPayload struct {
	ID          int64      `json:"id"`
	UserID      *uuid.UUID `json:"user_id"`
	BoardID     int64      `json:"board_id"`
	OldStatusID int64      `json:"old_status_id"`
	NewStatusID int64      `json:"new_status_id"`
	TaskIDs     []int64    `json:"task_ids"`
}

type workflowChangedPayload struct {
	BoardID int64     `json:"board_id"`
	ActorID uuid.UUID `json:"actor_id"`
	Change  string    `json:"change"`
}

type labelsChangedPayload struct {
	BoardID int64  `json:"board_id"`
	LabelID int64  `json:"label_id"`
	Change  string `json:"change"`
}

type boardUpdatedPayload struct {
	BoardID int64  `json:"board_id"`
	Name    string `json:"name"`
}

// boardDeletedPayload lists the former members: the board's memberships
// are deleted with it.
type boardDeletedPayload struct {
	BoardID   int64       `json:"board_id"`
	MemberIDs []uuid.UUID `json:"member_ids"`
}

type taskCreatedPayload struct {
	ID          int64             `json:"id"`
	UserID      *uuid.UUID        `json:"user_id"`
	Name        string            `json:"name"`
	Description string            `json:"description"`
	BoardID     *int64            `json:"board_id"`
	StatusID    int64             `json:"status_id"`
	CreatedAt   time.Time         `json:"created_at"`
	Labels      []json.RawMessage `json:"labels"`
}

type taskUpdatedPayload struct {
	ID          int64      `json:"id"`
	UserID      *uuid.UUID `json:"user_id"`
	BoardID     *int64     `json:"board_id"`
	Name        string     `json:"name"`
	Description string     `json:"description"`
}

type taskCommentsChangedPayload struct {
	ID           int64      `json:"id"`
	UserID       *uuid.UUID `json:"user_id"`
	BoardID      *int64     `json:"board_id"`
	CommentID    int64      `json:"comment_id"`
	Change       string     `json:"change"`
	CommentCount *int       `json:"comment_count"`
}

type taskDeletedPayload struct {
	ID      int64      `json:"id"`
	UserID  *uuid.UUID `json:"user_id"`
	BoardID *int64     `json:"board_id"`
}

type taskArchivedPayload struct {
	ID         int64      `json:"id"`
	UserID     *uuid.UUID `json:"user_id"`
	BoardID    int64      `json:"board_id"`
	StatusID   int64      `json:"status_id"`
	ArchivedAt time.Time  `json:"archived_at"`
	ArchivedBy uuid.UUID  `json:"archived_by"`
}

type taskRestoredPayload struct {
	ID       int64      `json:"id"`
	UserID   *uuid.UUID `json:"user_id"`
	BoardID  int64      `json:"board_id"`
	StatusID int64      `json:"status_id"`
	Position *int64     `json:"position"`
}

type statusNotificationEnvelope struct {
	EventID   int64           `json:"event_id"`
	EventType string          `json:"event_type"`
	Payload   json.RawMessage `json:"payload"`
}

func NewWebSocketHub() *WebSocketHub {
	return &WebSocketHub{
		clients: make(map[*WebSocketClient]struct{}),
		byUser:  make(map[uuid.UUID]map[*WebSocketClient]struct{}),
		admins:  make(map[*WebSocketClient]struct{}),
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
	if client.role == identity.RoleAdmin {
		h.admins[client] = struct{}{}
	} else {
		userClients := h.byUser[client.userID]
		if userClients == nil {
			userClients = make(map[*WebSocketClient]struct{})
			h.byUser[client.userID] = userClients
		}
		userClients[client] = struct{}{}
	}
	h.mu.Unlock()

	return client, nil
}

func (h *WebSocketHub) Unregister(client *WebSocketClient) {
	if client == nil {
		return
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	h.removeLocked(client)
}

// removeLocked drops a client and closes its channel; h.mu must be held.
func (h *WebSocketHub) removeLocked(client *WebSocketClient) {
	if _, exists := h.clients[client]; !exists {
		return
	}
	delete(h.clients, client)
	delete(h.admins, client)
	if userClients := h.byUser[client.userID]; userClients != nil {
		delete(userClients, client)
		if len(userClients) == 0 {
			delete(h.byUser, client.userID)
		}
	}
	close(client.send)
}

// ClientCount returns the number of connected clients.
func (h *WebSocketHub) ClientCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.clients)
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
		// listed receive the event in addition to the owner and members.
		listed []uuid.UUID
	)

	switch eventType {
	case "task.moved":
		var moved taskMovedPayload
		if err := json.Unmarshal(payload, &moved); err != nil {
			return fmt.Errorf("decode task moved notification: %w", err)
		}
		if moved.ID <= 0 ||
			moved.BoardID <= 0 ||
			(moved.UserID != nil && *moved.UserID == uuid.Nil) ||
			moved.OldStatusID <= 0 ||
			moved.NewStatusID <= 0 ||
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
			created.StatusID <= 0 ||
			created.CreatedAt.IsZero() ||
			created.Labels == nil {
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

	case "task.comments_changed":
		var comments taskCommentsChangedPayload
		if err := json.Unmarshal(payload, &comments); err != nil {
			return fmt.Errorf("decode task comments notification: %w", err)
		}
		if comments.ID <= 0 ||
			(comments.UserID != nil && *comments.UserID == uuid.Nil) ||
			comments.CommentID <= 0 ||
			!slices.Contains([]string{"added", "updated", "deleted"}, comments.Change) ||
			comments.CommentCount == nil || *comments.CommentCount < 0 {
			return fmt.Errorf("broadcast task comments notification: incomplete or invalid payload")
		}
		userID = comments.UserID
		boardID = comments.BoardID

	case "task.archived":
		// Archive events reach the board's members and administrators only.
		var archived taskArchivedPayload
		if err := json.Unmarshal(payload, &archived); err != nil {
			return fmt.Errorf("decode task archived notification: %w", err)
		}
		if archived.ID <= 0 ||
			archived.BoardID <= 0 ||
			(archived.UserID != nil && *archived.UserID == uuid.Nil) ||
			archived.StatusID <= 0 ||
			archived.ArchivedAt.IsZero() ||
			archived.ArchivedBy == uuid.Nil {
			return fmt.Errorf("broadcast task archived notification: incomplete or invalid payload")
		}
		boardID = &archived.BoardID

	case "task.restored":
		var restored taskRestoredPayload
		if err := json.Unmarshal(payload, &restored); err != nil {
			return fmt.Errorf("decode task restored notification: %w", err)
		}
		if restored.ID <= 0 ||
			restored.BoardID <= 0 ||
			(restored.UserID != nil && *restored.UserID == uuid.Nil) ||
			restored.StatusID <= 0 ||
			restored.Position == nil || *restored.Position < 0 {
			return fmt.Errorf("broadcast task restored notification: incomplete or invalid payload")
		}
		boardID = &restored.BoardID

	case "board.workflow_changed":
		// Board events have no task owner: they reach the board's members.
		var workflow workflowChangedPayload
		if err := json.Unmarshal(payload, &workflow); err != nil {
			return fmt.Errorf("decode workflow notification: %w", err)
		}
		if workflow.BoardID <= 0 || workflow.Change == "" {
			return fmt.Errorf("broadcast workflow notification: incomplete or invalid payload")
		}
		boardID = &workflow.BoardID

	case "board.labels_changed":
		// Label changes reach the board's members, like workflow changes.
		var labels labelsChangedPayload
		if err := json.Unmarshal(payload, &labels); err != nil {
			return fmt.Errorf("decode labels notification: %w", err)
		}
		if labels.BoardID <= 0 || labels.LabelID <= 0 ||
			!slices.Contains([]string{"created", "updated", "deleted"}, labels.Change) {
			return fmt.Errorf("broadcast labels notification: incomplete or invalid payload")
		}
		boardID = &labels.BoardID

	case "board.updated":
		var updated boardUpdatedPayload
		if err := json.Unmarshal(payload, &updated); err != nil {
			return fmt.Errorf("decode board updated notification: %w", err)
		}
		if updated.BoardID <= 0 || strings.TrimSpace(updated.Name) == "" {
			return fmt.Errorf("broadcast board updated notification: incomplete or invalid payload")
		}
		boardID = &updated.BoardID

	case "board.deleted":
		var deleted boardDeletedPayload
		if err := json.Unmarshal(payload, &deleted); err != nil {
			return fmt.Errorf("decode board deleted notification: %w", err)
		}
		if deleted.BoardID <= 0 || deleted.MemberIDs == nil || slices.Contains(deleted.MemberIDs, uuid.Nil) {
			return fmt.Errorf("broadcast board deleted notification: incomplete or invalid payload")
		}
		listed = deleted.MemberIDs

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
	for _, id := range listed {
		recipients[id] = struct{}{}
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	// A client whose buffer is full is too slow to keep up: it is dropped
	// and reconciles through the REST API when it reconnects.
	var slow []*WebSocketClient
	deliver := func(client *WebSocketClient) {
		select {
		case client.send <- message:
		default:
			slow = append(slow, client)
		}
	}
	for client := range h.admins {
		deliver(client)
	}
	for userID := range recipients {
		for client := range h.byUser[userID] {
			deliver(client)
		}
	}
	for _, client := range slow {
		h.removeLocked(client)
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
