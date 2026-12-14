package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Arman9128/go-backend-engineering/internal/identity"
)

func TestWebSocketHubBroadcastsOnlyToTaskOwner(t *testing.T) {
	hub := NewWebSocketHub()
	ownerID := uuid.New()

	owner, err := hub.Register(identity.User{ID: ownerID, Role: identity.RoleUser})
	if err != nil {
		t.Fatalf("register owner: %v", err)
	}
	other, err := hub.Register(identity.User{ID: uuid.New(), Role: identity.RoleUser})
	if err != nil {
		t.Fatalf("register other user: %v", err)
	}
	defer hub.Unregister(owner)
	defer hub.Unregister(other)

	payload, err := json.Marshal(taskUpdatedPayload{
		ID:     42,
		UserID: &ownerID,
		Name:   "renamed",
	})
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}

	if err := hub.Broadcast(7, "task.updated", payload); err != nil {
		t.Fatalf("broadcast event: %v", err)
	}

	select {
	case message := <-owner.Messages():
		var envelope statusNotificationEnvelope
		if err := json.Unmarshal(message, &envelope); err != nil {
			t.Fatalf("decode owner notification: %v", err)
		}
		if envelope.EventID != 7 || envelope.EventType != "task.updated" {
			t.Errorf("unexpected envelope: %+v", envelope)
		}
	case <-other.Messages():
		t.Fatal("notification was delivered to another user")
	default:
		t.Fatal("owner did not receive notification")
	}

	if len(other.Messages()) != 0 {
		t.Fatal("another user received an unexpected notification")
	}
}

func TestWebSocketHubAdminReceivesUnownedTaskEvent(t *testing.T) {
	hub := NewWebSocketHub()

	admin, err := hub.Register(identity.User{ID: uuid.New(), Role: identity.RoleAdmin})
	if err != nil {
		t.Fatalf("register admin: %v", err)
	}
	defer hub.Unregister(admin)

	payload := []byte(`{
		"id": 99,
		"user_id": null,
		"name": "renamed"
	}`)

	if err := hub.Broadcast(8, "task.updated", payload); err != nil {
		t.Fatalf("broadcast event: %v", err)
	}

	select {
	case <-admin.Messages():
	default:
		t.Fatal("admin did not receive unowned task event")
	}
}

func TestWebSocketHubRejectsInvalidNotifications(t *testing.T) {
	hub := NewWebSocketHub()

	tests := []struct {
		name      string
		eventID   int64
		eventType string
		payload   []byte
	}{
		{
			name:      "invalid event ID",
			eventID:   0,
			eventType: "task.updated",
			payload:   []byte(`{"id":1,"name":"renamed"}`),
		},
		{
			name:      "unsupported event type",
			eventID:   1,
			eventType: "task.created",
			payload:   []byte(`{}`),
		},
		{
			name:      "invalid JSON",
			eventID:   1,
			eventType: "task.updated",
			payload:   []byte(`{`),
		},
		{
			name:      "incomplete payload",
			eventID:   1,
			eventType: "task.updated",
			payload:   []byte(`{"id":1}`),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := hub.Broadcast(test.eventID, test.eventType, test.payload); err == nil {
				t.Fatal("expected notification to be rejected")
			}
		})
	}
}

