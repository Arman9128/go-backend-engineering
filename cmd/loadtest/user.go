package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
)

// client is the HTTP side shared by every virtual user.
type client struct {
	opts    options
	http    *http.Client
	metrics atomic.Pointer[metrics]
}

func newClient(opts options) *client {
	transport := &http.Transport{
		MaxIdleConns:        0,
		MaxIdleConnsPerHost: 8192,
		IdleConnTimeout:     90 * time.Second,
	}
	c := &client{opts: opts, http: &http.Client{Transport: transport, Timeout: 30 * time.Second}}
	c.metrics.Store(newMetrics())
	return c
}

// call sends one request as ip with the session token, records it under op
// and returns the status and body. Statuses in want count as success, 409
// as a conflict and anything else as a failure.
func (c *client) call(ctx context.Context, op, token, ip, method, path string, body any, want ...int) (int, []byte) {
	var reader io.Reader
	if body != nil {
		data, _ := json.Marshal(body)
		reader = bytes.NewReader(data)
	}
	request, err := http.NewRequestWithContext(ctx, method, c.opts.api+path, reader)
	if err != nil {
		return 0, nil
	}
	request.Header.Set("Origin", c.opts.origin)
	request.Header.Set("X-Forwarded-For", ip)
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		request.AddCookie(&http.Cookie{Name: "session", Value: token})
	}

	started := time.Now()
	response, err := c.http.Do(request)
	if err != nil {
		if ctx.Err() == nil {
			c.metrics.Load().request(op, time.Since(started), true, false, err.Error())
		}
		return 0, nil
	}
	data, err := io.ReadAll(response.Body)
	response.Body.Close()
	took := time.Since(started)
	if ctx.Err() != nil {
		return 0, nil
	}

	if response.StatusCode == http.StatusServiceUnavailable && response.Header.Get("Retry-After") != "" {
		c.metrics.Load().shedOne(op, took)
		return response.StatusCode, data
	}
	ok := slices.Contains(want, response.StatusCode) && err == nil
	conflict := response.StatusCode == http.StatusConflict
	reason := ""
	if !ok && !conflict {
		reason = fmt.Sprintf("%s %s: HTTP %d %s", method, path, response.StatusCode, strings.TrimSpace(string(data)))
	}
	c.metrics.Load().request(op, took, !ok && !conflict, conflict, reason)
	return response.StatusCode, data
}

// team tracks the moves its members sent, to time their WebSocket delivery
// to the other members.
type team struct {
	mu   sync.Mutex
	sent map[int64]sentMove
}

type sentMove struct {
	at time.Time
	by int
}

func (t *team) moveSent(taskID int64, by int, at time.Time) {
	t.mu.Lock()
	t.sent[taskID] = sentMove{at: at, by: by}
	t.mu.Unlock()
}

func (t *team) moveSeen(taskID int64, by int) (time.Duration, bool) {
	t.mu.Lock()
	move, ok := t.sent[taskID]
	t.mu.Unlock()
	if !ok || move.by == by {
		return 0, false
	}
	took := time.Since(move.at)
	return took, took < 30*time.Second
}

// virtualUser works on the team board as a person would: it keeps the
// board open over a WebSocket, keeps its copy of the columns current from
// the events, and every few seconds opens the board again, moves a task,
// creates one or deletes one.
type virtualUser struct {
	c       *client
	index   int
	token   string
	ip      string
	boardID int64
	team    *team

	mu       sync.Mutex
	statuses []int64
	columns  map[int64][]int64
}

const wsReadLimit = 1 << 20

func (u *virtualUser) run(ctx context.Context) {
	go u.listen(ctx)

	// Spread the first actions over one pause.
	if !sleep(ctx, time.Duration(rand.Float64()*float64(u.c.opts.think))) {
		return
	}
	u.loadBoard(ctx)
	for {
		pause := time.Duration((0.5 + rand.Float64()) * float64(u.c.opts.think))
		if !sleep(ctx, pause) {
			return
		}
		switch r := rand.Float64(); {
		case r < 0.55:
			u.loadBoard(ctx)
		case r < 0.85:
			u.moveTask(ctx)
		default:
			u.createOrDelete(ctx)
		}
	}
}

