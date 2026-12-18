# Go Backend Engineering

A hands-on engineering journey from Go fundamentals to senior-level backend engineering through the development of a production-oriented distributed task management and processing platform.

This repository combines structured learning, practical engineering exercises, architectural decisions, and the continuous development of a real-world application.

## Project Goals

The project has two complementary goals:

1. Develop strong Go backend engineering skills through practical implementation.
2. Build a reliable, extensible task management platform with distributed task processing and real-time collaboration capabilities.

The practical application is the main environment for applying and validating the engineering concepts covered by the learning roadmap.

## Learning Objectives

- Master Go programming language and core engineering fundamentals.
- Understand data structures, algorithms, and memory management.
- Build reliable and scalable backend services.
- Design REST APIs and service-oriented architectures.
- Work with relational and NoSQL databases.
- Understand concurrency and parallel processing.
- Build distributed systems and asynchronous workers.
- Develop practical Linux and networking skills.
- Containerize applications with Docker.
- Learn Kubernetes and cloud infrastructure.
- Implement observability, monitoring, and reliability practices.
- Practice system design and production engineering.

## Technology Stack

### Currently used

- Go
- PostgreSQL
- Redis
- Docker
- Docker Compose
- Next.js
- React
- TypeScript
- WebSockets
- Prometheus
- Grafana
- Node Exporter
- GitHub Actions

### Planned technologies

- RabbitMQ
- Kubernetes
- OpenTelemetry

Technologies are introduced progressively. Their presence in this list does not imply that they are already implemented.

## Learning Roadmap

The roadmap is divided into twelve engineering stages.

| # | Stage | Status |
|---|---|---|
| 1 | Go Fundamentals | IN PROGRESS |
| 2 | Advanced Go and Concurrency | IN PROGRESS |
| 3 | Backend Engineering and REST APIs | IN PROGRESS |
| 4 | Databases and Data Modeling | IN PROGRESS |
| 5 | Testing and Software Architecture | IN PROGRESS |
| 6 | Distributed Systems and Message Queues | IN PROGRESS |
| 7 | Linux and Networking | IN PROGRESS |
| 8 | Docker and Containerization | IN PROGRESS |
| 9 | Kubernetes and Cloud Infrastructure | PLANNED |
| 10 | Observability and Production Reliability | IN PROGRESS |
| 11 | Performance Optimization | PLANNED |
| 12 | Senior-Level System Design | PLANNED |

A stage is not considered complete merely because a technology has been used once. Completion requires practical implementation, understanding of the underlying concepts, and appropriate validation.

## Practical Project: Task Platform

The practical project is a task management and distributed task processing platform built around Go.

It is evolving from a task processing backend into a collaborative project management application with dynamic workflows, real-time updates, and extensible architecture.

The system combines:

- A Go backend and REST API.
- PostgreSQL as the primary relational database.
- Redis Streams for asynchronous event processing.
- Independent concurrent workers.
- Authentication and authorization.
- A Next.js frontend.
- WebSocket-based real-time communication.

## Current Implementation

The following functionality has already been implemented in the repository.

### Backend and API

- Go HTTP API.
- Task creation, listing, editing, and deletion.
- Task priorities with Jira's five levels: `highest`, `high`, `medium` (default), `low`, `lowest`.
- Rich-text task descriptions stored as HTML and sanitized on the server with an allow-list (bluemonday): only the editor's formatting survives; scripts, styles, event handlers, images, and non-`http`/`https`/`mailto` links are removed.
- `POST /tasks` accepts `board_id`, `status_id` (create the task in a chosen column), `priority`, `description`, `assignee_id`, `due_date`, and `label_ids`; `PATCH /tasks/{id}` accepts `name`, `description`, `priority`, `assignee_id`, `due_date` (omitted keeps the value, `null` removes it), and `label_ids` (omitted or `null` keeps the labels, `[]` removes them).
- Board labels: colored labels defined per board (`GET`/`POST /boards/{id}/labels`, `PATCH`/`DELETE /boards/{id}/labels/{labelId}`); tasks carry `labels [{id, name, color}]`, up to 10 each.
- Task assignment: a task can be assigned to an owner or editor of its board; responses and events carry `assignee {id, name, email}`.
- Due dates: a calendar day, `due_date: "YYYY-MM-DD"` or `null`, without a time or time zone.
- Task comments in rich text, sanitized like descriptions: `GET /tasks/{id}/comments?limit&offset`, `POST /tasks/{id}/comments`, `PATCH` and `DELETE /tasks/{id}/comments/{commentId}`. Tasks carry `comment_count`.
- Task archive (web UI: see Frontend):
  - `POST /tasks/{id}/archive` and `POST /tasks/{id}/restore` (owner, editors and administrators) return the task. Archiving an archived task, or restoring an active one, returns `409 Conflict`.
  - `GET /boards/{id}/archived-tasks?q&limit&offset` lists a board's archived tasks for members of any role and administrators, newest first, as `{items, total, limit, offset}` (`limit` 1–100, default 20). `q` is a case-insensitive substring of the name, at most 200 characters.
  - Tasks carry `archived_at` and `archived_by {id, name, email}`, both `null` for an active task.
  - An archived task keeps its status (column) but is not shown in the column. It stays readable (task, activity, comments), but editing it, moving it, or adding, editing or deleting its comments returns `409 Conflict` until it is restored; it can still be deleted. Restoring puts it at the end of its column.
  - Archived tasks are left out of board task lists, the dashboard task list, every task count (boards, projects, workflow statuses, labels) and project analytics.
- Server-side task pagination with `limit`, `offset`, and `total` response metadata.
- PostgreSQL persistence and database migrations.
- Board membership and role-based access checks for tasks.
- Authentication and protected API routes.

### Boards

- Board data model and PostgreSQL persistence.
- Board creation and listing through the REST API. `GET /boards?limit&offset` returns one page with `total`; without them every board is listed.
- Renaming (`PATCH /boards/{id}` with `{name}`) and deleting (`DELETE /boards/{id}`) by the owner or an administrator. Deleting a board deletes its tasks, their comments, its workflow and its memberships; a user's default board cannot be deleted (`409 Conflict`).
- Default board creation for users.
- Task-to-board association through `board_id`.
- Listing tasks belonging to a selected board.
- Paginated board task retrieval.
- Board access checks: users can access the boards they are members of (as owner, editor or viewer), while administrators can list and access all boards.
- Shared boards: the owner adds registered users by email as **editors** (read and change every task on the board) or **viewers** (read only). Membership is stored in `board_members`; every board has exactly one owner.
- Member management API: `GET /boards/{id}/members`, `POST /boards/{id}/members` (`{email, role}`), `PATCH /boards/{id}/members/{userId}` (`{role}`) and `DELETE /boards/{id}/members/{userId}`. Only the owner or an administrator manages members; any member may leave a board.
- Email invitations: when SMTP is configured, adding an email that has no account sends an invitation (`202 Accepted`) instead of failing. The link opens `/invite/{token}`, where the person chooses a name and password; the account is created with the ordinary `user` role and joins the board with the invited role. Owners and administrators list, resend and revoke pending invitations: `GET /boards/{id}/invitations`, `POST /boards/{id}/invitations/{invitationId}/resend`, `DELETE /boards/{id}/invitations/{invitationId}`. The public endpoints are `GET /auth/invitations/{token}` and `POST /auth/invitations/{token}/accept` (`{name, password}`).
- A viewer's write attempt returns `403 Forbidden`; a board the user is not a member of returns `404 Not Found`, so its existence is not revealed.

