package httpapi

import (
	"context"
	"log"
	"net/http"
	"time"

	"github.com/Arman9128/go-backend-engineering/internal/identity"
	"github.com/Arman9128/go-backend-engineering/internal/monitoring"
)

// JobMonitor reports the state of the background job pipeline;
// *monitoring.Monitor implements it.
type JobMonitor interface {
	Snapshot(ctx context.Context) (monitoring.Snapshot, error)
}

// SetJobMonitor enables GET /admin/jobs.
func (h *Handler) SetJobMonitor(monitor JobMonitor) {
	h.jobMonitor = monitor
}

func (h *Handler) registerJobRoutes(mux *http.ServeMux, identityHandler *IdentityHandler) {
	mux.Handle("GET /admin/jobs", identityHandler.RequireAuthentication(http.HandlerFunc(h.jobSnapshot)))
}

// Durations are milliseconds; null when there was nothing to measure.

type jobSnapshotResponse struct {
	GeneratedAt time.Time               `json:"generated_at"`
	Outbox      outboxStatsResponse     `json:"outbox"`
	Processing  processingStatsResponse `json:"processing"`
	Hourly      []hourCountResponse     `json:"hourly"`
	ByType      []typeCountResponse     `json:"by_type"`
	Failures    []outboxFailureResponse `json:"failures"`
	Stream      streamStatsResponse     `json:"stream"`
	DeadLetters deadLettersResponse     `json:"dead_letters"`
	Workers     workersResponse         `json:"workers"`
}

type outboxStatsResponse struct {
	Pending           int        `json:"pending"`
	Retrying          int        `json:"retrying"`
	Failed            int        `json:"failed"`
	OldestPendingAt   *time.Time `json:"oldest_pending_at"`
	PublishedLastHour int        `json:"published_last_hour"`
	PublishLatencyP50 *int64     `json:"publish_latency_p50_ms"`
	PublishLatencyP95 *int64     `json:"publish_latency_p95_ms"`
}

type processingStatsResponse struct {
	InProgress        int    `json:"in_progress"`
	Stale             int    `json:"stale"`
	ProcessedLastHour int    `json:"processed_last_hour"`
	EndToEndP50       *int64 `json:"end_to_end_p50_ms"`
	EndToEndP95       *int64 `json:"end_to_end_p95_ms"`
}

type hourCountResponse struct {
	Hour      time.Time `json:"hour"`
	Created   int       `json:"created"`
	Published int       `json:"published"`
}

type typeCountResponse struct {
	EventType string `json:"event_type"`
	Count     int    `json:"count"`
}

type outboxFailureResponse struct {
	ID            int64      `json:"id"`
	AggregateType string     `json:"aggregate_type"`
	AggregateID   int64      `json:"aggregate_id"`
	EventType     string     `json:"event_type"`
	Attempts      int        `json:"attempts"`
	LastError     string     `json:"last_error"`
	CreatedAt     time.Time  `json:"created_at"`
	NextAttemptAt *time.Time `json:"next_attempt_at"`
	FailedAt      *time.Time `json:"failed_at"`
}

type streamStatsResponse struct {
	Name        string `json:"name"`
	Group       string `json:"group"`
	Length      int64  `json:"length"`
	GroupExists bool   `json:"group_exists"`
	Pending     int64  `json:"pending"`
	// Lag is null when Redis cannot tell how many messages are undelivered.
	Lag                 *int64             `json:"lag"`
	LastDeliveredID     string             `json:"last_delivered_id"`
	OldestPendingIdleMS int64              `json:"oldest_pending_idle_ms"`
	Consumers           []consumerResponse `json:"consumers"`
	Error               string             `json:"error,omitempty"`
}

type consumerResponse struct {
	Name       string `json:"name"`
	Pending    int64  `json:"pending"`
	IdleMS     int64  `json:"idle_ms"`
	InactiveMS int64  `json:"inactive_ms"`
}

type deadLettersResponse struct {
	Stream string               `json:"stream"`
	Count  int64                `json:"count"`
	Recent []deadLetterResponse `json:"recent"`
}

type deadLetterResponse struct {
	ID                string     `json:"id"`
	OriginalMessageID string     `json:"original_message_id"`
	EventID           int64      `json:"event_id"`
	EventType         string     `json:"event_type"`
	Attempts          int64      `json:"attempts"`
	Reason            string     `json:"reason"`
	FailedAt          *time.Time `json:"failed_at"`
}

type workersResponse struct {
	Configured int `json:"configured"`
}

func milliseconds(duration *time.Duration) *int64 {
	if duration == nil {
		return nil
	}
	value := duration.Milliseconds()
	return &value
}

