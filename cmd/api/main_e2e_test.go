package main

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/redis/go-redis/v9"

	"github.com/Arman9128/go-backend-engineering/internal/config"
	"github.com/Arman9128/go-backend-engineering/internal/database"
	"github.com/Arman9128/go-backend-engineering/internal/queue"
)

// TestUserWorkflowEndToEnd runs the whole application as main does (HTTP
// API, outbox publisher, worker pool, WebSocket notifications, session
// cleanup) against a database of its own, and goes through what two people
// do with it: one signs up and sets up a board, invites the other by email,
// and both work on a task while seeing each other's changes live.
//
// It shares the Redis server with a development API that may be running,
// so its streams, consumer group, notification channel and rate limit keys
// carry a prefix of their own.
func TestUserWorkflowEndToEnd(t *testing.T) {
	if os.Getenv("POSTGRES_INTEGRATION") != "1" || os.Getenv("REDIS_INTEGRATION") != "1" {
		t.Skip("set POSTGRES_INTEGRATION=1 and REDIS_INTEGRATION=1 to run")
	}
	app := startApp(t)

	// Alice signs up, signs out and signs in again.
	alice := app.newUser()
	alice.call(http.MethodPost, "/auth/register", map[string]any{
		"email": "alice@e2e.example.com", "name": "Alice", "password": "alice-long-password",
	}, http.StatusCreated, nil)
	alice.call(http.MethodPost, "/auth/logout", nil, http.StatusNoContent, nil)
	alice.call(http.MethodGet, "/boards", nil, http.StatusUnauthorized, nil)
	alice.call(http.MethodPost, "/auth/login", map[string]any{
		"email": "alice@e2e.example.com", "password": "wrong-password",
	}, http.StatusUnauthorized, nil)
	alice.call(http.MethodPost, "/auth/login", map[string]any{
		"email": "alice@e2e.example.com", "password": "alice-long-password",
	}, http.StatusOK, nil)
	var me struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	alice.call(http.MethodGet, "/auth/me", nil, http.StatusOK, &me)
	if me.Name != "Alice" {
		t.Fatalf("signed in as %+v", me)
	}

	// She sets up a board with its workflow and a label.
	var board struct {
		ID   int64  `json:"id"`
		Role string `json:"role"`
	}
	alice.call(http.MethodPost, "/boards", map[string]any{"name": "Launch"}, http.StatusCreated, &board)
	var statuses struct {
		Items []struct {
			ID        int64  `json:"id"`
			Name      string `json:"name"`
			IsInitial bool   `json:"is_initial"`
		} `json:"items"`
	}
	alice.call(http.MethodGet, fmt.Sprintf("/boards/%d/statuses", board.ID), nil, http.StatusOK, &statuses)
	if len(statuses.Items) < 2 || !statuses.Items[0].IsInitial {
		t.Fatalf("new board's workflow = %+v", statuses.Items)
	}
	var review struct{ ID int64 }
	alice.call(http.MethodPost, fmt.Sprintf("/boards/%d/statuses", board.ID), map[string]any{"name": "QA", "color": "#16a34a"}, http.StatusCreated, &review)
	var label struct{ ID int64 }
	alice.call(http.MethodPost, fmt.Sprintf("/boards/%d/labels", board.ID), map[string]any{"name": "launch", "color": "#e11d48"}, http.StatusCreated, &label)

	aliceLive := alice.connect()

	// Bob has no account: adding him sends an invitation by email.
	alice.call(http.MethodPost, fmt.Sprintf("/boards/%d/members", board.ID), map[string]any{
		"email": "bob@e2e.example.com", "role": "editor",
	}, http.StatusAccepted, nil)
	token := app.invitationToken(t, "bob@e2e.example.com")

	bob := app.newUser()
	var details struct {
		BoardName   string `json:"board_name"`
		Role        string `json:"role"`
		InviterName string `json:"inviter_name"`
	}
	bob.call(http.MethodGet, "/auth/invitations/"+token, nil, http.StatusOK, &details)
	if details.BoardName != "Launch" || details.Role != "editor" || details.InviterName != "Alice" {
		t.Fatalf("invitation = %+v", details)
	}
	bob.call(http.MethodPost, "/auth/invitations/"+token+"/accept", map[string]any{
		"name": "Bob", "password": "bob-long-password",
	}, http.StatusCreated, nil)
	// The link works once.
	bob.call(http.MethodGet, "/auth/invitations/"+token, nil, http.StatusNotFound, nil)

	var bobBoards struct {
		Items []struct {
			ID   int64  `json:"id"`
			Role string `json:"role"`
		} `json:"items"`
	}
	bob.call(http.MethodGet, "/boards", nil, http.StatusOK, &bobBoards)
	if !slices.ContainsFunc(bobBoards.Items, func(b struct {
		ID   int64  `json:"id"`
		Role string `json:"role"`
	}) bool {
		return b.ID == board.ID && b.Role == "editor"
	}) {
		t.Fatalf("Bob's boards = %+v, want Launch as an editor", bobBoards.Items)
	}
	bobLive := bob.connect()

	// Bob creates a task for Alice; she sees it arrive.
	var created struct {
		ID       int64 `json:"id"`
		StatusID int64 `json:"status_id"`
	}
	bob.call(http.MethodPost, "/tasks", map[string]any{
		"board_id": board.ID, "name": "Write the release notes", "priority": "high",
		"assignee_id": me.ID, "due_date": time.Now().AddDate(0, 0, 3).Format("2006-01-02"),
		"label_ids": []int64{label.ID},
	}, http.StatusCreated, &created)
	aliceLive.expect(t, "task.created", created.ID)

	// The worker picks the new task up from the Redis stream.
	app.eventually(t, "the worker processes the task", func() bool {
		var got struct {
			ProcessedAt *time.Time `json:"processed_at"`
		}
		alice.call(http.MethodGet, fmt.Sprintf("/tasks/%d", created.ID), nil, http.StatusOK, &got)
		return got.ProcessedAt != nil
	})

	// Alice moves it on; Bob sees it move. Bob comments; Alice sees it.
	// It goes to QA, the last column since she added it; Done stays the
	// final column, so the task is still open.
	next := review.ID
	alice.call(http.MethodPatch, fmt.Sprintf("/boards/%d/tasks/%d/move", board.ID, created.ID), map[string]any{
		"status_id": next, "task_ids": []int64{created.ID},
	}, http.StatusOK, nil)
	bobLive.expect(t, "task.moved", created.ID)
	bob.call(http.MethodPost, fmt.Sprintf("/tasks/%d/comments", created.ID), map[string]any{"body": "Draft is in the doc"}, http.StatusCreated, nil)
	aliceLive.expect(t, "task.comments_changed", created.ID)

	var activity struct {
		Items []struct {
			Action string `json:"action"`
		} `json:"items"`
	}
	bob.call(http.MethodGet, fmt.Sprintf("/tasks/%d/activity", created.ID), nil, http.StatusOK, &activity)
	var actions []string
	for _, item := range activity.Items {
		actions = append(actions, item.Action)
	}
	if !slices.Contains(actions, "created") || !slices.Contains(actions, "moved") {
		t.Errorf("task activity = %v, want its creation and move", actions)
	}

	// Alice groups the board into a project and reads its analytics.
	var project struct{ ID int64 }
	alice.call(http.MethodPost, "/projects", map[string]any{"name": "Q3 launch"}, http.StatusCreated, &project)
	alice.call(http.MethodPut, fmt.Sprintf("/boards/%d/project", board.ID), map[string]any{"project_id": project.ID}, http.StatusOK, nil)
	var analytics struct {
		TaskCount  int `json:"task_count"`
		ByAssignee []struct {
			Assignee struct {
				ID string `json:"id"`
			} `json:"assignee"`
			OpenCount int `json:"open_count"`
		} `json:"by_assignee"`
	}
	bob.call(http.MethodGet, fmt.Sprintf("/projects/%d/analytics", project.ID), nil, http.StatusOK, &analytics)
	if analytics.TaskCount != 1 || len(analytics.ByAssignee) != 1 || analytics.ByAssignee[0].Assignee.ID != me.ID ||
		analytics.ByAssignee[0].OpenCount != 1 {
		t.Errorf("project analytics = %+v, want one open task assigned to Alice", analytics)
	}

	// Bob signs out; his session no longer works.
	bob.call(http.MethodPost, "/auth/logout", nil, http.StatusNoContent, nil)
	bob.call(http.MethodGet, fmt.Sprintf("/tasks/%d", created.ID), nil, http.StatusUnauthorized, nil)

	aliceLive.close()
	bobLive.close()
	app.stop(t)
}