### Projects

- A project groups boards: `GET`/`POST /projects`, `GET`/`PATCH`/`DELETE /projects/{id}` (`{name, description}`), and `PUT /boards/{id}/project` with `{"project_id": N}` or `{"project_id": null}` to move a board in or out.
- Board responses carry `owner_id` and `project {id, name}` (or `null`).
- Project analytics: `GET /projects/{id}/analytics` returns totals (open, done, overdue, due within 7 days, open and unassigned), open tasks by priority, progress by board, the top 10 assignees by open tasks, and tasks created per week over the last 8 weeks.
- Web UI: `/projects` lists and creates projects; `/projects/{id}` shows the analytics and the project's boards, and lets the manager edit or delete the project and add or remove boards. Board cards link to their project.

### Dynamic Workflow

- Every board has its own workflow: the columns are rows in `board_statuses` (name, color, position, initial flag), not constants in the code.
- A new board gets a software development workflow from a database trigger: **Pending** (initial) → **Assigned** → **In Development** → **Code Review** → **Testing** → **Returned** / **Done**. A manager creates tasks in Pending, assigns them, and they move through development, review and testing until they are returned or done. Migration 017 moved existing boards to this workflow too.
- Workflow API (owner or administrator only): `GET /boards/{id}/statuses`, `POST /boards/{id}/statuses` (`{name, color, is_initial, is_final}`), `PATCH /boards/{id}/statuses/{statusId}`, `PUT /boards/{id}/statuses/order` (`{status_ids}`) and `DELETE /boards/{id}/statuses/{statusId}?target_status_id=N`. Members of any role may read the workflow.
- New tasks start in the board's initial status. Tasks in the board's final status are done: project analytics count them as done and they are never shown as overdue. A board has exactly one initial and one final status (the flags move by setting them on another status, never by clearing them) and at most 20 statuses; names are unique per board, ignoring case.
- Deleting a status that holds tasks moves them to the chosen target status of the same board, after its existing tasks, and records a move in each task's activity. Only active tasks count: a status that holds only archived tasks is deleted without a target, and its archived tasks move to the initial status (with a move in their activity), where a restore puts them. The initial status, the final status and the last remaining status cannot be deleted.
- A task may move to any status of its own board.
- Workflow editor on the Kanban page for the board owner: add, rename, recolor, reorder, choose the initial column, and delete a column after choosing where its tasks go.

### Kanban and Task Ordering

- Kanban board page with one column per status of the board's workflow, colored by the status.
- Drag and drop between columns and within a column.
- Persistent task positions per board and status column.
- Atomic task move: `PATCH /boards/{id}/tasks/{taskId}/move` (`{status_id, task_ids}`) changes the status, saves the destination column order, closes the gap in the source column, and records the `task.moved` Outbox event and the activity entry in one transaction.
- Concurrent moves on a board are serialized by a board row lock; a move built from an outdated view of the column (a task added, removed or reordered by someone else) is rejected with `409 Conflict` and changes nothing.

### Activity History

- Task activity records for creation, field edits, moves (including moves caused by deleting a status), archiving, restoring, and deletion.
- Board workflow history: every column change is recorded in `board_activity` in the same transaction as the change and its `board.workflow_changed` event — `status_created` (name, color, initial and final flags), `status_updated` (the changed fields with their old and new values; an update that changes nothing is recorded too), `statuses_reordered` (old and new column order) and `status_deleted` (name, and the target column and number of moved tasks when tasks were moved). A failed change records nothing. Board names, labels, members and invitations are not recorded.
- Each record stores the acting user, a timestamp, and the change details. A deleted user's records stay, without the user.
- Paginated activity APIs, newest first, with `items`, `total`, `limit` (1–100, default 20) and `offset`: `GET /tasks/{id}/activity` and `GET /boards/{id}/activity` (board entries also carry `actor_name`).
- Access rules:
  - Task history: members of the task's board (any role) and administrators; anyone else gets `404`. After the task is deleted, only administrators can read its history.
  - Board workflow history: members of the board (owner, editor, viewer) and administrators; anyone else gets `404`, as for the board. After the board is deleted, only administrators can read its history, while any remains.
- Retention: history is kept forever by default. `ACTIVITY_RETENTION_DAYS=N` (an integer from 1 to 36500) makes the API delete task and board activity older than N days, once at start and then every 24 hours, in batches of 1000 rows; `0` or unset keeps everything, and a negative, larger or non-numeric value stops the API at start.
- Activity history view in the dashboard; a **Workflow history** list (who, when, what) in the board's workflow editor, reloaded whenever the board's columns change.

### Distributed Processing

- Redis Streams and consumer groups.
- Transactional Outbox Pattern.
- Outbox publication retries with exponential backoff; an event that keeps failing is marked failed instead of blocking the queue.
- Per-task event ordering: while an event waits for a retry, later events of the same task wait too, and other tasks are not delayed.
- Outbox events published in batches of up to 100 per transaction, woken by PostgreSQL `LISTEN/NOTIFY` as soon as the writing transaction commits; a 1-second poll remains as a fallback.
- Configurable concurrent worker pool.
- Retry handling.
- Dead Letter Queue.
- Idempotent event processing.
- Processing leases and lease renewal.
- Atomic processing mark: the worker sets `processed_at` once and never changes the task's status, which belongs to the board's workflow.
- Pending message recovery.
- Graceful worker and application shutdown.
- The worker identifies a task by its ID and creation time, so a task edited before its `task.created` event is processed is still processed instead of failing into the dead-letter stream.
- Job actions for administrators: `POST /admin/jobs/outbox/{id}/retry` makes a failed or waiting outbox event due now with its attempts reset, `POST /admin/jobs/outbox/retry-failed` does it for every failed event, `POST /admin/jobs/dead-letters/{id}/replay` moves a dead letter back to the stream, and `DELETE /admin/jobs/dead-letters/{id}` deletes it. Each action is logged with the administrator's ID.
- Job monitoring for administrators: `GET /admin/jobs` returns the outbox state (pending, retrying, failed, oldest pending event, publication latency), the stream and consumer group (length, undelivered and unacknowledged messages, consumers), the dead-letter stream, worker processing (in progress, stale leases, end-to-end latency), and events per hour and per type over the last 24 hours. The `/admin/jobs` page shows it as a pipeline and refreshes every 5 seconds.

### Authentication and Security

- Email/password registration and login.
- Argon2id password hashing, at most one hash per CPU at once (`internal/identity/hashing.go`): further sign-ins wait up to 10 s, then get `503` with `Retry-After`.
- Server-side sessions.
- Hashed session tokens.
- HttpOnly cookie authentication.
- Logout.
- Authentication middleware.
- Protected routes and board membership and role checks.
- Login and registration rate limits per client IP address, plus a login limit per account that changing the IP address does not bypass.
- Client IP addresses behind proxies are read from `X-Forwarded-For` only when the request comes from a trusted proxy (`TRUSTED_PROXIES`).
- Changes per user are limited to 5 a second in bursts of up to 30 (`429` with `Retry-After`); reads are not limited.