func TestWebSocketHubBroadcastsTaskCreatedOnlyToOwner(t *testing.T) {
	hub := NewWebSocketHub()
	ownerID := uuid.New()

	owner, err := hub.Register(identity.User{ID: ownerID, Role: identity.RoleUser})
	if err != nil {
		t.Fatalf("register owner: %v", err)
	}
	other, err := hub.Register(identity.User{ID: uuid.New(), Role: identity.RoleUser})
	if err != nil {
		t.Fatalf("register other user: %v", err)
	}
	defer hub.Unregister(owner)
	defer hub.Unregister(other)

	payload, err := json.Marshal(taskCreatedPayload{
		ID:          123,
		UserID:      &ownerID,
		Name:        "created-task",
		Description: "Created task description",
		StatusID:    1,
		CreatedAt:   time.Date(2026, time.December, 5, 10, 0, 0, 0, time.UTC),
		Labels:      []json.RawMessage{json.RawMessage(`{"id":1,"name":"integration","color":"#5b67e8"}`)},
	})
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}

	if err := hub.Broadcast(9, "task.created", payload); err != nil {
		t.Fatalf("broadcast event: %v", err)
	}

	select {
	case message := <-owner.Messages():
		var envelope statusNotificationEnvelope
		if err := json.Unmarshal(message, &envelope); err != nil {
			t.Fatalf("decode owner notification: %v", err)
		}
		if envelope.EventID != 9 || envelope.EventType != "task.created" {
			t.Errorf("unexpected envelope: %+v", envelope)
		}
		var created taskCreatedPayload
		if err := json.Unmarshal(envelope.Payload, &created); err != nil {
			t.Fatalf("decode created payload: %v", err)
		}
		if created.ID != 123 || created.Name != "created-task" || created.Description != "Created task description" {
			t.Errorf("unexpected created task: %+v", created)
		}
	default:
		t.Fatal("owner did not receive task.created notification")
	}

	if len(other.Messages()) != 0 {
		t.Fatal("another user received task.created notification")
	}
}

func TestWebSocketHubAdminReceivesUnownedCreatedTaskEvent(t *testing.T) {
	hub := NewWebSocketHub()

	admin, err := hub.Register(identity.User{ID: uuid.New(), Role: identity.RoleAdmin})
	if err != nil {
		t.Fatalf("register admin: %v", err)
	}
	defer hub.Unregister(admin)

	payload := []byte(`{
                "id": 99,
                "user_id": null,
                "name": "internal-task",
                "status_id": 1,
                "created_at": "2026-12-05T10:00:00Z",
                "labels": []
        }`)

	if err := hub.Broadcast(10, "task.created", payload); err != nil {
		t.Fatalf("broadcast event: %v", err)
	}

	select {
	case <-admin.Messages():
	default:
		t.Fatal("admin did not receive unowned task.created event")
	}
}

func TestWebSocketHubRejectsInvalidCreatedTaskPayloads(t *testing.T) {
	tests := []struct {
		name    string
		payload string
	}{
		{"invalid ID", `{"id":0,"name":"task","status_id":1,"created_at":"2026-12-05T10:00:00Z","labels":[]}`},
		{"missing name", `{"id":1,"name":" ","status_id":1,"created_at":"2026-12-05T10:00:00Z","labels":[]}`},
		{"missing status", `{"id":1,"name":"task","status_id":0,"created_at":"2026-12-05T10:00:00Z","labels":[]}`},
		{"missing created_at", `{"id":1,"name":"task","status_id":1,"labels":[]}`},
		{"null labels", `{"id":1,"name":"task","status_id":1,"created_at":"2026-12-05T10:00:00Z","labels":null}`},
		{"nil owner UUID", `{"id":1,"user_id":"00000000-0000-0000-0000-000000000000","name":"task","status_id":1,"created_at":"2026-12-05T10:00:00Z","labels":[]}`},
	}

	hub := NewWebSocketHub()
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := hub.Broadcast(11, "task.created", []byte(test.payload)); err == nil {
				t.Fatal("expected invalid task.created payload to be rejected")
			}
		})
	}
}

func TestWebSocketHubDisconnectsSlowClient(t *testing.T) {
	hub := NewWebSocketHub()
	client, err := hub.Register(identity.User{ID: uuid.New(), Role: identity.RoleUser})
	if err != nil {
		t.Fatalf("register client: %v", err)
	}

	payload := []byte(`{
		"id": 10,
		"user_id": "` + client.userID.String() + `",
		"name": "renamed"
	}`)

	for i := 1; i <= statusClientBufferSize+1; i++ {
		if err := hub.Broadcast(int64(i), "task.updated", payload); err != nil {
			t.Fatalf("broadcast event %d: %v", i, err)
		}
	}

	if len(hub.clients) != 0 {
		t.Fatalf("connected clients = %d, want 0", len(hub.clients))
	}

	if len(client.Messages()) != statusClientBufferSize {
		t.Fatalf("queued messages = %d, want %d", len(client.Messages()), statusClientBufferSize)
	}

	for range client.Messages() {
	}

	if _, open := <-client.Messages(); open {
		t.Fatal("slow client's message channel must be closed")
	}

	hub.Unregister(client)
}

