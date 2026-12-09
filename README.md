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

### Planned technologies

- RabbitMQ
- Kubernetes
- OpenTelemetry
- GitHub Actions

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
| 10 | Observability and Production Reliability | PLANNED |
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
- Server-side task pagination with `limit`, `offset`, and `total` response metadata.
- PostgreSQL persistence and database migrations.
- Task ownership and access checks.
- Authentication and protected API routes.

### Boards

- Board data model and PostgreSQL persistence.
- Board creation and listing through the REST API.
- Default board creation for users.
- Task-to-board association through `board_id`.
- Listing tasks belonging to a selected board.
- Paginated board task retrieval.
- Board access checks: users can access their own boards, while administrators can list and access all boards.

### Distributed Processing

- Redis Streams and consumer groups.
- Transactional Outbox Pattern.
- Configurable concurrent worker pool.
- Retry handling.
- Dead Letter Queue.
- Idempotent event processing.
- Processing leases and lease renewal.
- Atomic task completion.
- Pending message recovery.
- Graceful worker and application shutdown.

### Authentication and Security

- Email/password registration and login.
- Argon2id password hashing.
- Server-side sessions.
- Hashed session tokens.
- HttpOnly cookie authentication.
- Logout.
- Authentication middleware.
- Protected routes and task ownership checks.

### Real-time Communication

- WebSocket connections.
- Authenticated WebSocket clients.
- Origin validation.
- Real-time task status notifications.
- Owner-based event delivery.
- Slow-client handling.

### Frontend

- Next.js application.
- Authentication pages.
- Dashboard.
- Task listing and creation.
- Board selection in the dashboard.
- Board creation from the dashboard.
- Task creation in the currently selected board.
- Next.js API proxy routes for boards and board tasks.
- Live connection status.
- Real-time task updates.
- Responsive dashboard interface.

### Testing and Quality

- Unit tests.
- Integration tests.
- End-to-end task processing tests.
- PostgreSQL and Redis integration testing.
- Go race detector.
- `go vet` static analysis.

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
- [ ] Implement frontend pagination controls and page navigation.
- [ ] Preserve correct task counts and pagination after modifications.
- [ ] Add integration and frontend tests.

### Phase 2 — Board Architecture

Status: IN PROGRESS

Introduce the board concept as the foundation for dynamic task workflows.

- [x] Design and implement the Board data model.
- [x] Associate tasks with boards.
- [x] Implement board creation and retrieval APIs.
- [x] Implement initial board ownership and access checks for users and administrators.
- [x] Support multiple boards and default boards for users.
- [ ] Add a dedicated frontend page listing boards and task counts.
- [ ] Implement shared board membership and participant access.
- [ ] Ensure the model can be extended to projects and organizations.

### Phase 3 — Dynamic Workflow Management

Status: PLANNED

Workflow statuses must be stored as database records rather than hardcoded Go enums.

Administrators will be able to manage the columns displayed on a board.

- [ ] Create workflow statuses dynamically.
- [ ] Rename and edit statuses.
- [ ] Delete statuses safely.
- [ ] Configure status colors.
- [ ] Configure the initial status for new tasks.
- [ ] Reorder workflow columns.
- [ ] Define behavior when deleting a status that contains tasks.
- [ ] Validate task status transitions on the backend.
- [ ] Restrict workflow management to authorized administrators.

Example workflow:

`Backlog → To Do → In Progress → Review → Testing → Done`

The workflow must remain configurable. Adding a new status must not require changing application source code.

### Phase 4 — Kanban Board and Drag & Drop

Status: PLANNED

- [ ] Implement a dynamic Kanban board interface.
- [ ] Render columns from backend workflow configuration.
- [ ] Display tasks inside their current status columns.
- [ ] Move tasks between columns using drag and drop.
- [ ] Reorder tasks within a column.
- [ ] Reorder columns using drag and drop.
- [ ] Persist task positions.
- [ ] Validate moves and permissions on the backend.
- [ ] Handle concurrent task movement safely.
- [ ] Support loading tasks by column with pagination.

### Phase 5 — Real-time Collaboration

Status: IN PROGRESS

Extend the existing WebSocket implementation to synchronize all relevant board and task operations.

Planned event types include:

| Event | Purpose |
|---|---|
| `task.created` | A task was created |
| `task.updated` | A task was edited |
| `task.deleted` | A task was deleted |
| `task.moved` | A task changed status or position |
| `workflow.status.created` | A workflow status was created |
| `workflow.status.updated` | A workflow status was modified |
| `workflow.status.deleted` | A workflow status was deleted |
| `workflow.reordered` | Workflow column order changed |

Requirements:

- [ ] Broadcast task creation, editing, deletion, and movement.
- [ ] Broadcast workflow changes.
- [ ] Synchronize connected clients without manual page refresh.
- [ ] Validate event access and user permissions.
- [ ] Handle duplicate and out-of-order events.
- [x] Implement client reconnection with exponential backoff and jitter.
- [x] Reconcile frontend state with the REST API after reconnection.
- [ ] Test multiple users modifying the same board.
- [ ] Preserve consistency between PostgreSQL state and published events.

Architectural requirement: PostgreSQL remains the source of truth. Persistent state changes and their corresponding Outbox events must be committed atomically. WebSockets deliver notifications and updates; they do not replace REST APIs or become the primary data store.

### Phase 6 — Activity History

Status: PLANNED

- [ ] Record task creation and deletion.
- [ ] Record task field changes.
- [ ] Record status and position changes.
- [ ] Record workflow configuration changes.
- [ ] Associate each activity with the responsible user.
- [ ] Store timestamps and relevant change details.
- [ ] Provide an activity history interface.
- [ ] Define access and retention rules.

### Phase 7 — Extended Project Management

Status: PLANNED

- [ ] Task assignment.
- [ ] Task priorities.
- [ ] Comments.
- [ ] Due dates.
- [ ] Labels and tags.
- [ ] Project management.
- [ ] Project-level task organization.
- [ ] Project analytics.
- [ ] Background job monitoring dashboard.

### Phase 8 — Testing and Product Hardening

Status: PLANNED

- [ ] Expand unit test coverage.
- [ ] Add integration tests for task CRUD.
- [ ] Test pagination and filtering.
- [ ] Test dynamic workflow operations.
- [ ] Test concurrent task movement.
- [ ] Test WebSocket event delivery.
- [ ] Test multi-user synchronization.
- [ ] Test authorization boundaries.
- [ ] Add end-to-end tests for complete user workflows.
- [ ] Run race detection and static analysis.
- [ ] Validate database consistency under failure scenarios.

## Future Engineering Roadmap

After the main product functionality is implemented and validated, development will focus on production engineering.

### Security and Multi-tenancy

- Multi-tenant SaaS architecture.
- Independent organizations.
- Organization membership.
- Role and permission management.
- Invitations.
- Project-level access control.
- Google OAuth integration.

### Infrastructure and Deployment

- Production deployment.
- Docker-based application containerization.
- Kubernetes.
- Cloud infrastructure.
- CI/CD with GitHub Actions.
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
- Load testing.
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
7. **Workflow configuration is data-driven.** Administrators must be able to create and manage statuses without code changes.
8. **Concurrency must be tested.** Shared state and concurrent operations must be validated with appropriate tests and the race detector.
9. **Changes must be incremental.** Existing functionality and architectural guarantees must be preserved when adding new capabilities.
10. **Implementation must be verifiable.** Features are marked as complete only after appropriate tests and validation.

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