func sleep(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// loadBoard is what opening the board page requests.
func (u *virtualUser) loadBoard(ctx context.Context) {
	status, body := u.c.call(ctx, "board_statuses", u.token, u.ip, http.MethodGet, fmt.Sprintf("/boards/%d/statuses", u.boardID), nil, http.StatusOK)
	if status != http.StatusOK {
		return
	}
	var statuses struct {
		Items []struct {
			ID int64 `json:"id"`
		} `json:"items"`
	}
	if json.Unmarshal(body, &statuses) != nil {
		return
	}

	status, body = u.c.call(ctx, "board_tasks", u.token, u.ip, http.MethodGet, fmt.Sprintf("/boards/%d/tasks?limit=100&offset=0", u.boardID), nil, http.StatusOK)
	if status != http.StatusOK {
		return
	}
	var tasks struct {
		Items []struct {
			ID       int64 `json:"id"`
			StatusID int64 `json:"status_id"`
			Position int   `json:"position"`
		} `json:"items"`
	}
	if json.Unmarshal(body, &tasks) != nil {
		return
	}
	slices.SortFunc(tasks.Items, func(a, b struct {
		ID       int64 `json:"id"`
		StatusID int64 `json:"status_id"`
		Position int   `json:"position"`
	}) int {
		if a.Position != b.Position {
			return a.Position - b.Position
		}
		return int(a.ID - b.ID)
	})

	columns := make(map[int64][]int64, len(statuses.Items))
	ids := make([]int64, 0, len(statuses.Items))
	for _, s := range statuses.Items {
		ids = append(ids, s.ID)
		columns[s.ID] = nil
	}
	for _, t := range tasks.Items {
		columns[t.StatusID] = append(columns[t.StatusID], t.ID)
	}
	u.mu.Lock()
	u.statuses, u.columns = ids, columns
	u.mu.Unlock()
}

// moveTask drags a random task to a random place in another column, as the
// board does: the request carries the target column's full new order.
func (u *virtualUser) moveTask(ctx context.Context) {
	u.mu.Lock()
	if len(u.statuses) < 2 {
		u.mu.Unlock()
		u.loadBoard(ctx)
		return
	}
	var all []int64
	for _, ids := range u.columns {
		all = append(all, ids...)
	}
	if len(all) == 0 {
		u.mu.Unlock()
		return
	}
	taskID := all[rand.IntN(len(all))]
	var from int64
	for statusID, ids := range u.columns {
		if slices.Contains(ids, taskID) {
			from = statusID
		}
	}
	target := u.statuses[rand.IntN(len(u.statuses))]
	for target == from {
		target = u.statuses[rand.IntN(len(u.statuses))]
	}
	place := rand.IntN(len(u.columns[target]) + 1)
	u.mu.Unlock()

	status := u.sendMove(ctx, taskID, target, place)
	if status == http.StatusConflict {
		// Someone changed the column first, and their event is usually on
		// its way: wait for it, then retry once from the updated columns,
		// as the board page does.
		if !sleep(ctx, moveRetryDelay) {
			return
		}
		status = u.sendMove(ctx, taskID, target, place)
	}
	if status == http.StatusConflict || status == http.StatusNotFound {
		u.loadBoard(ctx)
	}
}

// moveRetryDelay is how long a conflicting move waits for the events that
// explain the conflict before it is retried; the board page waits as long.
const moveRetryDelay = 300 * time.Millisecond

// sendMove moves the task to place in the target column as the user's copy
// of the board has it now, and returns the response status.
func (u *virtualUser) sendMove(ctx context.Context, taskID, target int64, place int) int {
	u.mu.Lock()
	order := slices.DeleteFunc(slices.Clone(u.columns[target]), func(id int64) bool { return id == taskID })
	order = slices.Insert(order, min(place, len(order)), taskID)
	u.mu.Unlock()

	u.team.moveSent(taskID, u.index, time.Now())
	status, _ := u.c.call(ctx, "move_task", u.token, u.ip, http.MethodPatch,
		fmt.Sprintf("/boards/%d/tasks/%d/move", u.boardID, taskID),
		map[string]any{"status_id": target, "task_ids": order}, http.StatusOK)
	if status == http.StatusOK {
		u.applyMove(taskID, target, order)
	}
	return status
}

// createOrDelete keeps each board between 10 and 40 tasks.
func (u *virtualUser) createOrDelete(ctx context.Context) {
	u.mu.Lock()
	var all []int64
	for _, ids := range u.columns {
		all = append(all, ids...)
	}
	u.mu.Unlock()

	create := rand.IntN(2) == 0
	if len(all) < 10 {
		create = true
	} else if len(all) > 40 {
		create = false
	}
	if create {
		u.c.call(ctx, "create_task", u.token, u.ip, http.MethodPost, "/tasks",
			map[string]any{"board_id": u.boardID, "name": "Load test task", "priority": "medium"}, http.StatusCreated)
		return
	}
	taskID := all[rand.IntN(len(all))]
	status, _ := u.c.call(ctx, "delete_task", u.token, u.ip, http.MethodDelete, fmt.Sprintf("/tasks/%d", taskID), nil, http.StatusNoContent, http.StatusNotFound)
	if status == http.StatusNoContent || status == http.StatusNotFound {
		u.removeTask(taskID)
	}
}

func (u *virtualUser) applyMove(taskID, statusID int64, order []int64) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.columns == nil {
		return
	}
	for id, ids := range u.columns {
		u.columns[id] = slices.DeleteFunc(ids, func(v int64) bool { return v == taskID })
	}
	if _, ok := u.columns[statusID]; ok {
		u.columns[statusID] = slices.Clone(order)
	}
}