func TestWebSocketHubRejectsInvalidUsers(t *testing.T) {
	hub := NewWebSocketHub()

	tests := []identity.User{
		{Role: identity.RoleUser},
		{ID: uuid.New(), Role: "unknown"},
	}

	for _, user := range tests {
		if _, err := hub.Register(user); err == nil {
			t.Errorf("expected registration to fail for user %+v", user)
		}
	}
}

func TestWebSocketHubBroadcastsTaskMutationsOnlyToOwner(t *testing.T) {
	for _, eventType := range []string{"task.updated", "task.deleted", "task.moved"} {
		t.Run(eventType, func(t *testing.T) {
			hub := NewWebSocketHub()
			ownerID := uuid.New()

			owner, err := hub.Register(identity.User{ID: ownerID, Role: identity.RoleUser})
			if err != nil {
				t.Fatalf("register owner: %v", err)
			}
			other, err := hub.Register(identity.User{ID: uuid.New(), Role: identity.RoleUser})
			if err != nil {
				t.Fatalf("register other user: %v", err)
			}
			defer hub.Unregister(owner)
			defer hub.Unregister(other)

			var payload []byte
			switch eventType {
			case "task.updated":
				payload, err = json.Marshal(taskUpdatedPayload{
					ID:          42,
					UserID:      &ownerID,
					Name:        "updated-task",
					Description: "Updated description",
				})
			case "task.moved":
				payload, err = json.Marshal(taskMovedPayload{
					ID:          42,
					UserID:      &ownerID,
					BoardID:     7,
					OldStatusID: 1,
					NewStatusID: 2,
					TaskIDs:     []int64{41, 42},
				})
			default:
				payload, err = json.Marshal(taskDeletedPayload{
					ID:     42,
					UserID: &ownerID,
				})
			}
			if err != nil {
				t.Fatalf("marshal payload: %v", err)
			}

			if err := hub.Broadcast(12, eventType, payload); err != nil {
				t.Fatalf("broadcast event: %v", err)
			}

			select {
			case message := <-owner.Messages():
				var envelope statusNotificationEnvelope
				if err := json.Unmarshal(message, &envelope); err != nil {
					t.Fatalf("decode owner notification: %v", err)
				}
				if envelope.EventID != 12 || envelope.EventType != eventType {
					t.Errorf("unexpected envelope: %+v", envelope)
				}
			default:
				t.Fatal("owner did not receive notification")
			}

			if len(other.Messages()) != 0 {
				t.Fatal("another user received an unexpected notification")
			}
		})
	}
}

func TestWebSocketHubAdminReceivesUnownedTaskMutationEvents(t *testing.T) {
	for _, eventType := range []string{"task.updated", "task.deleted", "task.moved"} {
		t.Run(eventType, func(t *testing.T) {
			hub := NewWebSocketHub()
			admin, err := hub.Register(identity.User{ID: uuid.New(), Role: identity.RoleAdmin})
			if err != nil {
				t.Fatalf("register admin: %v", err)
			}
			defer hub.Unregister(admin)

			var payload []byte
			switch eventType {
			case "task.updated":
				payload = []byte(`{"id":99,"user_id":null,"name":"internal-task","description":"Updated"}`)
			case "task.moved":
				payload = []byte(`{"id":99,"user_id":null,"board_id":3,"old_status_id":1,"new_status_id":2,"task_ids":[99]}`)
			default:
				payload = []byte(`{"id":99,"user_id":null}`)
			}

			if err := hub.Broadcast(13, eventType, payload); err != nil {
				t.Fatalf("broadcast event: %v", err)
			}

			select {
			case <-admin.Messages():
			default:
				t.Fatal("admin did not receive unowned task mutation event")
			}
		})
	}
}