// e2eApp is the application running in the test.
type e2eApp struct {
	t       *testing.T
	baseURL string
	mail    chan string
	cancel  context.CancelFunc
	done    chan error
}

func startApp(t *testing.T) *e2eApp {
	t.Helper()
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	prefix := fmt.Sprintf("e2e_%d", time.Now().UnixNano())

	cfg.DBName = createDatabase(t, cfg, prefix)
	cfg.CookieSecure = false
	cfg.WorkerCount = 2
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	baseURL := "http://" + listener.Addr().String()
	cfg.AppOrigin = baseURL

	app := &e2eApp{t: t, baseURL: baseURL, mail: make(chan string, 8), done: make(chan error, 1)}
	smtpPort := fakeSMTP(t, app.mail)
	cfg.SMTP = &config.SMTPConfig{Host: "127.0.0.1", Port: smtpPort, Security: "none", From: "board@e2e.example.com", FromName: "Task Platform"}

	raw := redis.NewClient(&redis.Options{Addr: cfg.RedisAddr})
	limits, err := queue.NewRedisClient(cfg.RedisAddr)
	if err != nil {
		t.Fatalf("connect to Redis: %v", err)
	}
	t.Cleanup(func() { limits.Close() })
	keyPrefix := "test:" + prefix + ":"
	t.Cleanup(func() {
		ctx := context.Background()
		keys, err := raw.Keys(ctx, keyPrefix+"*").Result()
		if err == nil && len(keys) > 0 {
			err = raw.Del(ctx, keys...).Err()
		}
		if err != nil {
			t.Errorf("delete test Redis keys: %v", err)
		}
		raw.Close()
	})

	ctx, cancel := context.WithCancel(context.Background())
	app.cancel = cancel
	go func() {
		app.done <- run(ctx, cfg, runOptions{
			listener:            listener,
			eventStream:         keyPrefix + "events",
			workerGroup:         keyPrefix + "workers",
			notificationChannel: keyPrefix + "status",
			rateLimitStore:      prefixedRateLimits{limits, keyPrefix},
		})
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-app.done:
		case <-time.After(15 * time.Second):
		}
	})

	app.eventually(t, "the API answers", func() bool {
		response, err := http.Get(baseURL + "/health")
		if err != nil {
			return false
		}
		response.Body.Close()
		return response.StatusCode == http.StatusOK
	})
	return app
}

