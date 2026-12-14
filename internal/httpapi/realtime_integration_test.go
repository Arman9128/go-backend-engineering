package httpapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/redis/go-redis/v9"

	"github.com/Arman9128/go-backend-engineering/internal/config"
	"github.com/Arman9128/go-backend-engineering/internal/outbox"
	"github.com/Arman9128/go-backend-engineering/internal/queue"
)

// The realtime tests run the whole notification path: a request commits a
// change and its outbox event, the outbox publisher sends the event to Redis
// Pub/Sub, a subscriber hands it to the WebSocket hub, and the hub writes it
// to the connected browsers that may see it.

type realtimeEvent struct {
	EventID   int64           `json:"event_id"`
	EventType string          `json:"event_type"`
	Payload   json.RawMessage `json:"payload"`
	BoardID   int64           `json:"-"`
	TaskID    int64           `json:"-"`
}

func (e realtimeEvent) String() string {
	return fmt.Sprintf("%s(board %d, task %d)", e.EventType, e.BoardID, e.TaskID)
}

type realtimePipeline struct {
	env       *authzEnv
	publisher *outbox.Publisher
	published int
	forwarded atomic.Int64
}

// newRealtimePipeline starts the Redis subscriber that feeds the hub, on a
// channel of the test's own so that a running API is not reached.
func newRealtimePipeline(t *testing.T, env *authzEnv) *realtimePipeline {
	t.Helper()
	if os.Getenv("REDIS_INTEGRATION") != "1" {
		t.Skip("set REDIS_INTEGRATION=1 to run Redis integration tests")
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	redisClient, err := queue.NewRedisClient(cfg.RedisAddr)
	if err != nil {
		t.Fatalf("connect to Redis: %v", err)
	}
	t.Cleanup(func() { redisClient.Close() })

	suffix := strconv.FormatInt(time.Now().UnixNano(), 10)
	stream := "test:realtime:" + suffix
	channel := stream + ":status"
	rawRedis := redis.NewClient(&redis.Options{Addr: cfg.RedisAddr})
	t.Cleanup(func() {
		if err := rawRedis.Del(context.Background(), stream).Err(); err != nil {
			t.Errorf("delete test stream: %v", err)
		}
		rawRedis.Close()
	})

	pubsub, err := redisClient.SubscribeNotifications(context.Background(), channel)
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	t.Cleanup(func() { pubsub.Close() })

	p := &realtimePipeline{env: env, publisher: outbox.NewPublisher(env.db, redisClient, stream)}
	if err := p.publisher.SetNotificationChannel(channel); err != nil {
		t.Fatalf("SetNotificationChannel: %v", err)
	}

	go func() {
		for message := range pubsub.Channel() {
			var event realtimeEvent
			if err := json.Unmarshal([]byte(message.Payload), &event); err != nil {
				t.Errorf("decode notification: %v", err)
			} else if err := env.hub.Broadcast(event.EventID, event.EventType, event.Payload); err != nil {
				t.Errorf("broadcast %s: %v", event.EventType, err)
			}
			p.forwarded.Add(1)
		}
	}()
	return p
}

// flush publishes every pending outbox event and waits until the hub has
// broadcast them all.
func (p *realtimePipeline) flush() {
	t := p.env.t
	t.Helper()
	for {
		processed, err := p.publisher.PublishNext(context.Background())
		if err != nil {
			t.Fatalf("publish outbox event: %v", err)
		}
		if !processed {
			break
		}
		p.published++
	}
	deadline := time.Now().Add(10 * time.Second)
	for p.forwarded.Load() < int64(p.published) {
		if time.Now().After(deadline) {
			t.Fatalf("hub broadcast %d of %d events", p.forwarded.Load(), p.published)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

type realtimeClient struct {
	role   string
	events chan realtimeEvent
}

// connect opens a WebSocket as the role and waits until the hub has
// registered it, so that no later event can be missed.
func (p *realtimePipeline) connect(role string) *realtimeClient {
	t := p.env.t
	t.Helper()
	before := p.env.hub.ClientCount()

	wsURL := "ws" + strings.TrimPrefix(p.env.server.URL, "http") + "/ws"
	conn, _, err := websocket.Dial(context.Background(), wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{
			"Origin": {authzOrigin},
			"Cookie": {"session=" + p.env.sessions[role]},
		},
	})
	if err != nil {
		t.Fatalf("connect %s: %v", role, err)
	}
	t.Cleanup(func() { conn.CloseNow() })

	client := &realtimeClient{role: role, events: make(chan realtimeEvent, 256)}
	go func() {
		defer close(client.events)
		for {
			_, data, err := conn.Read(context.Background())
			if err != nil {
				return
			}
			var event realtimeEvent
			if err := json.Unmarshal(data, &event); err != nil {
				t.Errorf("%s: decode event: %v", role, err)
				return
			}
			var refs struct {
				ID      int64 `json:"id"`
				BoardID int64 `json:"board_id"`
			}
			if err := json.Unmarshal(event.Payload, &refs); err != nil {
				t.Errorf("%s: decode %s payload: %v", role, event.EventType, err)
				return
			}
			event.BoardID = refs.BoardID
			if strings.HasPrefix(event.EventType, "task.") {
				event.TaskID = refs.ID
			}
			client.events <- event
		}
	}()

	deadline := time.Now().Add(5 * time.Second)
	for p.env.hub.ClientCount() <= before {
		if time.Now().After(deadline) {
			t.Fatalf("%s's WebSocket was not registered", role)
		}
		time.Sleep(5 * time.Millisecond)
	}
	return client
}

// until reads events up to and including the first one that stop matches.
func (c *realtimeClient) until(t *testing.T, stop func(realtimeEvent) bool) []realtimeEvent {
	t.Helper()
	var received []realtimeEvent
	timeout := time.After(10 * time.Second)
	for {
		select {
		case event, open := <-c.events:
			if !open {
				t.Fatalf("%s's WebSocket closed after %v", c.role, received)
			}
			received = append(received, event)
			if stop(event) {
				return received
			}
		case <-timeout:
			t.Fatalf("%s did not receive the last expected event; got %v", c.role, received)
		}
	}
}

func eventIs(eventType string, boardID, taskID int64) func(realtimeEvent) bool {
	return func(e realtimeEvent) bool {
		return e.EventType == eventType && e.BoardID == boardID && (taskID == 0 || e.TaskID == taskID)
	}
}

func onBoard(events []realtimeEvent, boardID int64) []string {
	var result []string
	for _, event := range events {
		if event.BoardID == boardID {
			result = append(result, event.String())
		}
	}
	return result
}

func TestRealtimeEventsReachBoardMembersOnly(t *testing.T) {
	env := newAuthzEnv(t)
	pipeline := newRealtimePipeline(t, env)
	f := env.newFixture()
	// The fixture's own events go out before anyone listens.
	pipeline.flush()

	clients := map[string]*realtimeClient{}
	for _, role := range authzRoles[:5] {
		clients[role] = pipeline.connect(role)
	}
	board := fmt.Sprintf("/boards/%d", f.BoardID)

	// Changes on the shared board, by the editor and the owner.
	work := env.createTask(roleEditor, map[string]any{"board_id": f.BoardID, "name": "Live"})
	taskPath := fmt.Sprintf("/tasks/%d", work.ID)
	env.must(roleEditor, http.MethodPatch, taskPath, map[string]any{"name": "Live 2", "description": "", "priority": "high"}, http.StatusNoContent, nil)
	env.must(roleEditor, http.MethodPatch, fmt.Sprintf("%s/tasks/%d/move", board, work.ID), map[string]any{"status_id": f.OtherStatus, "task_ids": []int64{work.ID}}, http.StatusOK, nil)
	env.must(roleEditor, http.MethodPost, taskPath+"/comments", map[string]any{"body": "Looks good"}, http.StatusCreated, nil)
	env.must(roleOwner, http.MethodPost, board+"/statuses", map[string]any{"name": "Review", "color": "#16a34a"}, http.StatusCreated, nil)
	env.must(roleOwner, http.MethodPost, board+"/labels", map[string]any{"name": "ui", "color": "#0ea5e9"}, http.StatusCreated, nil)
	env.must(roleOwner, http.MethodPatch, board, map[string]any{"name": "Renamed"}, http.StatusOK, nil)
	env.must(roleEditor, http.MethodDelete, taskPath, nil, http.StatusNoContent, nil)
	// The API publishes every half second; flushing stands for that.
	pipeline.flush()

	// The viewer leaves the board; later changes no longer reach them.
	env.must(roleOwner, http.MethodDelete, fmt.Sprintf("%s/members/%s", board, env.userIDs[roleViewer]), nil, http.StatusNoContent, nil)
	afterLeaving := env.createTask(roleEditor, map[string]any{"board_id": f.BoardID, "name": "After the viewer left"})
	pipeline.flush()

	// Changes on boards of their own end the viewer's and the outsider's
	// streams.
	viewerOwn := env.createTask(roleViewer, map[string]any{"name": "Viewer's own"})
	outsiderOwn := env.createTask(roleOutsider, map[string]any{"name": "Outsider's own"})
	// Deleting the board ends everyone else's.
	env.must(roleOwner, http.MethodDelete, board, nil, http.StatusNoContent, nil)
	pipeline.flush()

	shared := []string{
		realtimeEvent{EventType: "task.created", BoardID: f.BoardID, TaskID: work.ID}.String(),
		realtimeEvent{EventType: "task.updated", BoardID: f.BoardID, TaskID: work.ID}.String(),
		realtimeEvent{EventType: "task.moved", BoardID: f.BoardID, TaskID: work.ID}.String(),
		realtimeEvent{EventType: "task.comments_changed", BoardID: f.BoardID, TaskID: work.ID}.String(),
		realtimeEvent{EventType: "board.workflow_changed", BoardID: f.BoardID}.String(),
		realtimeEvent{EventType: "board.labels_changed", BoardID: f.BoardID}.String(),
		realtimeEvent{EventType: "board.updated", BoardID: f.BoardID}.String(),
		realtimeEvent{EventType: "task.deleted", BoardID: f.BoardID, TaskID: work.ID}.String(),
	}
	later := []string{
		realtimeEvent{EventType: "task.created", BoardID: f.BoardID, TaskID: afterLeaving.ID}.String(),
		realtimeEvent{EventType: "board.deleted", BoardID: f.BoardID}.String(),
	}
	boardDeleted := eventIs("board.deleted", f.BoardID, 0)

	var adminEvents []realtimeEvent
	for _, role := range []string{roleOwner, roleEditor, roleAdmin} {
		events := clients[role].until(t, boardDeleted)
		if role == roleAdmin {
			adminEvents = events
		}
		if got, want := onBoard(events, f.BoardID), append(slices.Clone(shared), later...); !slices.Equal(got, want) {
			t.Errorf("%s received on the shared board:\n  %v\nwant\n  %v", role, got, want)
		}
		if role != roleAdmin && len(onBoard(events, f.BoardID)) != len(events) {
			t.Errorf("%s received events of other boards: %v", role, events)
		}
	}

	viewerEvents := clients[roleViewer].until(t, eventIs("task.created", viewerOwn.BoardID, viewerOwn.ID))
	if got := onBoard(viewerEvents, f.BoardID); !slices.Equal(got, shared) {
		t.Errorf("viewer received on the shared board:\n  %v\nwant only the changes before leaving\n  %v", got, shared)
	}
	outsiderEvents := clients[roleOutsider].until(t, eventIs("task.created", outsiderOwn.BoardID, outsiderOwn.ID))
	if len(outsiderEvents) != 1 {
		t.Errorf("outsider received %v, want only the change on their own board", outsiderEvents)
	}

	// The administrator also sees the changes on the other boards.
	for _, own := range []apiTask{viewerOwn, outsiderOwn} {
		if !slices.ContainsFunc(adminEvents, eventIs("task.created", own.BoardID, own.ID)) {
			t.Errorf("admin did not receive the creation of task %d: %v", own.ID, adminEvents)
		}
	}
}

// Archiving and restoring a task reach the board's members and the
// administrator, in order, and nobody else.
func TestRealtimeArchiveEventsReachBoardMembersOnly(t *testing.T) {
	env := newAuthzEnv(t)
	pipeline := newRealtimePipeline(t, env)
	f := env.newFixture()
	pipeline.flush()

	clients := map[string]*realtimeClient{}
	for _, role := range authzRoles[:5] {
		clients[role] = pipeline.connect(role)
	}

	work := env.createTask(roleEditor, map[string]any{"board_id": f.BoardID, "name": "To archive"})
	env.must(roleEditor, http.MethodPost, fmt.Sprintf("/tasks/%d/archive", work.ID), nil, http.StatusOK, nil)
	env.must(roleOwner, http.MethodPost, fmt.Sprintf("/tasks/%d/restore", work.ID), nil, http.StatusOK, nil)
	// Changes on boards of their own end the outsider's stream.
	outsiderOwn := env.createTask(roleOutsider, map[string]any{"name": "Outsider's own"})
	pipeline.flush()

	want := []string{
		realtimeEvent{EventType: "task.created", BoardID: f.BoardID, TaskID: work.ID}.String(),
		realtimeEvent{EventType: "task.archived", BoardID: f.BoardID, TaskID: work.ID}.String(),
		realtimeEvent{EventType: "task.restored", BoardID: f.BoardID, TaskID: work.ID}.String(),
	}
	for _, role := range []string{roleOwner, roleEditor, roleViewer, roleAdmin} {
		events := clients[role].until(t, eventIs("task.restored", f.BoardID, work.ID))
		if got := onBoard(events, f.BoardID); !slices.Equal(got, want) {
			t.Errorf("%s received:\n  %v\nwant\n  %v", role, got, want)
		}
		for _, event := range events {
			if event.EventType != "task.archived" && event.EventType != "task.restored" {
				continue
			}
			var payload map[string]any
			if err := json.Unmarshal(event.Payload, &payload); err != nil {
				t.Fatalf("decode %s: %v", event.EventType, err)
			}
			if payload["status_id"] != float64(f.InitialStatus) {
				t.Errorf("%s payload = %v, want the initial status", event.EventType, payload)
			}
			if event.EventType == "task.archived" && payload["archived_by"] != env.userIDs[roleEditor] {
				t.Errorf("task.archived payload = %v, want archived by the editor", payload)
			}
			if event.EventType == "task.restored" && payload["position"] == nil {
				t.Errorf("task.restored payload = %v, want a position", payload)
			}
		}
	}
	outsiderEvents := clients[roleOutsider].until(t, eventIs("task.created", outsiderOwn.BoardID, outsiderOwn.ID))
	if len(outsiderEvents) != 1 {
		t.Errorf("outsider received %v, want only the change on their own board", outsiderEvents)
	}
}

// The hub looks up a board's members when it delivers an event, not when
// the change is committed. An event still in the outbox when a member leaves
// therefore no longer reaches them: access that was taken away is not
// extended by a delivery delay.
func TestRealtimeRecipientsAreResolvedAtDelivery(t *testing.T) {
	env := newAuthzEnv(t)
	pipeline := newRealtimePipeline(t, env)
	f := env.newFixture()
	pipeline.flush()

	viewer := pipeline.connect(roleViewer)
	editor := pipeline.connect(roleEditor)

	pending := env.createTask(roleEditor, map[string]any{"board_id": f.BoardID, "name": "Pending"})
	env.must(roleOwner, http.MethodDelete, fmt.Sprintf("/boards/%d/members/%s", f.BoardID, env.userIDs[roleViewer]), nil, http.StatusNoContent, nil)
	own := env.createTask(roleViewer, map[string]any{"name": "Viewer's own"})
	pipeline.flush()

	events := viewer.until(t, eventIs("task.created", own.BoardID, own.ID))
	if got := onBoard(events, f.BoardID); len(got) != 0 {
		t.Errorf("viewer received %v after leaving the board", got)
	}
	editor.until(t, eventIs("task.created", f.BoardID, pending.ID))
}