func TestWebSocketHubRejectsInvalidTaskMutationPayloads(t *testing.T) {
	tests := []struct {
		name      string
		eventType string
		payload   string
	}{
		{"updated invalid ID", "task.updated", `{"id":0,"name":"task"}`},
		{"updated blank name", "task.updated", `{"id":1,"name":" "}`},
		{"updated nil owner UUID", "task.updated", `{"id":1,"user_id":"00000000-0000-0000-0000-000000000000","name":"task"}`},
		{"updated invalid JSON", "task.updated", `{`},
		{"deleted invalid ID", "task.deleted", `{"id":0}`},
		{"deleted nil owner UUID", "task.deleted", `{"id":1,"user_id":"00000000-0000-0000-0000-000000000000"}`},
		{"deleted invalid JSON", "task.deleted", `{`},
		{"moved invalid ID", "task.moved", `{"id":0,"board_id":1,"old_status_id":1,"new_status_id":2,"task_ids":[0]}`},
		{"moved invalid board", "task.moved", `{"id":1,"board_id":0,"old_status_id":1,"new_status_id":2,"task_ids":[1]}`},
		{"moved invalid status", "task.moved", `{"id":1,"board_id":1,"old_status_id":1,"new_status_id":0,"task_ids":[1]}`},
		{"moved task missing from order", "task.moved", `{"id":1,"board_id":1,"old_status_id":1,"new_status_id":2,"task_ids":[2]}`},
		{"moved nil owner UUID", "task.moved", `{"id":1,"user_id":"00000000-0000-0000-0000-000000000000","board_id":1,"old_status_id":1,"new_status_id":2,"task_ids":[1]}`},
		{"moved invalid JSON", "task.moved", `{`},
	}

	hub := NewWebSocketHub()
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := hub.Broadcast(14, test.eventType, []byte(test.payload)); err == nil {
				t.Fatal("expected invalid task mutation payload to be rejected")
			}
		})
	}
}

func TestWebSocketHubDeliversBoardEventsToAllMembers(t *testing.T) {
	hub := NewWebSocketHub()
	ownerID, memberID := uuid.New(), uuid.New()
	boardID := int64(5)
	var resolvedBoard int64
	hub.SetMembershipResolver(func(_ context.Context, id int64) ([]uuid.UUID, error) {
		resolvedBoard = id
		return []uuid.UUID{ownerID, memberID}, nil
	})

	owner, _ := hub.Register(identity.User{ID: ownerID, Role: identity.RoleUser})
	member, _ := hub.Register(identity.User{ID: memberID, Role: identity.RoleUser})
	stranger, _ := hub.Register(identity.User{ID: uuid.New(), Role: identity.RoleUser})
	defer hub.Unregister(owner)
	defer hub.Unregister(member)
	defer hub.Unregister(stranger)

	payload, err := json.Marshal(taskUpdatedPayload{ID: 42, UserID: &ownerID, BoardID: &boardID, Name: "renamed"})
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}
	if err := hub.Broadcast(9, "task.updated", payload); err != nil {
		t.Fatalf("broadcast: %v", err)
	}

	if resolvedBoard != boardID {
		t.Errorf("resolved board = %d, want %d", resolvedBoard, boardID)
	}
	if len(owner.Messages()) != 1 || len(member.Messages()) != 1 {
		t.Errorf("owner got %d, member got %d messages, want 1 each", len(owner.Messages()), len(member.Messages()))
	}
	if len(stranger.Messages()) != 0 {
		t.Error("a non-member received a board event")
	}
}