// stop shuts the application down as a signal would and checks that every
// part of it stopped cleanly.
func (a *e2eApp) stop(t *testing.T) {
	t.Helper()
	a.cancel()
	select {
	case err := <-a.done:
		if err != nil {
			t.Errorf("application stopped with an error: %v", err)
		}
		a.done <- err
	case <-time.After(15 * time.Second):
		t.Fatal("application did not shut down")
	}
}

func (a *e2eApp) eventually(t *testing.T, what string, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for !condition() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting until %s", what)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

var invitationLink = regexp.MustCompile(`/invite/([A-Za-z0-9_-]{20,})`)

// invitationToken waits for the invitation email to the address and reads
// the token from its link.
func (a *e2eApp) invitationToken(t *testing.T, address string) string {
	t.Helper()
	select {
	case message := <-a.mail:
		if !strings.Contains(message, "RCPT TO:<"+address+">") {
			t.Fatalf("invitation went to the wrong address:\n%s", message)
		}
		// Undo quoted-printable soft line breaks before matching the link.
		body := strings.ReplaceAll(message, "=\r\n", "")
		match := invitationLink.FindStringSubmatch(body)
		if match == nil {
			t.Fatalf("no invitation link in the email:\n%s", message)
		}
		return match[1]
	case <-time.After(10 * time.Second):
		t.Fatal("no invitation email was sent")
		return ""
	}
}

type e2eUser struct {
	app    *e2eApp
	client *http.Client
}

func (a *e2eApp) newUser() *e2eUser {
	jar, err := cookiejar.New(nil)
	if err != nil {
		a.t.Fatalf("cookie jar: %v", err)
	}
	return &e2eUser{app: a, client: &http.Client{Jar: jar, Timeout: 10 * time.Second}}
}

// call sends a request as the browser would and checks its status.
func (u *e2eUser) call(method, path string, body any, want int, target any) {
	t := u.app.t
	t.Helper()
	var reader io.Reader
	if body != nil {
		payload, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("encode body: %v", err)
		}
		reader = bytes.NewReader(payload)
	}
	request, err := http.NewRequest(method, u.app.baseURL+path, reader)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	request.Header.Set("Origin", u.app.baseURL)
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := u.client.Do(request)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("read %s %s: %v", method, path, err)
	}
	if response.StatusCode != want {
		t.Fatalf("%s %s: status %d, want %d: %s", method, path, response.StatusCode, want, data)
	}
	if target != nil {
		if err := json.Unmarshal(data, target); err != nil {
			t.Fatalf("decode %s %s: %v", method, path, err)
		}
	}
}

type liveConnection struct {
	conn   *websocket.Conn
	events chan struct {
		Type   string
		TaskID int64
	}
}