### Real-time Communication

- WebSocket connections.
- Authenticated WebSocket clients.
- Origin validation.
- Real-time task notifications: `task.created`, `task.updated`, `task.moved`, `task.archived`, `task.restored`, and `task.deleted`.
- Real-time workflow notifications: `board.workflow_changed` (`change` is `status_created`, `status_updated`, `statuses_reordered` or `status_deleted`).
- Membership-based event delivery: events of a board's tasks and workflow reach every member of the board. Administrators receive all events.
- Live Kanban board: moves, edits, creations, deletions, archives and restores, and workflow changes made in another browser appear without a page refresh. A workflow change makes the board reload its columns and tasks.
- Reconciliation with the REST API after every (re)connection; events that arrive meanwhile are buffered and applied afterwards.
- Duplicate events, and events older than one already applied to the same task, are ignored on the Kanban board and the dashboard.
- Slow-client handling.

### Frontend

- Next.js application.
- Authentication pages.
- Dashboard.
- Task listing and creation.
- Board selection in the dashboard.
- Board creation from the dashboard.
- Boards page listing boards with their task counts, twelve per page with page links (`/boards?page=N`), and rename and delete buttons for owners and administrators. Deleting a board with tasks asks for its name.
- Live board changes: a renamed board updates on open Kanban pages and in the dashboard board picker; a deleted board shows a notice on open Kanban pages and leaves the dashboard picker.
- Pagination controls for the dashboard task list.
- Task popup with a rich-text editor (TipTap) and a priority picker, used to create tasks on the Kanban board (from the header or a column's **+** button) and on the dashboard, and to open and edit a task by clicking its card.
- Priority icons on Kanban cards and in the dashboard task list.
- Assignee picker with "Assign to me" in the task popup, assignee avatars on Kanban cards, an assignee column on the dashboard, and an "Only my tasks" filter on the Kanban board.
- Label picker in the task popup, which can also create a label; label chips on Kanban cards and in the dashboard list; a label filter and a **Labels** panel (add, rename, recolor, delete) on the Kanban board.
- Due date picker in the task popup; due badges on Kanban cards and a due column on the dashboard, amber on the day and red once overdue.
- Comments in the task popup: add, edit your own, delete, and load more; a comment count on Kanban cards. Open popups reload comments when another browser changes them.
- Task archive: an **Archive** button in the task popup (owners, editors and administrators, on the Kanban board and the dashboard) takes the task off the board at once. The **Archive** page in the sidebar (`/archive?board&page&q`) lists one board's archived tasks at a time (task, column, who archived it and when), with a board selector, a search by name, 20 per page with a "Page X of Y" indicator and **Previous**/**Next** buttons, and a **Restore** button for owners, editors and administrators; viewers only read the list. The page is not updated live: it reloads when the board, page or search changes and after a restore. Archived tasks leave and restored tasks return on open Kanban pages and the dashboard without a refresh. Task activity shows **Archived** and **Restored** entries.
- Next.js API proxy routes for boards, board tasks, members, workflow statuses, board workflow history, and the task archive (archive, restore, archive list).
- Kanban columns rendered from the board's workflow, and the workflow editor.
- Dashboard task statistics by priority.
- A shared keyboard-accessible dropdown (`web/src/components/ui/select.tsx`, a WAI-ARIA select-only combobox) for every choice list (board pickers, member roles, the column a deleted column's tasks move to, the board to add to a project, task priority, status and assignee, and the Kanban label filter) instead of the native `<select>`.
- Live connection status.
- Real-time task updates.
- Responsive dashboard interface.
- Design tokens (CSS custom properties for colours, radii and shadows) in `web/src/app/styles/01-tokens.css`; `web/src/app/globals.css` imports Tailwind and the ordered style partials in `web/src/app/styles/`.
- Dates and times are formatted in one en-US style through `web/src/lib/format.ts`: "Dec 8, 2026", "Dec 8, 2026, 2:05 PM" (always with the year), "2:05 PM". Client components use the browser's local time, the server-rendered dashboard date uses the server's time zone, and calendar days such as due dates and analytics weeks ("Dec 8") are read as UTC days, so they show the same day in every time zone.
- Shared frontend helpers: page arithmetic and `?page=` parsing for the paginated lists and their server pages (`web/src/lib/pagination.ts`), Escape handling for dialogs and the task popup (`web/src/hooks/use-escape-key.ts`), and closing dropdowns on a click outside (`web/src/hooks/use-outside-click.ts`).

### Testing and Quality

- Unit tests.
- Integration tests.
- End-to-end task processing tests.
- PostgreSQL and Redis integration testing.
- Transaction rollback tests that force Outbox insert failures.
- Concurrency test for simultaneous task moves on one board.
- Workflow integration tests: template statuses, create and edit, permissions, reorder, and deletion that moves tasks.
- Activity history tests: one `board_activity` entry per workflow change with the expected details and none for a failed change; who may read board history, also after the board is deleted; retention deleting only rows older than the cutoff from both history tables, across several batches.
- Outbox retry tests against PostgreSQL: a failing event does not block other tasks, per-task order is kept, and retries stop after the attempt limit.
- Go race detector.
- `go vet` static analysis.
- Integration tests get a schema or database of their own (`internal/testdb`), so they run the same against a development database and an empty one.
- Continuous integration (`.github/workflows/ci.yml`) on every push to `main` and every pull request: `gofmt`, `go vet`, all tests with the race detector against PostgreSQL 18 and Redis 8, `staticcheck` and `govulncheck`; for the frontend `tsc`, ESLint, the Vitest unit tests and a production build.
- Frontend unit tests with Vitest and Testing Library in jsdom (`web/src/**/*.test.ts(x)`): the shared `Select` dropdown (opening, keyboard navigation, selection, Escape and Tab, outside clicks, disabled state, type-ahead), API error messages (`readError`), task priority helpers and the priority picker, the logout button, due-date states, the date formatters (`web/src/lib/format.ts`), the pagination helpers (`web/src/lib/pagination.ts`), and the `useEscapeKey` and `useOutsideClick` hooks (`web/src/hooks/`). They mock `fetch` and the Next.js router and need no running services. Run them with `npm --prefix web run test`; they need Node.js 24.15 or newer (`engines` in `web/package.json`).

Run the tests locally with PostgreSQL and Redis from `docker-compose.yml`:

```bash
scripts/integration-test.sh ./cmd/... ./internal/...
```

The script reads the database, Redis and application settings from `.env` without printing them, sets `POSTGRES_INTEGRATION=1` and `REDIS_INTEGRATION=1`, and runs `go test -race -count=1` with the given arguments. A plain `go test` without the two variables runs only the unit tests.

### Load Testing

`loadtest/run.sh` measures how many concurrent users one server runs. Each VPS size is one Docker container (`loadtest/vps`) in which PostgreSQL 18, Redis and the API share one CPU and memory limit, as on a small server. `cmd/loadtest` drives it from outside:

- **Active users.** Teams of 10 users share a board. Each user keeps a WebSocket open, keeps its copy of the columns current from the events like the board page, and every 5 seconds on average opens the board (55%), moves a task (30%), or creates or deletes one (15%). Users are added step by step; a step passes while HTTP p95 ≤ 500 ms, WebSocket delivery p95 ≤ 2 s (from the move request to a teammate's event) and failures ≤ 1%. `409` conflicts from teammates moving the same column are expected and not failures.
- **Sign-ins.** More and more users sign in at once with their passwords (Argon2id, 64 MiB per hash), each from its own address behind a trusted proxy.

```bash
loadtest/run.sh                              # 1:1g 1:2g 2:2g 2:4g 4:4g
PROFILES="2:4g" loadtest/run.sh              # one size
LOADTEST_ARGS="-think 30s" loadtest/run.sh   # calmer users
```

Results on a 12-thread desktop under WSL 2 (December 2026; a cloud vCPU is often slower). Active users were measured three times: in the first run, after outbox batching, and now, after the per-request savings in *Cost per request*. The sign-in columns come from the first run; the later changes do not touch sign-ins:

| VPS | Active users | Fails at | After outbox batching | First run | Sign-ins/s | Memory at 128 sign-ins at once |
|---|---:|---:|---:|---:|---:|---:|
| 1 vCPU, 1 GB | 400 | 600 | 400 | 200 | ~6 | 466 MB |
| 1 vCPU, 2 GB | 400 | 600 | 300 | 300 | ~6 | 466 MB |
| 2 vCPU, 2 GB | 1600 | 2400 | 1200 | 600 | ~14 | 466 MB |
| 2 vCPU, 4 GB | 1600 | 2400 | 1200 | 600 | ~14 | 466 MB |
| 4 vCPU, 4 GB | 3200 | 4800 | 2400 | 1200 | ~23 | 722 MB |

What the runs show:

- **CPU decides capacity: about 800 active users per vCPU from 2 vCPU up, 400 on one.** Below the limit, HTTP p50 is 2–3 ms and p95 under 20 ms at any size, and the steady load needs 200–850 MB; extra memory adds nothing.
- **Batching the outbox doubled capacity from 2 vCPU up.** Before, the publisher sent one event per transaction and fell behind the writes first. Now it keeps up until the CPU is saturated.
- **Cheaper requests added another third.** HTTP p50 halved after these changes (from 5–6 ms to 2–3 ms); they were measured together, so the share of each is not known. Retrying a conflicting move instead of reloading the board cut the `409`s at the edge: on 2 vCPU with 1600 users, 457 instead of 1612.
- **Past the limit the server still falls off a cliff, not a slope.** At 100% CPU WebSocket delivery goes from about 1 s to 8–25 s, boards go stale, and more moves conflict. On 4 vCPU the CPU never reached 100% (76–91%), so the load generator sharing the host is probably part of that limit.
- **Real-time delivery takes ~15–20 ms when the server is not busy**, down from ~450 ms: `LISTEN/NOTIFY` wakes the publisher at commit instead of a 500 ms poll.
- **Sign-ins are bound by CPU.** Each takes ~75 ms of CPU, so one vCPU signs in about 6–7 people a second, and a crowd of 1000 waits more than two minutes on 1 vCPU.
- **Sign-in crowds no longer take the server down.** The first run had no bound on Argon2id hashes, which hold 64 MiB each: 8 sign-ins at once got a 1 GB server killed for memory (Docker reported `OOMKilled`, exit 137), 32 a 2 GB one. Now at most one hash per CPU runs (`GOMAXPROCS`, which follows the container's CPU limit); other sign-ins wait their turn for up to 10 s and then get `503` with `Retry-After`. 128 sign-ins at once stay under 470 MB on 1–2 vCPU. On 1 vCPU about 40% of them wait the full 10 s and get `503`; on 2 vCPU and more all get in.

### Monitoring and Observability

- Prometheus for metrics collection.
- Node Exporter for exposing available system and runtime metrics.
- Grafana for metrics visualization and dashboards.
- Prometheus scrapes configured targets every 15 seconds.
- Prometheus metrics retention: 15 days.
- Persistent Docker volumes for Prometheus and Grafana data.
- Initial `Go Backend Monitoring` Grafana dashboard with service availability metrics.

Local monitoring endpoints:

| Service | URL |
|---|---|
| Prometheus | `http://localhost:9090` |
| Grafana | `http://localhost:3001` |
| Node Exporter metrics | `http://localhost:9100/metrics` |

Grafana uses the `admin` username and the password configured through
`GRAFANA_ADMIN_PASSWORD` in the local `.env` file.

The current Node Exporter setup does not mount the host root filesystem.
Therefore, full host-level CPU, memory, and disk monitoring is not configured yet.

The current implementation is a working foundation. The features listed in the development roadmap below are not considered implemented until they have been developed and tested.

## Product Development Roadmap

This roadmap describes the planned evolution of Task Platform into a collaborative task management application.

### Phase 1 — Task Management

Status: IN PROGRESS

- [x] Implement task CRUD operations.
- [x] Edit task title and supported task fields.
- [x] Add and edit task descriptions.
- [x] Delete tasks with appropriate authorization.
- [x] Implement server-side task pagination (`limit`, `offset`, and `total`).
- [x] Implement frontend pagination controls and page navigation.
- [ ] Preserve correct task counts and pagination after modifications.
- [x] Add frontend tests (Vitest and Testing Library unit tests in CI; integration tests: see Phase 8).

### Phase 2 — Board Architecture

Status: IN PROGRESS

Introduce the board concept as the foundation for dynamic task workflows.

- [x] Design and implement the Board data model.
- [x] Associate tasks with boards.
- [x] Implement board creation and retrieval APIs.
- [x] Implement initial board ownership and access checks for users and administrators.
- [x] Support multiple boards and default boards for users.
- [x] Add a dedicated frontend page listing boards and task counts.
- [x] Implement shared board membership and participant access.
- [ ] Ensure the model can be extended to projects and organizations.

### Phase 3 — Dynamic Workflow Management

Status: DONE

Workflow statuses are stored as database records rather than hardcoded Go enums.

The board owner (and administrators) manage the columns displayed on a board.

- [x] Create workflow statuses dynamically.
- [x] Rename and edit statuses.
- [x] Delete statuses safely.
- [x] Configure status colors.
- [x] Configure the initial status for new tasks.
- [x] Reorder workflow columns.
- [x] Define behavior when deleting a status that contains tasks: they move to a chosen status of the same board.
- [x] Validate task status transitions on the backend: the target status must belong to the task's board; any such transition is allowed.
- [x] Restrict workflow management to the board owner and administrators.

Example workflow:

`Pending → Assigned → In Development → Code Review → Testing → Returned / Done` (the default template of new boards)

The workflow must remain configurable. Adding a new status must not require changing application source code.

### Phase 4 — Kanban Board and Drag & Drop

Status: IN PROGRESS

- [x] Implement a dynamic Kanban board interface.
- [x] Render columns from backend workflow configuration.
- [x] Display tasks inside their current status columns.
- [x] Move tasks between columns using drag and drop.
- [x] Reorder tasks within a column.
- [ ] Reorder columns using drag and drop. Columns are currently reordered with buttons in the workflow editor.
- [x] Persist task positions.
- [x] Validate moves and permissions on the backend.
- [x] Handle concurrent task movement safely.
- [ ] Support loading tasks by column with pagination. The board currently loads all of its tasks in pages of 100, up to 2000 tasks; reordering is limited to boards with at most 2000 tasks.

### Phase 5 — Real-time Collaboration

Status: DONE

Extend the existing WebSocket implementation to synchronize all relevant board and task operations.

Planned event types include:

| Event | Purpose |
|---|---|
| `task.created` | A task was created |
| `task.updated` | A task was edited |
| `task.deleted` | A task was deleted |
| `task.moved` | A task changed status or position |
| `task.archived` | A task was archived |
| `task.restored` | An archived task was restored to its column |
| `board.workflow_changed` | A workflow status was created, modified, reordered or deleted (`change` names which) |

Requirements:

- [x] Broadcast task creation, editing, deletion, and movement.
- [x] Broadcast workflow changes.
- [x] Synchronize connected clients without manual page refresh.
- [x] Validate event access and user permissions.
- [x] Handle duplicate and out-of-order events.
- [x] Implement client reconnection with exponential backoff and jitter.
- [x] Reconcile frontend state with the REST API after reconnection.
- [x] Test multiple users modifying the same board.
- [x] Preserve consistency between PostgreSQL state and published events.

Architectural requirement: PostgreSQL remains the source of truth. Persistent state changes and their corresponding Outbox events must be committed atomically. WebSockets deliver notifications and updates; they do not replace REST APIs or become the primary data store.

### Phase 6 — Activity History

Status: DONE

- [x] Record task creation and deletion.
- [x] Record task field changes.
- [x] Record status and position changes.
- [x] Record workflow configuration changes (column created, updated, reordered and deleted; `GET /boards/{id}/activity`).
- [x] Associate each activity with the responsible user.
- [x] Store timestamps and relevant change details.
- [x] Provide an activity history interface.
- [x] Define access and retention rules (board members and administrators read the history, administrators also after deletion; `ACTIVITY_RETENTION_DAYS`, forever by default).

### Phase 7 — Extended Project Management

Status: DONE

- [x] Task assignment.
- [x] Task priorities.
- [x] Comments.
- [x] Due dates.
- [x] Labels (board labels replace free-form tags).
- [x] Project management.
- [x] Project-level task organization (boards grouped into projects).
- [x] Project analytics.
- [x] Background job monitoring dashboard.
- [x] Task archive (manual archive and restore, archive list).

### Phase 8 — Testing and Product Hardening

Status: DONE

- [x] Expand unit test coverage (service packages without a database: `task` from 62% to 94%, `identity` from 64% to 92%; invitations, every board operation against failing and missing storage, canceled requests and validation before storage).
- [x] Add integration tests for task CRUD (`internal/httpapi/tasks_integration_test.go`: create, read, edit, clear and delete through the API, with validation).
- [x] Test pagination and filtering (page walks, limits and invalid parameters; task lists scoped to the board and to what the caller may see. The board filters in the UI run in the browser).
- [x] Test dynamic workflow operations (create, rename, reorder and delete statuses, change the initial status, move and reorder tasks, refuse stale moves).
- [x] Test concurrent task movement (`internal/httpapi/concurrency_integration_test.go`: parallel creates, moves into one column, reorders of one column and moves of one task; every request succeeds or gets `409`, and no two tasks share a position).
- [x] Test WebSocket event delivery (`internal/httpapi/realtime_integration_test.go`: request → outbox → Redis Pub/Sub → hub → browsers, for every task and board event).
- [x] Test multi-user synchronization (owner, editor, viewer, outsider and administrator connected at once: members receive the board's events in order, a member who leaves stops receiving them, others never do).
- [x] Test authorization boundaries (`internal/httpapi/authorization_integration_test.go`: every role against every board, task, project and admin route).
- [x] Add end-to-end tests for complete user workflows (`cmd/api/main_e2e_test.go`: the whole application, as `main` runs it, on a database of its own; sign up, sign in, set up a board, invite a second user by email, accept, work on a task together with live updates, worker processing, comments, activity, project analytics, sign out, graceful shutdown).
- [x] Run race detection and static analysis (CI on every push: all tests with `-race`, `go vet`, `staticcheck` and `govulncheck`; the first runs fixed two staticcheck findings and moved to Go 1.27.5 and `golang.org/x/net` v0.64.0 for two reachable vulnerabilities).
- [x] Validate database consistency under failure scenarios (`internal/httpapi/failure_integration_test.go`: every change fails at commit, at its outbox write and by a client that gives up mid-transaction, and leaves no trace; `internal/outbox/publisher_failure_integration_test.go`: events survive a Redis outage and a crash between Redis and PostgreSQL, delivered at least once).

## Future Engineering Roadmap

After the main product functionality is implemented and validated, development will focus on production engineering.

### Security and Multi-tenancy

- Multi-tenant SaaS architecture.
- Independent organizations.
- Organization membership.
- Role and permission management.
- Organization invitations (board invitations exist).
- Project-level access control.
- Google OAuth integration.

### Infrastructure and Deployment

- Production deployment.
- Docker-based application containerization.
- Kubernetes.
- Cloud infrastructure.
- Continuous deployment with GitHub Actions (CI exists).
- Environment and secrets management.
- Backup and recovery procedures.

### Observability and Reliability

- Structured logging.
- Application-level Prometheus metrics for the Go backend.
- Extended Grafana dashboards for application and infrastructure metrics.
- OpenTelemetry tracing.
- Distributed request tracing.
- Health checks and readiness probes.
- Alerting.
- Failure recovery and reliability testing.

### Performance Engineering

- Database query optimization.
- Index analysis.
- Profiling with Go tools.
- CPU and memory benchmarks.
- Load testing (first round done: see Load Testing).
- Worker throughput analysis.
- Redis performance analysis.
- API latency optimization.
- Concurrency and resource utilization analysis.

### Senior-Level System Design

- Scalability and capacity planning.
- Distributed consistency.
- Failure isolation.
- Backpressure and rate limiting.
- Caching strategies.
- Database scaling strategies.
- Event-driven architecture.
- Trade-off analysis and architectural documentation.

## Engineering Principles

The following principles guide implementation decisions throughout the project.

1. **PostgreSQL is the source of truth.** Persistent application state must be stored and validated in the database.
2. **Backend authorization is mandatory.** Frontend restrictions are not a substitute for server-side permission checks.
3. **Transactions protect consistency.** Related database changes must be atomic.
4. **Outbox protects event publication.** Persistent changes and corresponding events must not become inconsistent.
5. **Event processing must tolerate retries.** Consumers and event handlers should be idempotent where required.
6. **WebSockets synchronize clients.** REST APIs remain responsible for querying and modifying persistent state.
7. **Workflow configuration is data-driven.** The board owner and administrators must be able to create and manage statuses without code changes.
8. **Concurrency must be tested.** Shared state and concurrent operations must be validated with appropriate tests and the race detector.
9. **Changes must be incremental.** Existing functionality and architectural guarantees must be preserved when adding new capabilities.
10. **Implementation must be verifiable.** Features are marked as complete only after appropriate tests and validation.

## Architectural Decisions

### Atomic task moves

A Kanban move used to be two requests: a status update followed by a column reorder. If the second request failed, the task kept its new status but not its new order. A move is now a single request and a single transaction:

1. Lock the board row (`SELECT … FOR UPDATE`). All moves on a board are serialized, and the lock also checks the caller's role: a non-member gets `404`, a viewer `403`.
2. Lock the task row and confirm that it belongs to the board.
3. Lock the destination column and compare its tasks with the `task_ids` sent by the client, both as a set and, apart from the moved task, in order. A mismatch means the client's view is outdated: the request fails with `409 Conflict` and nothing changes.
4. Update the status, write all destination positions with one `UPDATE … FROM unnest(…)` statement, and renumber the source column.
5. Insert the `task.moved` Outbox event and the `moved` activity entry.

Moving a task to the position it already has is a no-op and produces no event. The older `PATCH /boards/{id}/tasks/order` endpoint is kept for compatibility; it does not publish events, and the frontend no longer uses it.

### Outbox retries

The publisher used to take the oldest unpublished event every time. When that event could not be published, the publisher retried it forever, and every event after it waited: WebSocket notifications and task processing stopped.

Each event now has a retry schedule (`next_attempt_at`) and a terminal state (`failed_at`):

- A failed attempt is rescheduled after `1s × 2^(attempt − 1)`, capped at 5 minutes.
- After 20 attempts, about an hour of retries, the event is marked failed and is no longer retried. An event that cannot succeed, such as an unsupported event type, is marked failed at once.
- The publisher takes the oldest event that is due, skipping any task that still has an earlier event waiting for a retry. Events of one task stay in order; other tasks are not held up.

Failed events keep their `last_error`. Once the cause is fixed, an administrator queues them again from the `/admin/jobs` page, one at a time or all at once. A retried event goes out after any later events of the same task that were already published; pages that already applied a later event of the task ignore it, but a page opened in between may show the older state until the task changes again or the page is reloaded.

### Outbox publication

The publisher used to publish one event per transaction and look for work every 500 ms, so a real-time update waited ~450 ms on an idle server, and under load the outbox fell behind the writes.

- **Wakeup.** Migration 026 adds a statement-level trigger on `outbox_events` that calls `pg_notify('outbox_events', '')`. Postgres delivers the notification when the transaction commits, drops it on rollback, and merges duplicates within a transaction. `outbox.Listen` holds one pool connection in `LISTEN outbox_events` and wakes the publisher through a channel with a buffer of one, so a burst of commits costs one wakeup. It also wakes the publisher whenever it (re)connects, because notifications sent while nobody listened are lost. The publisher still polls every second, for lost wakeups and for retries that come due.
- **Batches.** `PublishBatch` locks up to 100 due events with `FOR UPDATE SKIP LOCKED`, publishes them, records each failure with its own retry schedule, marks the published ones with one `UPDATE … WHERE id = ANY(…)`, and commits once. A batch still takes at most one event per task, so a task's events keep their order; the publisher drains until a batch comes back empty, so a task's next event goes out in the following batch instead of waiting for the poll. A failed event does not hold back the rest of its batch.
- **Delivery stays at least once.** If the commit fails after Redis accepted the events, the whole batch is published again; the workers skip events their idempotency records already hold, and pages ignore events they already applied.

### Board invitations

Migration 024 creates `board_invitations`. A board owner or an administrator invites an email that has no account; registered users are still added directly.

- **Tokens.** The link carries 32 random bytes; only their SHA-256 hash is stored, like session tokens. A link is valid for 7 days and works once. Inviting the same email again, or resending, replaces the token and the expiry, so the previous link stops working; revoking deletes the invitation.
- **Acceptance.** One transaction locks the invitation, creates the user (role `user`, email marked verified because the link proves it was read) with a default board and a session, adds the memberships and marks the invitations accepted. Every pending invitation of that email is accepted together, since once the email has an account they could not be accepted any other way. If the email was registered in the meantime, the link answers `409` and the owner adds the account directly.
- **Email.** `internal/mail` speaks SMTP with `net/smtp`: `SMTP_SECURE=tls` requires STARTTLS, `ssl` uses TLS from the first byte (usually port 465), and credentials are never sent unencrypted. Messages are multipart text and HTML; names in them are escaped. The email is sent after the invitation is committed; if sending fails, the API answers `502`, the invitation stays pending and can be resent.
- **Configuration.** `SMTP_HOST`, `SMTP_PORT`, `SMTP_USER`, `SMTP_PASS`, `SMTP_SECURE`, `SMTP_FROM` and `SMTP_FROM_NAME`. Without `SMTP_HOST`, invitations are off and unknown emails are rejected as before. Links point to `APP_ORIGIN`.
- **Abuse.** Link lookups share the login rate limit per client address, acceptance the registration limit.

### Job monitoring

`internal/monitoring` builds a snapshot of the job pipeline on request; it keeps no state and adds no work to publishing or processing.

- **Consistency.** The PostgreSQL figures come from one read-only `REPEATABLE READ` transaction. Redis is read right after, so the two parts can differ by the events handled in between. If Redis cannot be read, the snapshot still returns the PostgreSQL part and reports the error.
- **Cost.** Pending and failed events are counted through partial indexes (migration 023 adds the one for failed events). The 24-hour figures need no index on `created_at`: ids grow with creation time, so the query finds the newest event older than 24 hours by walking the primary key backwards and reads only the ids after it.
- **Health.** The page marks the outbox *critical* when an event gave up and *warning* when events are retrying or the oldest pending one waits over a minute; the stream when its group is missing or Redis is unreachable, or when more than 100 messages are undelivered or one has waited over 30 seconds (the claim threshold); the workers when no consumer read in the last 10 seconds (they block for 2 seconds at a time), or when fewer are active than configured or a processing lease ran out.
- **Access.** Administrators only: the snapshot covers every user's events.
- **Dead letters.** Replaying runs one Lua script that adds the entry's event fields to the stream as a new message and deletes the entry, so a message is never lost or duplicated between the two streams. The worker's idempotency record skips an event that was processed after all.

### Cost per request

The load test showed that capacity is bound by CPU, so work done on every request or event was cut down:

- **Sessions.** Every authenticated request read its session with an `UPDATE` that set `last_seen_at`, taking a row lock and writing WAL even for reads. The session is now read with a `SELECT`, and `last_seen_at` is written only when it is older than a minute, in the same statement.
- **WebSocket fan-out.** The hub indexes connected clients by user. An event goes to the board's members and to administrators without walking every connection under the hub's lock, so its cost no longer grows with the number of users online.
- **Changes per user.** Each user gets a token bucket in process memory: 5 changes a second, bursts of up to 30. Over the limit the API answers `429` with `Retry-After`. It costs no Redis round trip; each API instance limits on its own, which is enough to keep one client from taking a small server's CPU from everyone else.
- **Not cached: sessions and board members.** Both are single indexed lookups. A cache would let a revoked session or a removed member keep working until it expires on every instance, which the real-time delivery deliberately prevents (members are looked up at delivery).

### Client IP addresses and login rate limits

Browsers reach the Go API through the Next.js server, so every request used to come from the Next.js address. The per-IP login limit was therefore shared by all users: a few wrong passwords from anyone locked everybody out.

The Next.js proxy now forwards `X-Forwarded-For`, and the Go API resolves the client address as follows:

- The header is used only when the TCP peer is a trusted proxy (`TRUSTED_PROXIES`, a comma-separated list of IPs and CIDR prefixes). Unset, it trusts loopback only, which fits local development; empty, it trusts no one.
- The header is read from right to left, skipping trusted proxies; the first other address is the client. Addresses further left were written by the client and are ignored.

Next.js fills in `X-Forwarded-For` only when the request does not already carry one, so when Next.js itself faces the internet a client can choose the address it is limited under. In production, put Next.js behind a reverse proxy that appends the client address (for example nginx with `$proxy_add_x_forwarded_for`) and add the proxy addresses to `TRUSTED_PROXIES`. Independently of the address, logins are also limited per account (10 attempts per 15 minutes), so changing addresses does not speed up guessing one account's password.

### Shared boards and roles

Access to a board is decided by a row in `board_members (board_id, user_id, role)`, not by `boards.user_id`. Migration 013 creates the table and adds every existing board's creator as its `owner`; a partial unique index allows only one owner per board. Registration and board creation insert the owner membership in the same transaction as the board.

- **Roles.** `owner` and `editor` may create, edit, move, reorder, and delete any task on the board; `viewer` may only read. The checks run inside the same transactions that lock the board or task, so a role change cannot race a write.
- **Hiding versus refusing.** A non-member gets `404`, as if the board did not exist. A member whose role is too low gets `403`, because they already know the board exists.
- **Adding members.** A registered user is added directly by email; the lookup is case-insensitive. An email without an account gets an invitation when SMTP is configured (see *Board invitations*). The owner role cannot be assigned, changed, or removed, so a board can never be left without an owner.
- **Default boards.** Each user's default board stays personal: when it is shared, other members see it as an ordinary board.
- **Real-time delivery.** Task events carry `board_id`. The WebSocket hub looks up the board's members before taking its lock and delivers the event to all of them. If the lookup fails, the event still reaches the task's owner and the error is logged; clients reconcile through the REST API on their next reconnect. Members are looked up at delivery, not at commit: an event still in the outbox when a member leaves no longer reaches them, so a delivery delay never extends access that was taken away.
- **Concurrent edits.** Moves by different members on one board are serialized by the board row lock; a move built from an outdated view of a column, including a column a teammate only reordered, returns `409 Conflict`. The moved task's own position is last-writer-wins: when two people move the same task, the later move wins. An integration test runs two members' moves at the same time.
- **Conflicting moves retry instead of reloading.** The teammate's change that caused a `409` is usually already on its way over the WebSocket. The board waits 300 ms for it, places the task again next to the card it was dropped on in the updated column, and retries once; it reloads the board only if that fails too, or answers nothing if the drop target was deleted meanwhile.

### Board workflows

Migration 014 replaces the fixed task statuses (`pending`, `processing`, `completed`, `failed`, `rejected`) with per-board workflows.

- **Statuses are data.** `board_statuses` holds each board's columns. `tasks.status_id` references a status through a composite foreign key on `(board_id, status_id)`, so a task can never sit in another board's column. Unique indexes allow one initial status and one final status per board and one status per name (ignoring case).
- **No categories.** Migration 014 also gave each status a category (`todo`, `in_progress`, `done`); migration 015 removed it. A task's state is the column it is in, so the dashboard summarizes priorities instead. The only exception is the final flag (migration 025): one column per board means done.
- **Final status.** Migration 025 adds `board_statuses.is_final`. Analytics and the overdue marks used to treat each board's last column as done, so adding a column after Done or reordering columns silently changed what counted as done. The migration makes every board's current last column final, so nothing changes on upgrade, and new boards get Done as final. A partial unique index allows one final status per board.
- **Template workflow.** An `AFTER INSERT` trigger on `boards` creates the default columns — since migration 016 Pending, Assigned, In Development, Code Review, Testing, Returned and Done — so every code path that creates a board, registration included, gets the same columns. Existing boards were migrated to their old five statuses, with tasks keeping their status by name.
- **The worker no longer changes statuses.** A status now belongs to people working on the board, so background processing only sets `tasks.processed_at`, once.
- **Locking.** Workflow changes lock the board row, as task moves do, so deleting a column cannot race a move into it.
- **Deleting a column.** Its tasks move to the target column in one statement, after the target's own tasks, and each gets a `moved` activity with `reason: status_deleted`. Clients learn about it from a single `board.workflow_changed` event and reload the board, instead of one event per task.
- **Removed legacy.** Board-less tasks, the in-memory storage, the unauthenticated task routes, `PATCH /tasks/{id}/status`, and the `task.status_changed` event were removed. Migration 014 deletes tasks without a board.

### Activity history and retention

Migration 027 creates `board_activity` (`board_id`, `actor_id`, `action`, `details` JSONB, `created_at`) and adds `created_at` indexes to it and to `task_activity`.

- **Recorded with the change.** `recordWorkflowChange` writes the history entry and the `board.workflow_changed` outbox event in the transaction of the workflow change, so a change, its history and its event are committed or rolled back together. An update reads the status before changing it, to record old and new values.
- **History outlives the board.** `board_id` has no foreign key, like `task_activity.task_id`; `actor_id` references `users` with `ON DELETE SET NULL`. Members read a board's history through their membership, like the board itself; administrators also read the history of a deleted board as long as any of it remains. The access check, the count and the page are read in one read-only `REPEATABLE READ` transaction.
- **Retention.** `ACTIVITY_RETENTION_DAYS` (default `0`: keep forever). When positive, `cmd/api` runs a cleanup once at start and then every 24 hours: it deletes rows of `task_activity` and `board_activity` older than the cutoff, oldest first, 1000 per statement, until a statement deletes fewer than 1000, so locks stay short. Each statement locks its rows with `FOR UPDATE SKIP LOCKED`, so several API instances can clean up at the same time without waiting for or deadlocking with each other. Values above 36500 days are rejected, and the cutoff is computed as a calendar date, so it is always in the past. The cleanup stops with the API. The variable is read from the environment or `.env` like the other settings.

### Rich-text descriptions and priorities

Migration 015 adds `tasks.priority` (checked against the five levels, default `medium`) and converts existing plain-text descriptions to HTML: the text is escaped, wrapped in a paragraph, and line breaks become `<br>`.

- **Sanitize on write.** The task service sanitizes every description with an allow-list before it is stored, so the database, events and API responses only ever carry safe HTML. A description without visible text, such as the editor's empty `<p></p>`, is stored as `""`.
- **No raw HTML in the frontend.** Cards and the dashboard show a plain-text preview, rendered as text. The full description is shown only in the TipTap editor, which parses it into its own document model.
- **Partial priority updates.** An edit without `priority` keeps the current one, so older clients cannot reset it by accident.

### Moving existing boards to the development workflow

Migration 017 gives every board the seven template columns and maps the old ones by name: Pending and To Do → **Pending**, In Progress → **In Development**, Completed → **Done**, Failed and Rejected → **Returned**, and any other column → **Pending**. Moved tasks go after the target column's tasks in their old order and get a `moved` activity with `reason: workflow_migrated`; the old columns are deleted. The migration cannot be reversed: its down file does nothing.

### Board renaming and deletion

- **Permissions.** Only the owner or an administrator renames or deletes a board, the same rule as for the workflow.
- **Deletion.** The board row is locked first, which waits for task writes on the board (their foreign keys share-lock the board row) and blocks new ones; the database then cascades to tasks, comments, statuses and memberships. Task activity and the board's workflow history are kept.
- **Events.** A rename emits `board.updated` (`board_id`, `name`) to the board's members. A deletion emits `board.deleted` with `member_ids`: the memberships are deleted with the board, so the hub cannot look the members up and delivers it to the listed users.

### Task assignment

Migration 018 adds `tasks.assignee_id` with a composite foreign key on `(board_id, assignee_id)` to `board_members (board_id, user_id)` and `ON DELETE SET NULL (assignee_id)` (PostgreSQL 15+), so the database itself guarantees that an assignee is a member of the task's board.

- **Who can be assigned.** Owners and editors; viewers cannot work on tasks. The service checks the role and returns `400` otherwise.
- **Membership changes.** Removing a member, or making them a viewer, unassigns their tasks in the same transaction, with a `task.updated` event and an activity entry for each task (`reason: member_removed` or `member_became_viewer`). The foreign key is the safety net.
- **Locking.** Assigning share-locks the assignee's membership row until the transaction ends, so a concurrent removal or downgrade waits and then unassigns the task. Membership changes lock the member's tasks before the membership row — the order task updates use — and repeat the unassignment after taking it, to catch tasks assigned in between.

### Labels

Migration 021 replaces the free-form `tasks.tags` array with board labels: `board_labels` (name unique per board regardless of case, `#rrggbb` color) and `task_labels`. `task_labels` carries `board_id` in both of its foreign keys, so the database itself keeps a task's labels on the task's board. The migration turned each board's tags into labels: tags differing only in case or surrounding spaces became one label, spelled the way most of its tasks spelled it.

- **Permissions.** Members and admins read labels. Owners, editors and admins create, rename, recolor and delete them, and set them on tasks; viewers only read.
- **Limits.** 50 labels per board, 10 per task, names of 1 to 50 characters.
- **Consistency.** Setting labels share-locks them, so a concurrent label deletion waits; deleting a label removes it from its tasks. Label changes lock the board row with `FOR NO KEY UPDATE`, which serializes them without blocking task writes.
- **Events.** Task events and activity carry the labels. Every label change emits `board.labels_changed` to the board's members, whose pages reload the board and its label list.

### Due dates

Migration 019 adds `tasks.due_date DATE` with a partial index on `(board_id, due_date)`. A due date is a calendar day, not an instant: the browser compares it with today's date in its own time zone. Tasks in the board's final column are done and never shown as overdue.

### Comments

Migration 020 creates `task_comments`, deleted with their task; a deleted author's comments stay, without an author.

- **Permissions.** Board members and admins read comments. Owners, editors and admins add them; viewers only read. Only the author edits a comment. The author, the board owner or an admin deletes it.
- **Events.** Every change emits one `task.comments_changed` event with `change` (`added`, `updated`, `deleted`), `comment_id` and the new `comment_count`, delivered to the board's members. Comments are not written to the task activity log.
- **Live updates.** Clients apply `comment_count` to the task and tell an open popup to reload its comments. Comment events are ordered among themselves, apart from the task's other events, because `task.updated` does not carry the count.

### Projects

Migration 022 creates `projects` (name unique per owner regardless of case, description up to 1000 characters) and adds `boards.project_id`. The foreign key `(project_id, user_id)` references `projects (id, owner_id)`, so the database itself only lets a board join a project of the board's owner; `ON DELETE SET NULL (project_id)` keeps the boards when their project is deleted.

- **Permissions.** Any user creates projects. The owner or an admin edits and deletes a project and moves the owner's boards in and out of it; a board belongs to at most one project.
- **Visibility.** A project is visible to its owner, admins and members of any of its boards. Each viewer sees, counts and analyses only the boards they can open; anyone else gets `404`.
- **Analytics.** Computed in one read-only `REPEATABLE READ` transaction, so all figures come from the same snapshot. A task is done in its board's final column. Overdue and due-soon tasks are open tasks, compared with the database's `CURRENT_DATE`; weeks start on Monday.

### Task archive

Migration 028 adds `tasks.archived_at` and `tasks.archived_by` (`ON DELETE SET NULL`, so a deleted user's archive entries stay without the user), a partial index on `(board_id, archived_at DESC, id DESC)` for archived tasks only, and `archived` and `restored` to the task activity actions. A task is archived while `archived_at` is set; there is no separate table, so comments, labels, activity and the board's foreign keys stay as they are.

- **Archiving keeps the status.** An archived task keeps its `status_id` (its column), but it is not shown in the column: one transaction locks the board row, the task row and the column (the order a move uses), sets `archived_at` and `archived_by`, renumbers the rest of the column, and writes the `task.archived` outbox event and the `archived` activity entry (`status`, `status_id`, `position`). Its old `position` is not used while it is archived.
- **Restoring appends.** A restore takes the same locks, clears both columns, renumbers the column's active tasks from 0 (deleting a task leaves a gap) and puts the task after them, with `task.restored` and a `restored` activity entry. A move built from a column view that still contains the archived task, or lacks the restored one, gets `409 Conflict`.
- **Active tasks only.** Every column query (moves, reorders, positions of new tasks), every task count and the project analytics read only tasks with `archived_at IS NULL`. Reading an archived task, its activity and its comments still works.
- **Read-only until restored.** Editing, moving and comment changes return `409` with `task is archived; restore it first`. The board access checks run first, so a non-member still gets `404` and a viewer `403`. Deleting an archived task is allowed. Removing a member or making them a viewer still unassigns their archived tasks, as it does active ones.
- **Deleting a column.** Only active tasks need a target: a column holding only archived tasks is deleted without one. Its archived tasks move to the board's initial column in the same transaction, each with a `moved` activity (`reason: status_deleted`), and `moved_tasks` in the workflow history counts active tasks only.
- **Events.** `task.archived` (`id`, `user_id`, `board_id`, `status_id`, `archived_at`, `archived_by`) and `task.restored` (`id`, `user_id`, `board_id`, `status_id`, `position`) reach the board's members and administrators. They are not sent to the worker stream: there is nothing to process.
- **Archive list.** `GET /boards/{id}/archived-tasks` reads the access check, the count and the page in one read-only `REPEATABLE READ` transaction. The search is a case-insensitive `ILIKE` on the name with `%`, `_` and `\` escaped, so they match themselves; there is no trigram index, the partial index narrows the scan to the board's archived tasks.
- **Rollback.** Rolling back migration 028 deletes the `archived` and `restored` activity entries and returns archived tasks to the end of their columns.

## Progress Tracking

Roadmap items use the following statuses:

- `DONE` — implemented and validated.
- `IN PROGRESS` — currently being developed or partially implemented.
- `PLANNED` — not yet implemented.

A planned feature must not be described as implemented. A partially implemented feature must not be marked as complete.

After each development milestone:

1. Update the relevant roadmap status.
2. Record important architectural decisions.
3. Add or update tests.
4. Run the appropriate validation commands.
5. Update this README to reflect the actual repository state.

## Learning Philosophy

Every topic is studied through practical implementation.

The repository contains exercises, experiments, project milestones, architectural decisions, and technical documentation.

The goal is not just to learn tools, but to understand how and why production-grade systems are designed, implemented, tested, and operated.

The practical project serves as an evolving environment for applying engineering concepts, validating architectural decisions, and developing production-oriented backend skills.