func TestWebSocketHubFallsBackToOwnerWhenMembersCannotBeResolved(t *testing.T) {
	hub := NewWebSocketHub()
	ownerID, memberID := uuid.New(), uuid.New()
	boardID := int64(5)
	hub.SetMembershipResolver(func(context.Context, int64) ([]uuid.UUID, error) {
		return nil, errors.New("database unavailable")
	})

	owner, _ := hub.Register(identity.User{ID: ownerID, Role: identity.RoleUser})
	member, _ := hub.Register(identity.User{ID: memberID, Role: identity.RoleUser})
	defer hub.Unregister(owner)
	defer hub.Unregister(member)

	payload, err := json.Marshal(taskDeletedPayload{ID: 42, UserID: &ownerID, BoardID: &boardID})
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}
	if err := hub.Broadcast(9, "task.deleted", payload); err == nil {
		t.Fatal("expected the resolver error to be reported")
	}
	if len(owner.Messages()) != 1 {
		t.Error("the owner did not receive the event")
	}
	if len(member.Messages()) != 0 {
		t.Error("a member received the event although members could not be resolved")
	}
}

func TestWebSocketHubSkipsMemberLookupForTasksWithoutBoard(t *testing.T) {
	hub := NewWebSocketHub()
	ownerID := uuid.New()
	hub.SetMembershipResolver(func(context.Context, int64) ([]uuid.UUID, error) {
		t.Error("resolver called for a task without a board")
		return nil, nil
	})

	owner, _ := hub.Register(identity.User{ID: ownerID, Role: identity.RoleUser})
	defer hub.Unregister(owner)

	payload, err := json.Marshal(taskDeletedPayload{ID: 42, UserID: &ownerID})
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}
	if err := hub.Broadcast(9, "task.deleted", payload); err != nil {
		t.Fatalf("broadcast: %v", err)
	}
	if len(owner.Messages()) != 1 {
		t.Error("the owner did not receive the event")
	}
}

func TestWebSocketHubDeliversWorkflowChangesToBoardMembers(t *testing.T) {
	hub := NewWebSocketHub()
	memberID := uuid.New()
	hub.SetMembershipResolver(func(_ context.Context, boardID int64) ([]uuid.UUID, error) {
		if boardID != 4 {
			t.Errorf("resolved board = %d, want 4", boardID)
		}
		return []uuid.UUID{memberID}, nil
	})

	member, _ := hub.Register(identity.User{ID: memberID, Role: identity.RoleUser})
	stranger, _ := hub.Register(identity.User{ID: uuid.New(), Role: identity.RoleUser})
	admin, _ := hub.Register(identity.User{ID: uuid.New(), Role: identity.RoleAdmin})
	defer hub.Unregister(member)
	defer hub.Unregister(stranger)
	defer hub.Unregister(admin)

	payload := []byte(`{"board_id":4,"actor_id":"` + uuid.NewString() + `","change":"status_created","status_id":9}`)
	if err := hub.Broadcast(11, "board.workflow_changed", payload); err != nil {
		t.Fatalf("broadcast: %v", err)
	}
	if len(member.Messages()) != 1 || len(admin.Messages()) != 1 {
		t.Errorf("member got %d, admin got %d messages, want 1 each", len(member.Messages()), len(admin.Messages()))
	}
	if len(stranger.Messages()) != 0 {
		t.Error("a non-member received a workflow change")
	}

	for _, invalid := range []string{`{"board_id":0,"change":"status_created"}`, `{"board_id":4}`, `{`} {
		if err := hub.Broadcast(12, "board.workflow_changed", []byte(invalid)); err == nil {
			t.Errorf("payload %s was accepted", invalid)
		}
	}
}

