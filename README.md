# Go Backend Engineering

A hands-on learning journey from Go fundamentals to senior-level backend engineering.

This repository documents the practical development of engineering skills through building real-world backend systems, distributed applications, and cloud infrastructure.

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

- Go
- PostgreSQL
- Redis
- RabbitMQ
- Docker
- Kubernetes
- Prometheus
- Grafana
- OpenTelemetry
- GitHub Actions

Technologies are introduced progressively as part of the learning roadmap. Not all technologies are currently implemented.

## Project Roadmap

1. Go Fundamentals
2. Advanced Go and Concurrency
3. Backend Engineering and REST APIs
4. Databases and Data Modeling
5. Testing and Software Architecture
6. Distributed Systems and Message Queues
7. Linux and Networking
8. Docker and Containerization
9. Kubernetes and Cloud Infrastructure
10. Observability and Production Reliability
11. Performance Optimization
12. Senior-Level System Design

## Practical Project

The final goal is to build a distributed task processing platform using Go.

The platform will evolve incrementally from a basic application into a production-oriented backend system with APIs, databases, message queues, independent workers, monitoring, and scalable infrastructure.

### Current Implementation

The project already includes a working backend foundation:

- Go HTTP API.
- PostgreSQL persistence and database migrations.
- Redis Streams and consumer groups.
- Transactional Outbox Pattern.
- Configurable concurrent worker pool.
- Retry handling and Dead Letter Queue.
- Idempotent event processing.
- Processing leases and lease renewal.
- Atomic task completion.
- Pending message recovery.
- Graceful shutdown.
- Email/password registration and login.
- Argon2id password hashing.
- Server-side sessions with hashed tokens.
- HttpOnly cookie authentication and logout.
- Authentication middleware for protected routes.
- Unit, integration, and end-to-end tests.
- Race detector and static analysis.

### Future Extensions

The practical project may be extended beyond its original task processing scope with additional product functionality.

Planned extensions include:

- Multi-tenant SaaS architecture with independent organizations.
- Authorization and permission management.
- Organization membership, roles, and invitations.
- Project and issue management.
- Task assignment, priorities, statuses, and comments.
- Activity history and project analytics.
- Background job monitoring dashboard.
- Real-time task status updates via WebSockets, with client reconnection and REST state reconciliation.
- Next.js frontend application.
- Google OAuth integration.
- Production deployment and infrastructure.

These extensions complement the core Go backend engineering project. They do not replace its original learning objectives or the twelve-stage engineering roadmap.

## Learning Philosophy

Every topic is studied through practical implementation.

The repository contains exercises, experiments, project milestones, architectural decisions, and technical documentation.

The goal is not just to learn tools, but to understand how and why production-grade systems are designed and operated.

The practical project serves as an evolving environment for applying engineering concepts, validating architectural decisions, and developing production-oriented backend skills.