func newJobSnapshotResponse(snapshot monitoring.Snapshot) jobSnapshotResponse {
	response := jobSnapshotResponse{
		GeneratedAt: snapshot.GeneratedAt,
		Outbox: outboxStatsResponse{
			Pending:           snapshot.Outbox.Pending,
			Retrying:          snapshot.Outbox.Retrying,
			Failed:            snapshot.Outbox.Failed,
			OldestPendingAt:   snapshot.Outbox.OldestPendingAt,
			PublishedLastHour: snapshot.Outbox.PublishedLastHour,
			PublishLatencyP50: milliseconds(snapshot.Outbox.PublishLatencyP50),
			PublishLatencyP95: milliseconds(snapshot.Outbox.PublishLatencyP95),
		},
		Processing: processingStatsResponse{
			InProgress:        snapshot.Processing.InProgress,
			Stale:             snapshot.Processing.Stale,
			ProcessedLastHour: snapshot.Processing.ProcessedLastHour,
			EndToEndP50:       milliseconds(snapshot.Processing.EndToEndP50),
			EndToEndP95:       milliseconds(snapshot.Processing.EndToEndP95),
		},
		Hourly:   make([]hourCountResponse, 0, len(snapshot.Hourly)),
		ByType:   make([]typeCountResponse, 0, len(snapshot.ByType)),
		Failures: make([]outboxFailureResponse, 0, len(snapshot.Failures)),
		Stream: streamStatsResponse{
			Name:                snapshot.Stream.Stream,
			Group:               snapshot.Stream.Group,
			Length:              snapshot.Stream.Length,
			GroupExists:         snapshot.Stream.GroupExists,
			Pending:             snapshot.Stream.Pending,
			LastDeliveredID:     snapshot.Stream.LastDeliveredID,
			OldestPendingIdleMS: snapshot.Stream.OldestPendingIdle.Milliseconds(),
			Consumers:           make([]consumerResponse, 0, len(snapshot.Stream.Consumers)),
			Error:               snapshot.Stream.Error,
		},
		DeadLetters: deadLettersResponse{
			Stream: snapshot.DeadLetterStream,
			Count:  snapshot.DeadLetterCount,
			Recent: make([]deadLetterResponse, 0, len(snapshot.DeadLetters)),
		},
		Workers: workersResponse{Configured: snapshot.WorkerCount},
	}
	if snapshot.Stream.GroupExists && snapshot.Stream.Lag >= 0 {
		lag := snapshot.Stream.Lag
		response.Stream.Lag = &lag
	}
	for _, hour := range snapshot.Hourly {
		response.Hourly = append(response.Hourly, hourCountResponse(hour))
	}
	for _, item := range snapshot.ByType {
		response.ByType = append(response.ByType, typeCountResponse(item))
	}
	for _, failure := range snapshot.Failures {
		response.Failures = append(response.Failures, outboxFailureResponse(failure))
	}
	for _, consumer := range snapshot.Stream.Consumers {
		response.Stream.Consumers = append(response.Stream.Consumers, consumerResponse{
			Name:       consumer.Name,
			Pending:    consumer.Pending,
			IdleMS:     consumer.Idle.Milliseconds(),
			InactiveMS: consumer.Inactive.Milliseconds(),
		})
	}
	for _, letter := range snapshot.DeadLetters {
		item := deadLetterResponse{
			ID:                letter.ID,
			OriginalMessageID: letter.OriginalMessageID,
			EventID:           letter.EventID,
			EventType:         letter.EventType,
			Attempts:          letter.Attempts,
			Reason:            letter.Reason,
		}
		if !letter.FailedAt.IsZero() {
			failedAt := letter.FailedAt
			item.FailedAt = &failedAt
		}
		response.DeadLetters.Recent = append(response.DeadLetters.Recent, item)
	}
	return response
}

// jobSnapshot serves the pipeline's state to administrators only: it
// covers every user's events.
func (h *Handler) jobSnapshot(w http.ResponseWriter, r *http.Request) {
	user, ok := authenticatedTaskUser(w, r)
	if !ok {
		return
	}
	if user.Role != identity.RoleAdmin {
		writeJSON(w, http.StatusForbidden, errorResponse{Error: "administrator access required"})
		return
	}

	snapshot, err := h.jobMonitor.Snapshot(r.Context())
	if err != nil {
		log.Printf("job monitoring snapshot failed: %v", err)
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "failed to read job status"})
		return
	}
	writeJSON(w, http.StatusOK, newJobSnapshotResponse(snapshot))
}