func TestWebSocketHubDeliversCommentChangesToBoardMembers(t *testing.T) {
	hub := NewWebSocketHub()
	memberID := uuid.New()
	hub.SetMembershipResolver(func(_ context.Context, boardID int64) ([]uuid.UUID, error) {
		return []uuid.UUID{memberID}, nil
	})

	member, _ := hub.Register(identity.User{ID: memberID, Role: identity.RoleUser})
	stranger, _ := hub.Register(identity.User{ID: uuid.New(), Role: identity.RoleUser})
	defer hub.Unregister(member)
	defer hub.Unregister(stranger)

	payload := []byte(`{"id":5,"user_id":null,"board_id":4,"comment_id":9,"change":"added","comment_count":1}`)
	if err := hub.Broadcast(21, "task.comments_changed", payload); err != nil {
		t.Fatalf("broadcast: %v", err)
	}
	if len(member.Messages()) != 1 || len(stranger.Messages()) != 0 {
		t.Errorf("member got %d, stranger got %d messages", len(member.Messages()), len(stranger.Messages()))
	}

	for _, invalid := range []string{
		`{"id":0,"board_id":4,"comment_id":9,"change":"added","comment_count":1}`,
		`{"id":5,"board_id":4,"comment_id":0,"change":"added","comment_count":1}`,
		`{"id":5,"board_id":4,"comment_id":9,"change":"edited","comment_count":1}`,
		`{"id":5,"board_id":4,"comment_id":9,"change":"added"}`,
	} {
		if err := hub.Broadcast(22, "task.comments_changed", []byte(invalid)); err == nil {
			t.Errorf("payload %s was accepted", invalid)
		}
	}
}

func TestWebSocketHubDeliversBoardEvents(t *testing.T) {
	hub := NewWebSocketHub()
	memberID, formerID := uuid.New(), uuid.New()
	hub.SetMembershipResolver(func(_ context.Context, boardID int64) ([]uuid.UUID, error) {
		if boardID == 4 {
			return []uuid.UUID{memberID}, nil
		}
		return nil, nil
	})

	member, _ := hub.Register(identity.User{ID: memberID, Role: identity.RoleUser})
	former, _ := hub.Register(identity.User{ID: formerID, Role: identity.RoleUser})
	stranger, _ := hub.Register(identity.User{ID: uuid.New(), Role: identity.RoleUser})
	defer hub.Unregister(member)
	defer hub.Unregister(former)
	defer hub.Unregister(stranger)

	if err := hub.Broadcast(30, "board.updated", []byte(`{"board_id":4,"name":"Renamed"}`)); err != nil {
		t.Fatalf("broadcast rename: %v", err)
	}
	if len(member.Messages()) != 1 || len(former.Messages()) != 0 || len(stranger.Messages()) != 0 {
		t.Fatalf("rename reached member %d, former %d, stranger %d",
			len(member.Messages()), len(former.Messages()), len(stranger.Messages()))
	}

	// A deleted board has no members left: the payload lists them.
	payload := fmt.Sprintf(`{"board_id":7,"member_ids":[%q]}`, formerID)
	if err := hub.Broadcast(31, "board.deleted", []byte(payload)); err != nil {
		t.Fatalf("broadcast delete: %v", err)
	}
	if len(former.Messages()) != 1 || len(stranger.Messages()) != 0 {
		t.Errorf("delete reached former %d, stranger %d", len(former.Messages()), len(stranger.Messages()))
	}

	for eventType, invalid := range map[string]string{
		"board.updated": `{"board_id":4,"name":" "}`,
		"board.deleted": `{"board_id":7}`,
	} {
		if err := hub.Broadcast(32, eventType, []byte(invalid)); err == nil {
			t.Errorf("%s payload %s was accepted", eventType, invalid)
		}
	}
	if err := hub.Broadcast(33, "board.deleted", []byte(`{"board_id":7,"member_ids":["00000000-0000-0000-0000-000000000000"]}`)); err == nil {
		t.Error("board.deleted with a nil member was accepted")
	}
}

func TestWebSocketHubDeliversLabelChangesToBoardMembers(t *testing.T) {
	hub := NewWebSocketHub()
	memberID := uuid.New()
	hub.SetMembershipResolver(func(context.Context, int64) ([]uuid.UUID, error) {
		return []uuid.UUID{memberID}, nil
	})
	member, _ := hub.Register(identity.User{ID: memberID, Role: identity.RoleUser})
	stranger, _ := hub.Register(identity.User{ID: uuid.New(), Role: identity.RoleUser})
	defer hub.Unregister(member)
	defer hub.Unregister(stranger)

	if err := hub.Broadcast(40, "board.labels_changed", []byte(`{"board_id":4,"label_id":2,"change":"created"}`)); err != nil {
		t.Fatalf("broadcast: %v", err)
	}
	if len(member.Messages()) != 1 || len(stranger.Messages()) != 0 {
		t.Errorf("member got %d, stranger got %d messages", len(member.Messages()), len(stranger.Messages()))
	}
	if err := hub.Broadcast(41, "board.labels_changed", []byte(`{"board_id":4,"label_id":2,"change":"renamed"}`)); err == nil {
		t.Error("unknown change was accepted")
	}
}