func (u *virtualUser) removeTask(taskID int64) {
	u.mu.Lock()
	defer u.mu.Unlock()
	for id, ids := range u.columns {
		u.columns[id] = slices.DeleteFunc(ids, func(v int64) bool { return v == taskID })
	}
}

func (u *virtualUser) addTask(taskID, statusID int64) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if ids, ok := u.columns[statusID]; ok && !slices.Contains(ids, taskID) {
		u.columns[statusID] = append(ids, taskID)
	}
}

// listen keeps the WebSocket open, reconnecting like the board page does,
// and applies the board's events.
func (u *virtualUser) listen(ctx context.Context) {
	wsURL := "ws" + strings.TrimPrefix(u.c.opts.api, "http") + "/ws"
	header := http.Header{}
	header.Set("Origin", u.c.opts.origin)
	header.Set("X-Forwarded-For", u.ip)
	header.Set("Cookie", "session="+u.token)

	for ctx.Err() == nil {
		started := time.Now()
		conn, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{HTTPHeader: header, HTTPClient: u.c.http})
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			u.c.metrics.Load().request("ws_connect", time.Since(started), true, false, "websocket: "+err.Error())
			sleep(ctx, time.Second+time.Duration(rand.IntN(1000))*time.Millisecond)
			continue
		}
		u.c.metrics.Load().request("ws_connect", time.Since(started), false, false, "")
		conn.SetReadLimit(wsReadLimit)

		for {
			_, data, err := conn.Read(ctx)
			if err != nil {
				if ctx.Err() == nil {
					u.c.metrics.Load().disconnected("websocket closed: " + err.Error())
				}
				break
			}
			u.handleEvent(data)
		}
		conn.CloseNow()
		sleep(ctx, time.Second)
	}
}

func (u *virtualUser) handleEvent(data []byte) {
	var event struct {
		Type    string          `json:"event_type"`
		Payload json.RawMessage `json:"payload"`
	}
	if json.Unmarshal(data, &event) != nil {
		return
	}
	var payload struct {
		ID          int64   `json:"id"`
		BoardID     int64   `json:"board_id"`
		StatusID    int64   `json:"status_id"`
		NewStatusID int64   `json:"new_status_id"`
		TaskIDs     []int64 `json:"task_ids"`
	}
	if json.Unmarshal(event.Payload, &payload) != nil || payload.BoardID != u.boardID {
		return
	}
	switch event.Type {
	case "task.moved":
		if took, ok := u.team.moveSeen(payload.ID, u.index); ok {
			u.c.metrics.Load().delivered(took)
		}
		u.applyMove(payload.ID, payload.NewStatusID, payload.TaskIDs)
	case "task.created":
		u.addTask(payload.ID, payload.StatusID)
	case "task.deleted":
		u.removeTask(payload.ID)
	}
}