// connect opens the user's WebSocket, as the board page does.
func (u *e2eUser) connect() *liveConnection {
	t := u.app.t
	t.Helper()
	base, _ := url.Parse(u.app.baseURL)
	header := http.Header{"Origin": {u.app.baseURL}}
	for _, cookie := range u.client.Jar.Cookies(base) {
		header.Add("Cookie", cookie.String())
	}
	conn, _, err := websocket.Dial(context.Background(), "ws"+strings.TrimPrefix(u.app.baseURL, "http")+"/ws", &websocket.DialOptions{HTTPHeader: header})
	if err != nil {
		t.Fatalf("open WebSocket: %v", err)
	}
	live := &liveConnection{conn: conn, events: make(chan struct {
		Type   string
		TaskID int64
	}, 64)}
	go func() {
		defer close(live.events)
		for {
			_, data, err := conn.Read(context.Background())
			if err != nil {
				return
			}
			var event struct {
				EventType string `json:"event_type"`
				Payload   struct {
					ID int64 `json:"id"`
				} `json:"payload"`
			}
			if json.Unmarshal(data, &event) == nil {
				live.events <- struct {
					Type   string
					TaskID int64
				}{event.EventType, event.Payload.ID}
			}
		}
	}()
	return live
}

// expect waits for the event about the task, skipping others.
func (l *liveConnection) expect(t *testing.T, eventType string, taskID int64) {
	t.Helper()
	timeout := time.After(10 * time.Second)
	for {
		select {
		case event, open := <-l.events:
			if !open {
				t.Fatalf("WebSocket closed while waiting for %s of task %d", eventType, taskID)
			}
			if event.Type == eventType && event.TaskID == taskID {
				return
			}
		case <-timeout:
			t.Fatalf("no %s event for task %d", eventType, taskID)
		}
	}
}

func (l *liveConnection) close() {
	l.conn.Close(websocket.StatusNormalClosure, "")
}

// prefixedRateLimits counts attempts under keys of the test's own, so that
// the test neither uses up nor is limited by a developer's attempts.
type prefixedRateLimits struct {
	store  *queue.RedisClient
	prefix string
}

func (p prefixedRateLimits) IncrementWithTTL(ctx context.Context, key string, window time.Duration) (int64, time.Duration, error) {
	return p.store.IncrementWithTTL(ctx, p.prefix+key, window)
}

// createDatabase creates an empty database with every migration applied,
// dropped when the test ends.
func createDatabase(t *testing.T, cfg *config.Config, name string) string {
	t.Helper()
	admin, err := database.NewPostgresDB(cfg)
	if err != nil {
		t.Fatalf("connect to PostgreSQL: %v", err)
	}
	if _, err := admin.Exec("CREATE DATABASE " + name); err != nil {
		admin.Close()
		t.Fatalf("create database: %v", err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec("DROP DATABASE IF EXISTS " + name + " WITH (FORCE)"); err != nil {
			t.Errorf("drop database: %v", err)
		}
		admin.Close()
	})

	testCfg := *cfg
	testCfg.DBName = name
	db, err := database.NewPostgresDB(&testCfg)
	if err != nil {
		t.Fatalf("connect to test database: %v", err)
	}
	defer db.Close()
	applyMigrations(t, db)
	return name
}

func applyMigrations(t *testing.T, db *sql.DB) {
	t.Helper()
	migrations, err := filepath.Glob("../../migrations/*.up.sql")
	if err != nil || len(migrations) == 0 {
		t.Fatalf("find migrations: %v (found %d)", err, len(migrations))
	}
	for _, migration := range migrations {
		content, err := os.ReadFile(migration)
		if err != nil {
			t.Fatalf("read %s: %v", migration, err)
		}
		if _, err := db.Exec(string(content)); err != nil {
			t.Fatalf("apply %s: %v", migration, err)
		}
	}
}

// fakeSMTP accepts plain SMTP sessions and sends each message, envelope
// included, to messages.
func fakeSMTP(t *testing.T, messages chan<- string) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen for SMTP: %v", err)
	}
	t.Cleanup(func() { listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go serveSMTP(conn, messages)
		}
	}()
	return listener.Addr().(*net.TCPAddr).Port
}

func serveSMTP(conn net.Conn, messages chan<- string) {
	defer conn.Close()
	reader := bufio.NewReader(conn)
	write := func(line string) { io.WriteString(conn, line+"\r\n") }
	var message strings.Builder
	write("220 e2e ESMTP")
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		command := strings.TrimRight(line, "\r\n")
		switch {
		case strings.HasPrefix(command, "MAIL FROM:"), strings.HasPrefix(command, "RCPT TO:"):
			message.WriteString(command + "\r\n")
			write("250 OK")
		case command == "DATA":
			write("354 go ahead")
			for {
				dataLine, err := reader.ReadString('\n')
				if err != nil {
					return
				}
				if dataLine == ".\r\n" {
					break
				}
				message.WriteString(dataLine)
			}
			write("250 queued")
			messages <- message.String()
			message.Reset()
		case command == "QUIT":
			write("221 bye")
			return
		default:
			write("250 OK")
		}
	}
}
