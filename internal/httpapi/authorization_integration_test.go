package httpapi_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Arman9128/go-backend-engineering/internal/config"
	"github.com/Arman9128/go-backend-engineering/internal/database"
	"github.com/Arman9128/go-backend-engineering/internal/httpapi"
	"github.com/Arman9128/go-backend-engineering/internal/identity"
	identitypostgres "github.com/Arman9128/go-backend-engineering/internal/identity/postgres"
	"github.com/Arman9128/go-backend-engineering/internal/storage"
	"github.com/Arman9128/go-backend-engineering/internal/task"
)

// The authorization matrix sends every protected request as each kind of
// caller and checks the status code. It runs the real handlers, services
// and PostgreSQL storage behind an HTTP server, as cmd/api wires them.

const authzOrigin = "http://localhost:3000"

// Callers, in the order the matrix lists their expected statuses.
const (
	roleOwner     = "owner"
	roleEditor    = "editor"
	roleViewer    = "viewer"
	roleOutsider  = "outsider"
	roleAdmin     = "admin"
	roleAnonymous = "anonymous"
)

var authzRoles = []string{roleOwner, roleEditor, roleViewer, roleOutsider, roleAdmin, roleAnonymous}

type authzEnv struct {
	t        *testing.T
	server   *httptest.Server
	db       *sql.DB
	hub      *httpapi.WebSocketHub
	inFlight *atomic.Int64
	sessions map[string]string // role -> session token
	userIDs  map[string]string // role -> user ID
	emails   map[string]string
	counter  atomic.Int64
}

// authzFixture is one board owned by the owner, shared with the editor and
// the viewer, with a task, an archived task, a label, the editor's comment
// and a project.
type authzFixture struct {
	BoardID        int64
	InitialStatus  int64
	OtherStatus    int64
	ExtraStatus    int64
	TaskID         int64
	ArchivedTaskID int64
	LabelID        int64
	CommentID      int64
	ProjectID      int64
}