func TestWebSocketHubDeliversArchiveEventsToBoardMembers(t *testing.T) {
	hub := NewWebSocketHub()
	memberID, ownerID := uuid.New(), uuid.New()
	hub.SetMembershipResolver(func(_ context.Context, boardID int64) ([]uuid.UUID, error) {
		if boardID != 4 {
			t.Errorf("resolved board = %d, want 4", boardID)
		}
		return []uuid.UUID{memberID}, nil
	})

	member, _ := hub.Register(identity.User{ID: memberID, Role: identity.RoleUser})
	// The task's creator is no longer a member: archive events follow the
	// board's membership only.
	formerOwner, _ := hub.Register(identity.User{ID: ownerID, Role: identity.RoleUser})
	stranger, _ := hub.Register(identity.User{ID: uuid.New(), Role: identity.RoleUser})
	admin, _ := hub.Register(identity.User{ID: uuid.New(), Role: identity.RoleAdmin})
	defer hub.Unregister(member)
	defer hub.Unregister(formerOwner)
	defer hub.Unregister(stranger)
	defer hub.Unregister(admin)

	events := map[string]string{
		"task.archived": fmt.Sprintf(`{"id":5,"user_id":%q,"board_id":4,"status_id":2,"archived_at":"2026-12-14T10:00:00Z","archived_by":%q}`,
			ownerID, memberID),
		"task.restored": fmt.Sprintf(`{"id":5,"user_id":%q,"board_id":4,"status_id":2,"position":0}`, ownerID),
	}
	eventID := int64(50)
	for eventType, payload := range events {
		eventID++
		if err := hub.Broadcast(eventID, eventType, []byte(payload)); err != nil {
			t.Fatalf("broadcast %s: %v", eventType, err)
		}
		for client, want := range map[*WebSocketClient]int{member: 1, admin: 1, formerOwner: 0, stranger: 0} {
			if got := len(client.Messages()); got != want {
				t.Errorf("%s: client of user %s got %d messages, want %d", eventType, client.userID, got, want)
			}
		}
		for _, client := range []*WebSocketClient{member, admin} {
			var envelope statusNotificationEnvelope
			if err := json.Unmarshal(<-client.Messages(), &envelope); err != nil {
				t.Fatalf("decode %s: %v", eventType, err)
			}
			if envelope.EventType != eventType || envelope.EventID != eventID {
				t.Errorf("envelope = %+v, want %s #%d", envelope, eventType, eventID)
			}
		}
	}
}