func newAuthzTestDB(t *testing.T) *sql.DB {
	t.Helper()
	if os.Getenv("POSTGRES_INTEGRATION") != "1" {
		t.Skip("set POSTGRES_INTEGRATION=1 to run PostgreSQL integration tests")
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	adminDB, err := database.NewPostgresDB(cfg)
	if err != nil {
		t.Fatalf("connect to PostgreSQL: %v", err)
	}
	schema := "authz_test_" + strconv.FormatInt(time.Now().UnixNano(), 10)
	if _, err := adminDB.Exec("CREATE SCHEMA " + schema); err != nil {
		adminDB.Close()
		t.Fatalf("create schema: %v", err)
	}
	t.Cleanup(func() {
		if _, err := adminDB.Exec("DROP SCHEMA " + schema + " CASCADE"); err != nil {
			t.Errorf("drop schema: %v", err)
		}
		adminDB.Close()
	})

	// search_path in the DSN puts every pooled connection in the test
	// schema, so requests run concurrently as they do in the API.
	dsn := url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(cfg.DBUser, cfg.DBPassword),
		Host:     net.JoinHostPort(cfg.DBHost, strconv.Itoa(cfg.DBPort)),
		Path:     "/" + cfg.DBName,
		RawQuery: url.Values{"sslmode": {cfg.DBSSLMode}, "search_path": {schema}}.Encode(),
	}
	db, err := sql.Open("pgx", dsn.String())
	if err != nil {
		t.Fatalf("connect to test schema: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	db.SetMaxOpenConns(10)
	var current string
	if err := db.QueryRow("SELECT current_schema()").Scan(&current); err != nil || current != schema {
		t.Fatalf("test connection uses schema %q (%v), want %q", current, err, schema)
	}

	migrations, err := filepath.Glob("../../migrations/*.up.sql")
	if err != nil {
		t.Fatalf("find migrations: %v", err)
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
	return db
}

func newAuthzEnv(t *testing.T) *authzEnv {
	t.Helper()
	db := newAuthzTestDB(t)

	taskStorage := storage.NewPostgresStorage(db)
	taskService := task.NewService("authz test", taskStorage)
	handler := httpapi.NewHandler(taskService, db)
	// The hub is wired as in cmd/api; realtime tests feed it events.
	hub := httpapi.NewWebSocketHub()
	hub.SetMembershipResolver(taskStorage.BoardMemberIDs)
	handler.SetWebSocketHub(hub)
	identityService := identity.NewService(identitypostgres.NewRepository(db))
	identityHandler := httpapi.NewIdentityHandler(identityService, false)
	identityHandler.SetAllowedOrigin(authzOrigin)
	// The tests set up boards faster than any person; the limit has tests
	// of its own.
	identityHandler.SetMutationRateLimit(0, 0)

	mux := http.NewServeMux()
	mux.Handle("/auth/", identityHandler.Routes())
	mux.Handle("/", handler.ProtectedRoutes(identityHandler))
	// inFlight counts the requests the server is still handling, also
	// after their client gave up.
	inFlight := new(atomic.Int64)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		inFlight.Add(1)
		defer inFlight.Add(-1)
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)

	env := &authzEnv{
		t: t, server: server, db: db, hub: hub, inFlight: inFlight,
		sessions: map[string]string{}, userIDs: map[string]string{}, emails: map[string]string{},
	}
	for _, role := range authzRoles[:5] {
		email := role + "@authz.example.com"
		result, err := identityService.Register(context.Background(), email, strings.ToUpper(role[:1])+role[1:], "a-long-enough-password")
		if err != nil {
			t.Fatalf("register %s: %v", role, err)
		}
		env.sessions[role] = result.Token
		env.userIDs[role] = result.User.ID.String()
		env.emails[role] = email
	}
	if _, err := db.Exec(`UPDATE users SET role = 'admin' WHERE id = $1`, env.userIDs[roleAdmin]); err != nil {
		t.Fatalf("make admin: %v", err)
	}
	return env
}

// do sends a request as the role and returns the status and the body.
func (e *authzEnv) do(role, method, path string, body any) (int, []byte) {
	e.t.Helper()
	status, data, err := e.try(role, method, path, body)
	if err != nil {
		e.t.Fatalf("%s %s: %v", method, path, err)
	}
	return status, data
}

// try is do for other goroutines than the test's: it returns errors
// instead of failing the test.
func (e *authzEnv) try(role, method, path string, body any) (int, []byte, error) {
	return e.tryContext(context.Background(), role, method, path, body)
}

// tryContext is try with a context that can give up on the request.
func (e *authzEnv) tryContext(ctx context.Context, role, method, path string, body any) (int, []byte, error) {
	var reader io.Reader
	if body != nil {
		payload, err := json.Marshal(body)
		if err != nil {
			return 0, nil, fmt.Errorf("encode body: %w", err)
		}
		reader = bytes.NewReader(payload)
	}
	request, err := http.NewRequestWithContext(ctx, method, e.server.URL+path, reader)
	if err != nil {
		return 0, nil, err
	}
	request.Header.Set("Origin", authzOrigin)
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if token, ok := e.sessions[role]; ok {
		request.AddCookie(&http.Cookie{Name: "session", Value: token})
	}
	response, err := e.server.Client().Do(request)
	if err != nil {
		return 0, nil, err
	}
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	if err != nil {
		return 0, nil, fmt.Errorf("read body: %w", err)
	}
	return response.StatusCode, data, nil
}

// must sends a request that has to succeed and decodes its JSON response.
func (e *authzEnv) must(role, method, path string, body any, want int, target any) {
	e.t.Helper()
	status, data := e.do(role, method, path, body)
	if status != want {
		e.t.Fatalf("setup %s %s as %s: status %d, want %d: %s", method, path, role, status, want, data)
	}
	if target != nil {
		if err := json.Unmarshal(data, target); err != nil {
			e.t.Fatalf("decode %s %s: %v", method, path, err)
		}
	}
}

func (e *authzEnv) newFixture() authzFixture {
	e.t.Helper()
	n := e.counter.Add(1)
	var f authzFixture

	var board struct{ ID int64 }
	e.must(roleOwner, http.MethodPost, "/boards", map[string]any{"name": fmt.Sprintf("Board %d", n)}, http.StatusCreated, &board)
	f.BoardID = board.ID
	base := fmt.Sprintf("/boards/%d", f.BoardID)

	e.must(roleOwner, http.MethodPost, base+"/members", map[string]any{"email": e.emails[roleEditor], "role": "editor"}, http.StatusCreated, nil)
	e.must(roleOwner, http.MethodPost, base+"/members", map[string]any{"email": e.emails[roleViewer], "role": "viewer"}, http.StatusCreated, nil)

	var statuses struct {
		Items []struct {
			ID        int64 `json:"id"`
			IsInitial bool  `json:"is_initial"`
		} `json:"items"`
	}
	e.must(roleOwner, http.MethodGet, base+"/statuses", nil, http.StatusOK, &statuses)
	for _, status := range statuses.Items {
		if status.IsInitial {
			f.InitialStatus = status.ID
		} else if f.OtherStatus == 0 {
			f.OtherStatus = status.ID
		}
	}
	var extra struct{ ID int64 }
	e.must(roleOwner, http.MethodPost, base+"/statuses", map[string]any{"name": "Extra", "color": "#3b82f6"}, http.StatusCreated, &extra)
	f.ExtraStatus = extra.ID

	var label struct{ ID int64 }
	e.must(roleOwner, http.MethodPost, base+"/labels", map[string]any{"name": "bug", "color": "#e11d48"}, http.StatusCreated, &label)
	f.LabelID = label.ID

	var newTask struct {
		ID       int64 `json:"id"`
		StatusID int64 `json:"status_id"`
	}
	e.must(roleOwner, http.MethodPost, "/tasks", map[string]any{"board_id": f.BoardID, "name": "Task"}, http.StatusCreated, &newTask)
	f.TaskID = newTask.ID
	if newTask.StatusID != f.InitialStatus {
		e.t.Fatalf("task status = %d, want the initial status %d", newTask.StatusID, f.InitialStatus)
	}

	var comment struct{ ID int64 }
	e.must(roleEditor, http.MethodPost, fmt.Sprintf("/tasks/%d/comments", f.TaskID), map[string]any{"body": "Editor's note"}, http.StatusCreated, &comment)
	f.CommentID = comment.ID

	var archivedTask struct{ ID int64 }
	e.must(roleOwner, http.MethodPost, "/tasks", map[string]any{"board_id": f.BoardID, "name": "Archived"}, http.StatusCreated, &archivedTask)
	e.must(roleOwner, http.MethodPost, fmt.Sprintf("/tasks/%d/archive", archivedTask.ID), nil, http.StatusOK, nil)
	f.ArchivedTaskID = archivedTask.ID

	var project struct{ ID int64 }
	e.must(roleOwner, http.MethodPost, "/projects", map[string]any{"name": fmt.Sprintf("Project %d", n)}, http.StatusCreated, &project)
	f.ProjectID = project.ID
	e.must(roleOwner, http.MethodPut, base+"/project", map[string]any{"project_id": f.ProjectID}, http.StatusOK, nil)
	return f
}

// statuses lists the expected status for owner, editor, viewer, outsider,
// admin and anonymous, in that order.
type statuses [6]int

type authzCase struct {
	name   string
	method string
	path   func(f authzFixture, e *authzEnv) string
	body   func(f authzFixture, e *authzEnv) any
	want   statuses
}

const (
	ok        = http.StatusOK
	created   = http.StatusCreated
	noContent = http.StatusNoContent
	forbidden = http.StatusForbidden
	notFound  = http.StatusNotFound
	unauth    = http.StatusUnauthorized
)

func path(format string, fields ...func(authzFixture) int64) func(authzFixture, *authzEnv) string {
	return func(f authzFixture, _ *authzEnv) string {
		args := make([]any, len(fields))
		for i, field := range fields {
			args[i] = field(f)
		}
		return fmt.Sprintf(format, args...)
	}
}

func body(value map[string]any) func(authzFixture, *authzEnv) any {
	return func(authzFixture, *authzEnv) any { return value }
}

var (
	board    = func(f authzFixture) int64 { return f.BoardID }
	taskID   = func(f authzFixture) int64 { return f.TaskID }
	archived = func(f authzFixture) int64 { return f.ArchivedTaskID }
	label    = func(f authzFixture) int64 { return f.LabelID }
	comment  = func(f authzFixture) int64 { return f.CommentID }
	project  = func(f authzFixture) int64 { return f.ProjectID }
	extra    = func(f authzFixture) int64 { return f.ExtraStatus }
)

// Members read, owners and editors work on tasks, owners manage the board;
// a board outside the caller's reach is not found, not forbidden, so its
// existence is not revealed.
var (
	readable   = statuses{ok, ok, ok, notFound, ok, unauth}
	workable   = func(success int) statuses { return statuses{success, success, forbidden, notFound, success, unauth} }
	manageable = func(success int) statuses { return statuses{success, forbidden, forbidden, notFound, success, unauth} }
)

var authzCases = []authzCase{
	// Board
	{"list board tasks", http.MethodGet, path("/boards/%d/tasks", board), nil, readable},
	{"rename board", http.MethodPatch, path("/boards/%d", board), body(map[string]any{"name": "Renamed"}), manageable(ok)},
	{"delete board", http.MethodDelete, path("/boards/%d", board), nil, manageable(noContent)},
	{"move board out of project", http.MethodPut, path("/boards/%d/project", board), body(map[string]any{"project_id": nil}), manageable(ok)},

	// Workflow
	{"list statuses", http.MethodGet, path("/boards/%d/statuses", board), nil, readable},
	{"create status", http.MethodPost, path("/boards/%d/statuses", board), body(map[string]any{"name": "QA", "color": "#16a34a"}), manageable(created)},
	{"update status", http.MethodPatch, path("/boards/%d/statuses/%d", board, extra), body(map[string]any{"name": "Renamed"}), manageable(ok)},
	{"reorder statuses", http.MethodPut, path("/boards/%d/statuses/order", board), func(f authzFixture, e *authzEnv) any {
		return map[string]any{"status_ids": e.statusIDs(f, true)}
	}, manageable(ok)},
	{"delete status", http.MethodDelete, func(f authzFixture, _ *authzEnv) string {
		return fmt.Sprintf("/boards/%d/statuses/%d?target_status_id=%d", f.BoardID, f.ExtraStatus, f.InitialStatus)
	}, nil, manageable(noContent)},
	{"board activity", http.MethodGet, path("/boards/%d/activity", board), nil, readable},

	// Labels
	{"list labels", http.MethodGet, path("/boards/%d/labels", board), nil, readable},
	{"create label", http.MethodPost, path("/boards/%d/labels", board), body(map[string]any{"name": "feature", "color": "#2563eb"}), workable(created)},
	{"update label", http.MethodPatch, path("/boards/%d/labels/%d", board, label), body(map[string]any{"name": "defect"}), workable(ok)},
	{"delete label", http.MethodDelete, path("/boards/%d/labels/%d", board, label), nil, workable(noContent)},

	// Members and invitations
	{"list members", http.MethodGet, path("/boards/%d/members", board), nil, readable},
	{"add member", http.MethodPost, path("/boards/%d/members", board), func(_ authzFixture, e *authzEnv) any {
		return map[string]any{"email": e.emails[roleOutsider], "role": "viewer"}
	}, manageable(created)},
	{"change member role", http.MethodPatch, func(f authzFixture, e *authzEnv) string {
		return fmt.Sprintf("/boards/%d/members/%s", f.BoardID, e.userIDs[roleViewer])
	}, body(map[string]any{"role": "editor"}), manageable(ok)},
	// The viewer may remove themselves: that is leaving the board.
	{"remove the viewer", http.MethodDelete, func(f authzFixture, e *authzEnv) string {
		return fmt.Sprintf("/boards/%d/members/%s", f.BoardID, e.userIDs[roleViewer])
	}, nil, statuses{noContent, forbidden, noContent, notFound, noContent, unauth}},
	{"list invitations", http.MethodGet, path("/boards/%d/invitations", board), nil, manageable(ok)},

	// Tasks
	{"create task", http.MethodPost, path("/tasks"), func(f authzFixture, _ *authzEnv) any {
		return map[string]any{"board_id": f.BoardID, "name": "Another"}
	}, workable(created)},
	{"read task", http.MethodGet, path("/tasks/%d", taskID), nil, readable},
	{"update task", http.MethodPatch, path("/tasks/%d", taskID), body(map[string]any{"name": "Edited", "description": "", "priority": "high"}), workable(noContent)},
	{"delete task", http.MethodDelete, path("/tasks/%d", taskID), nil, workable(noContent)},
	{"task activity", http.MethodGet, path("/tasks/%d/activity", taskID), nil, readable},
	{"move task", http.MethodPatch, path("/boards/%d/tasks/%d/move", board, taskID), func(f authzFixture, _ *authzEnv) any {
		return map[string]any{"status_id": f.OtherStatus, "task_ids": []int64{f.TaskID}}
	}, workable(ok)},
	{"reorder tasks", http.MethodPatch, path("/boards/%d/tasks/order", board), func(f authzFixture, _ *authzEnv) any {
		return map[string]any{"status_id": f.InitialStatus, "task_ids": []int64{f.TaskID}}
	}, workable(ok)},

	// Archive: owners and editors archive and restore, members read it.
	{"archive task", http.MethodPost, path("/tasks/%d/archive", taskID), nil, workable(ok)},
	{"restore task", http.MethodPost, path("/tasks/%d/restore", archived), nil, workable(ok)},
	{"list archived tasks", http.MethodGet, path("/boards/%d/archived-tasks", board), nil, readable},
	{"read archived task", http.MethodGet, path("/tasks/%d", archived), nil, readable},

	// Comments: the editor wrote the fixture's comment.
	{"list comments", http.MethodGet, path("/tasks/%d/comments", taskID), nil, readable},
	{"add comment", http.MethodPost, path("/tasks/%d/comments", taskID), body(map[string]any{"body": "Hello"}), workable(created)},
	{"edit someone's comment", http.MethodPatch, path("/tasks/%d/comments/%d", taskID, comment), body(map[string]any{"body": "Changed"}),
		statuses{forbidden, ok, forbidden, notFound, forbidden, unauth}},
	{"delete someone's comment", http.MethodDelete, path("/tasks/%d/comments/%d", taskID, comment), nil,
		statuses{noContent, noContent, forbidden, notFound, noContent, unauth}},

	// Projects: visible to members of their boards, managed by the owner.
	{"read project", http.MethodGet, path("/projects/%d", project), nil, readable},
	{"project analytics", http.MethodGet, path("/projects/%d/analytics", project), nil, readable},
	{"update project", http.MethodPatch, path("/projects/%d", project), body(map[string]any{"description": "Changed"}), manageable(ok)},
	{"delete project", http.MethodDelete, path("/projects/%d", project), nil, manageable(noContent)},
}

// statusIDs returns the board's status IDs, reversed if asked.
func (e *authzEnv) statusIDs(f authzFixture, reversed bool) []int64 {
	e.t.Helper()
	var list struct {
		Items []struct {
			ID int64 `json:"id"`
		} `json:"items"`
	}
	e.must(roleOwner, http.MethodGet, fmt.Sprintf("/boards/%d/statuses", f.BoardID), nil, http.StatusOK, &list)
	ids := make([]int64, len(list.Items))
	for i, item := range list.Items {
		if reversed {
			ids[len(ids)-1-i] = item.ID
		} else {
			ids[i] = item.ID
		}
	}
	return ids
}

func TestAuthorizationMatrix(t *testing.T) {
	env := newAuthzEnv(t)
	shared := env.newFixture()

	for _, tc := range authzCases {
		for i, role := range authzRoles {
			t.Run(tc.name+"/"+role, func(t *testing.T) {
				env.t = t
				// Reads share one fixture; each write gets its own, so
				// one caller's change cannot affect the next.
				fixture := shared
				if tc.method != http.MethodGet {
					fixture = env.newFixture()
				}
				var requestBody any
				if tc.body != nil {
					requestBody = tc.body(fixture, env)
				}
				status, data := env.do(role, tc.method, tc.path(fixture, env), requestBody)
				if status != tc.want[i] {
					t.Errorf("%s %s as %s: status %d, want %d: %s",
						tc.method, tc.path(fixture, env), role, status, tc.want[i], strings.TrimSpace(string(data)))
				}
			})
		}
	}
}

// TestAuthorizationListsHideOtherBoards checks that lists leave out what
// the caller cannot open, where a status code cannot tell.
func TestAuthorizationListsHideOtherBoards(t *testing.T) {
	env := newAuthzEnv(t)
	f := env.newFixture()

	ids := func(role, path string) map[int64]bool {
		var list struct {
			Items []struct {
				ID int64 `json:"id"`
			} `json:"items"`
		}
		env.must(role, http.MethodGet, path, nil, http.StatusOK, &list)
		found := map[int64]bool{}
		for _, item := range list.Items {
			found[item.ID] = true
		}
		return found
	}

	for _, role := range authzRoles[:5] {
		wantVisible := role != roleOutsider
		if got := ids(role, "/boards")[f.BoardID]; got != wantVisible {
			t.Errorf("GET /boards as %s lists the board: %v, want %v", role, got, wantVisible)
		}
		if got := ids(role, "/boards?limit=50&offset=0")[f.BoardID]; got != wantVisible {
			t.Errorf("GET /boards page as %s lists the board: %v, want %v", role, got, wantVisible)
		}
		if got := ids(role, "/projects")[f.ProjectID]; got != wantVisible {
			t.Errorf("GET /projects as %s lists the project: %v, want %v", role, got, wantVisible)
		}
	}

	for _, path := range []string{"/boards", "/projects", "/tasks"} {
		if status, _ := env.do(roleAnonymous, http.MethodGet, path, nil); status != unauth {
			t.Errorf("GET %s anonymously: status %d, want 401", path, status)
		}
	}
}

// TestAuthorizationBoardActivityAfterDeletion checks that a board's workflow
// history outlives the board, for administrators only.
func TestAuthorizationBoardActivityAfterDeletion(t *testing.T) {
	env := newAuthzEnv(t)
	f := env.newFixture()
	activityPath := fmt.Sprintf("/boards/%d/activity?limit=10", f.BoardID)

	var history struct {
		Items []struct {
			Action    string         `json:"action"`
			ActorName string         `json:"actor_name"`
			Details   map[string]any `json:"details"`
		} `json:"items"`
		Total  int `json:"total"`
		Limit  int `json:"limit"`
		Offset int `json:"offset"`
	}
	// The fixture created the "Extra" status.
	env.must(roleViewer, http.MethodGet, activityPath, nil, ok, &history)
	if history.Total != 1 || len(history.Items) != 1 || history.Limit != 10 || history.Offset != 0 {
		t.Fatalf("history = %+v, want the one creation", history)
	}
	if entry := history.Items[0]; entry.Action != "status_created" || entry.ActorName != "Owner" || entry.Details["name"] != "Extra" {
		t.Errorf("entry = %+v", entry)
	}

	env.must(roleOwner, http.MethodDelete, fmt.Sprintf("/boards/%d", f.BoardID), nil, noContent, nil)

	want := statuses{notFound, notFound, notFound, notFound, ok, unauth}
	for i, role := range authzRoles {
		if status, data := env.do(role, http.MethodGet, activityPath, nil); status != want[i] {
			t.Errorf("history of a deleted board as %s: status %d, want %d: %s", role, status, want[i], data)
		}
	}
	env.must(roleAdmin, http.MethodGet, activityPath, nil, ok, &history)
	if history.Total != 1 {
		t.Errorf("history of a deleted board for the admin = %+v, want the one entry", history)
	}

	// A board that never existed is not found, for administrators too.
	if status, _ := env.do(roleAdmin, http.MethodGet, "/boards/999999999/activity", nil); status != notFound {
		t.Errorf("history of an unknown board as admin: status %d, want 404", status)
	}
}

// TestAuthorizationArchivedTaskIsReadOnly checks that changes to an archived
// task are refused with 409 only after the access checks: callers who may
// not see the task get 404 and viewers 403, as for an active task.
func TestAuthorizationArchivedTaskIsReadOnly(t *testing.T) {
	env := newAuthzEnv(t)
	f := env.newFixture()
	conflict := http.StatusConflict
	taskPath := fmt.Sprintf("/tasks/%d", f.ArchivedTaskID)
	edit := map[string]any{"name": "Edited", "description": "", "priority": "high"}
	move := map[string]any{"status_id": f.OtherStatus, "task_ids": []int64{f.ArchivedTaskID}}
	movePath := fmt.Sprintf("/boards/%d/tasks/%d/move", f.BoardID, f.ArchivedTaskID)

	tests := []struct {
		name         string
		method, path string
		body         any
		want         statuses
	}{
		{"update", http.MethodPatch, taskPath, edit, statuses{conflict, conflict, forbidden, notFound, conflict, unauth}},
		{"move", http.MethodPatch, movePath, move, statuses{conflict, conflict, forbidden, notFound, conflict, unauth}},
		{"comment", http.MethodPost, taskPath + "/comments", map[string]any{"body": "Late"}, statuses{conflict, conflict, forbidden, notFound, conflict, unauth}},
		{"archive again", http.MethodPost, taskPath + "/archive", nil, statuses{conflict, conflict, forbidden, notFound, conflict, unauth}},
		{"restore the active task", http.MethodPost, fmt.Sprintf("/tasks/%d/restore", f.TaskID), nil, statuses{conflict, conflict, forbidden, notFound, conflict, unauth}},
	}
	for _, test := range tests {
		for i, role := range authzRoles {
			if status, data := env.do(role, test.method, test.path, test.body); status != test.want[i] {
				t.Errorf("%s as %s: status %d, want %d: %s", test.name, role, status, test.want[i], data)
			}
		}
	}

	var got struct {
		Name       string  `json:"name"`
		ArchivedAt *string `json:"archived_at"`
		ArchivedBy *struct {
			ID string `json:"id"`
		} `json:"archived_by"`
	}
	env.must(roleViewer, http.MethodGet, taskPath, nil, ok, &got)
	if got.Name != "Archived" || got.ArchivedAt == nil || got.ArchivedBy == nil || got.ArchivedBy.ID != env.userIDs[roleOwner] {
		t.Errorf("archived task after refused changes = %+v", got)
	}

	// Deleting an archived task is allowed.
	env.must(roleEditor, http.MethodDelete, taskPath, nil, noContent, nil)
	if status, _ := env.do(roleOwner, http.MethodGet, taskPath, nil); status != notFound {
		t.Errorf("deleted archived task: status %d, want 404", status)
	}
}

// TestAuthorizationRequiresOrigin checks that a write from another site is
// refused before it reaches any permission check.
func TestAuthorizationRequiresOrigin(t *testing.T) {
	env := newAuthzEnv(t)
	f := env.newFixture()

	request, err := http.NewRequest(http.MethodDelete, fmt.Sprintf("%s/boards/%d", env.server.URL, f.BoardID), nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Origin", "https://evil.example.com")
	request.AddCookie(&http.Cookie{Name: "session", Value: env.sessions[roleOwner]})
	response, err := env.server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != forbidden {
		t.Fatalf("cross-site delete: status %d, want 403", response.StatusCode)
	}
	if status, _ := env.do(roleOwner, http.MethodGet, fmt.Sprintf("/boards/%d/tasks", f.BoardID), nil); status != ok {
		t.Fatalf("board is gone after a refused cross-site delete: status %d", status)
	}
}