func TestWebSocketHubRejectsInvalidArchivePayloads(t *testing.T) {
	actor := uuid.NewString()
	tests := []struct {
		name      string
		eventType string
		payload   string
	}{
		{"archived invalid JSON", "task.archived", `{`},
		{"archived invalid ID", "task.archived", `{"id":0,"board_id":4,"status_id":2,"archived_at":"2026-12-14T10:00:00Z","archived_by":"` + actor + `"}`},
		{"archived without board", "task.archived", `{"id":5,"status_id":2,"archived_at":"2026-12-14T10:00:00Z","archived_by":"` + actor + `"}`},
		{"archived without status", "task.archived", `{"id":5,"board_id":4,"archived_at":"2026-12-14T10:00:00Z","archived_by":"` + actor + `"}`},
		{"archived without time", "task.archived", `{"id":5,"board_id":4,"status_id":2,"archived_by":"` + actor + `"}`},
		{"archived without actor", "task.archived", `{"id":5,"board_id":4,"status_id":2,"archived_at":"2026-12-14T10:00:00Z"}`},
		{"archived nil owner UUID", "task.archived", `{"id":5,"user_id":"00000000-0000-0000-0000-000000000000","board_id":4,"status_id":2,"archived_at":"2026-12-14T10:00:00Z","archived_by":"` + actor + `"}`},
		{"restored invalid JSON", "task.restored", `{`},
		{"restored invalid ID", "task.restored", `{"id":0,"board_id":4,"status_id":2,"position":0}`},
		{"restored without board", "task.restored", `{"id":5,"status_id":2,"position":0}`},
		{"restored without status", "task.restored", `{"id":5,"board_id":4,"position":0}`},
		{"restored without position", "task.restored", `{"id":5,"board_id":4,"status_id":2}`},
		{"restored negative position", "task.restored", `{"id":5,"board_id":4,"status_id":2,"position":-1}`},
		{"restored nil owner UUID", "task.restored", `{"id":5,"user_id":"00000000-0000-0000-0000-000000000000","board_id":4,"status_id":2,"position":0}`},
	}

	hub := NewWebSocketHub()
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := hub.Broadcast(60, test.eventType, []byte(test.payload)); err == nil {
				t.Fatal("expected invalid archive payload to be rejected")
			}
		})
	}
}

func TestWebSocketHubClientCount(t *testing.T) {
	hub := NewWebSocketHub()
	first, err := hub.Register(identity.User{ID: uuid.New(), Role: identity.RoleUser})
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	second, err := hub.Register(identity.User{ID: uuid.New(), Role: identity.RoleAdmin})
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	if got := hub.ClientCount(); got != 2 {
		t.Errorf("ClientCount = %d, want 2", got)
	}
	hub.Unregister(first)
	hub.Unregister(first)
	if got := hub.ClientCount(); got != 1 {
		t.Errorf("ClientCount after unregistering = %d, want 1", got)
	}
	hub.Unregister(second)
	if got := hub.ClientCount(); got != 0 {
		t.Errorf("ClientCount = %d, want 0", got)
	}
}

func TestWebSocketHubIndexesClientsByUser(t *testing.T) {
	hub := NewWebSocketHub()
	ownerID := uuid.New()
	adminID := uuid.New()

	register := func(id uuid.UUID, role string) *WebSocketClient {
		t.Helper()
		client, err := hub.Register(identity.User{ID: id, Role: role})
		if err != nil {
			t.Fatalf("register %s: %v", role, err)
		}
		return client
	}
	// The owner has two tabs open; the administrator is also a board
	// member, and must still get each event once.
	firstTab := register(ownerID, identity.RoleUser)
	secondTab := register(ownerID, identity.RoleUser)
	admin := register(adminID, identity.RoleAdmin)
	other := register(uuid.New(), identity.RoleUser)
	defer hub.Unregister(other)
	defer hub.Unregister(admin)

	hub.SetMembershipResolver(func(context.Context, int64) ([]uuid.UUID, error) {
		return []uuid.UUID{ownerID, adminID}, nil
	})

	boardID := int64(5)
	payload, err := json.Marshal(taskUpdatedPayload{ID: 42, UserID: &ownerID, BoardID: &boardID, Name: "renamed"})
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}
	if err := hub.Broadcast(1, "task.updated", payload); err != nil {
		t.Fatalf("broadcast: %v", err)
	}

	for client, want := range map[*WebSocketClient]int{firstTab: 1, secondTab: 1, admin: 1, other: 0} {
		if got := len(client.Messages()); got != want {
			t.Errorf("client of user %s got %d messages, want %d", client.userID, got, want)
		}
	}

	hub.Unregister(firstTab)
	hub.Unregister(secondTab)
	hub.mu.Lock()
	_, indexed := hub.byUser[ownerID]
	hub.mu.Unlock()
	if indexed {
		t.Fatal("user without clients is still indexed")
	}
	if err := hub.Broadcast(2, "task.updated", payload); err != nil {
		t.Fatalf("broadcast after unregister: %v", err)
	}
	if got := hub.ClientCount(); got != 2 {
		t.Fatalf("ClientCount = %d, want 2", got)
	}
}
