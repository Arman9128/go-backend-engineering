package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Arman9128/go-backend-engineering/internal/config"
	"github.com/Arman9128/go-backend-engineering/internal/database"
	"github.com/Arman9128/go-backend-engineering/internal/httpapi"
	"github.com/Arman9128/go-backend-engineering/internal/idempotency"
	"github.com/Arman9128/go-backend-engineering/internal/identity"
	identitypostgres "github.com/Arman9128/go-backend-engineering/internal/identity/postgres"
	"github.com/Arman9128/go-backend-engineering/internal/mail"
	"github.com/Arman9128/go-backend-engineering/internal/monitoring"
	"github.com/Arman9128/go-backend-engineering/internal/outbox"
	"github.com/Arman9128/go-backend-engineering/internal/queue"
	"github.com/Arman9128/go-backend-engineering/internal/storage"
	"github.com/Arman9128/go-backend-engineering/internal/task"
	"github.com/Arman9128/go-backend-engineering/internal/worker"

	"github.com/redis/go-redis/v9"
)

// The stream the outbox publisher writes task events to, and the consumer
// group of the workers that read it. The workers move messages they give
// up on to the stream's ":dead" companion.
const (
	taskEventStream = "tasks:events"
	taskWorkerGroup = "task-workers"
)

// runOptions holds what run takes from its caller rather than from the
// configuration. The end-to-end test uses it to run the whole application
// beside a development API on the same Redis server.
type runOptions struct {
	// listener accepts the HTTP connections; nil listens on cfg.HTTPAddr.
	listener            net.Listener
	eventStream         string
	workerGroup         string
	notificationChannel string
	// rateLimitStore counts authentication attempts; nil uses Redis.
	rateLimitStore httpapi.RateLimitStore
}

func defaultRunOptions() runOptions {
	return runOptions{
		eventStream:         taskEventStream,
		workerGroup:         taskWorkerGroup,
		notificationChannel: outbox.NotificationChannel,
	}
}

func main() {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "Application error: load config:", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err = run(ctx, cfg, defaultRunOptions())
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "Application error:", err)
		os.Exit(1)
	}
}

// run starts the API, the outbox publisher, the workers and the background
// jobs, and shuts them down when ctx is done.
func run(ctx context.Context, cfg *config.Config, opts runOptions) error {
	db, err := database.NewPostgresDB(cfg)
	if err != nil {
		return fmt.Errorf("connect to database: %w", err)
	}
	defer db.Close()

	redisClient, err := queue.NewRedisClient(cfg.RedisAddr)
	if err != nil {
		return fmt.Errorf("connect to Redis: %w", err)
	}

	defer func() {
		if err := redisClient.Close(); err != nil {
			log.Printf("close Redis client: %v", err)
		}
	}()

	log.Println("Redis connection established")

	statusPubSub, err := redisClient.SubscribeNotifications(context.Background(), opts.notificationChannel)
	if err != nil {
		return fmt.Errorf("subscribe to task status notifications: %w", err)
	}
	defer func() {
		if err := statusPubSub.Close(); err != nil {
			log.Printf("close status notification subscription: %v", err)
		}
	}()

	taskStorage := storage.NewPostgresStorage(db)
	taskService := task.NewService("Task Platform API", taskStorage)
	if cfg.SMTP != nil {
		taskService.SetInvitationSender(mail.NewInvitationSender(mail.NewSMTPSender(*cfg.SMTP)), cfg.AppOrigin)
		log.Printf("Board invitations by email enabled: smtp=%s:%d", cfg.SMTP.Host, cfg.SMTP.Port)
	} else {
		log.Println("Board invitations by email disabled: SMTP_HOST is not set")
	}
	handler := httpapi.NewHandler(taskService, db)
	statusHub := httpapi.NewWebSocketHub()
	statusHub.SetMembershipResolver(taskStorage.BoardMemberIDs)
	handler.SetWebSocketHub(statusHub)
	handler.SetJobMonitor(monitoring.NewMonitor(db, redisClient, monitoring.Config{
		Stream:           opts.eventStream,
		Group:            opts.workerGroup,
		DeadLetterStream: opts.eventStream + ":dead",
		WorkerCount:      cfg.WorkerCount,
	}))

	identityRepository := identitypostgres.NewRepository(db)
	identityService := identity.NewService(identityRepository)
	identityHandler := httpapi.NewIdentityHandler(identityService, cfg.CookieSecure)
	if opts.rateLimitStore != nil {
		identityHandler.SetRateLimitStore(opts.rateLimitStore)
	} else {
		identityHandler.SetRateLimitStore(redisClient)
	}

	trustedProxies, err := httpapi.ParseTrustedProxies(cfg.TrustedProxies)
	if err != nil {
		return fmt.Errorf("parse TRUSTED_PROXIES: %w", err)
	}
	identityHandler.SetTrustedProxies(trustedProxies)
	identityHandler.SetAllowedOrigin(cfg.AppOrigin)

	mux := http.NewServeMux()
	mux.Handle("/auth/", identityHandler.Routes())
	mux.Handle("/", handler.ProtectedRoutes(identityHandler))

	server := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	listener := opts.listener
	if listener == nil {
		if listener, err = net.Listen("tcp", cfg.HTTPAddr); err != nil {
			return fmt.Errorf("listen on %s: %w", cfg.HTTPAddr, err)
		}
	}

	publisherCtx, cancelPublisher := context.WithCancel(context.Background())
	defer cancelPublisher()

	workerCtx, cancelWorker := context.WithCancel(context.Background())
	defer cancelWorker()

	cleanupCtx, cancelCleanup := context.WithCancel(context.Background())
	defer cancelCleanup()

	publisher := outbox.NewPublisher(db, redisClient, opts.eventStream)
	if err := publisher.SetNotificationChannel(opts.notificationChannel); err != nil {
		return fmt.Errorf("configure outbox publisher: %w", err)
	}
	taskProcessor := worker.NewTaskProcessor(taskService)
	taskPool := worker.NewPool(
		redisClient,
		taskProcessor,
		opts.eventStream,
		opts.workerGroup,
		"worker",
		cfg.WorkerCount,
	)

	idempotencyStore := idempotency.NewPostgresStore(db, 2*time.Minute)
	taskPool.SetIdempotencyStore(idempotencyStore)

	publisherDone := make(chan struct{})
	cleanupDone := make(chan struct{})
	statusDone := make(chan struct{})
	workerDone := make(chan error, 1)
	serverErrors := make(chan error, 1)

	statusCtx, cancelStatus := context.WithCancel(context.Background())
	defer cancelStatus()

	go func() {
		defer close(statusDone)
		runStatusNotifications(statusCtx, statusPubSub, statusHub)
	}()

	outboxWake := make(chan struct{}, 1)
	listenerDone := make(chan struct{})
	go func() {
		defer close(listenerDone)
		outbox.Listen(publisherCtx, db, outboxWake)
	}()

	go func() {
		defer close(publisherDone)
		runOutboxPublisher(publisherCtx, publisher, outboxWake, time.Second)
	}()

	go func() {
		defer close(cleanupDone)
		runSessionCleanup(cleanupCtx, identityRepository, time.Hour)
	}()

	activityCleanupDone := make(chan struct{})
	if cfg.ActivityRetentionDays > 0 {
		go func() {
			defer close(activityCleanupDone)
			runActivityCleanup(cleanupCtx, taskStorage, cfg.ActivityRetentionDays, activityCleanupInterval)
		}()
	} else {
		close(activityCleanupDone)
		log.Println("Activity retention: history is kept forever (ACTIVITY_RETENTION_DAYS=0)")
	}

	go func() {
		log.Printf("Task worker pool starting: workers=%d", cfg.WorkerCount)
		workerDone <- taskPool.Run(workerCtx)
	}()

	go func() {
		log.Printf("HTTP server listening on %s", listener.Addr())
		serverErrors <- server.Serve(listener)
	}()

	var (
		runErr         error
		workerFinished bool
		serverFinished bool
	)

	select {
	case serverErr := <-serverErrors:
		serverFinished = true
		if serverErr != nil && !errors.Is(serverErr, http.ErrServerClosed) {
			runErr = fmt.Errorf("HTTP server: %w", serverErr)
			log.Printf("HTTP server stopped unexpectedly: %v", serverErr)
		}

	case workerErr := <-workerDone:
		workerFinished = true
		if workerErr == nil {
			workerErr = errors.New("worker pool stopped unexpectedly")
		}
		runErr = fmt.Errorf("worker pool stopped unexpectedly: %w", workerErr)
		log.Printf("%v", runErr)

	case <-ctx.Done():
		log.Println("Shutdown signal received")
	}

	shutdownCtx, cancelShutdown := context.WithTimeout(
		context.Background(),
		10*time.Second,
	)

	if err := server.Shutdown(shutdownCtx); err != nil {
		runErr = errors.Join(
			runErr,
			fmt.Errorf("shutdown HTTP server: %w", err),
		)
		_ = server.Close()
	}

	cancelShutdown()

	if !serverFinished {
		serverErr := <-serverErrors
		serverFinished = true

		if serverErr != nil && !errors.Is(serverErr, http.ErrServerClosed) {
			runErr = errors.Join(
				runErr,
				fmt.Errorf("HTTP server: %w", serverErr),
			)
		}
	}

	cancelPublisher()
	<-publisherDone
	<-listenerDone

	cancelCleanup()
	<-cleanupDone
	<-activityCleanupDone

	cancelWorker()
	if !workerFinished {
		workerErr := <-workerDone
		workerFinished = true

		if workerErr != nil && !errors.Is(workerErr, context.Canceled) {
			runErr = errors.Join(
				runErr,
				fmt.Errorf("worker pool: %w", workerErr),
			)
		}
	}

	cancelStatus()
	<-statusDone

	log.Println("Application shutdown complete")

	return runErr
}

type statusNotificationEnvelope struct {
	EventID   int64           `json:"event_id"`
	EventType string          `json:"event_type"`
	Payload   json.RawMessage `json:"payload"`
}

type statusNotificationSource interface {
	Channel(...redis.ChannelOption) <-chan *redis.Message
}

func runStatusNotifications(
	ctx context.Context,
	pubsub statusNotificationSource,
	hub *httpapi.WebSocketHub,
) {
	log.Println("Task status notification subscriber started")
	defer log.Println("Task status notification subscriber stopped")

	messages := pubsub.Channel()

	for {
		select {
		case <-ctx.Done():
			return
		case message, open := <-messages:
			if !open {
				log.Println("Task status notification channel closed")
				return
			}

			var event statusNotificationEnvelope
			if err := json.Unmarshal([]byte(message.Payload), &event); err != nil {
				log.Printf("decode task status notification: %v", err)
				continue
			}

			if err := hub.Broadcast(event.EventID, event.EventType, event.Payload); err != nil {
				log.Printf("broadcast task status notification: %v", err)
			}
		}
	}
}

// runOutboxPublisher drains pending outbox events in batches whenever the
// listener signals wake, and on every tick as a fallback for lost wakeups
// and for retries that come due.
func runOutboxPublisher(
	ctx context.Context,
	publisher *outbox.Publisher,
	wake <-chan struct{},
	interval time.Duration,
) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	log.Println("Outbox publisher started")

	for {
		for {
			processed, err := publisher.PublishBatch(ctx, outbox.DefaultBatchSize)
			if err != nil && ctx.Err() == nil {
				log.Printf("Outbox publisher error: %v", err)
			}
			// A batch takes one event per task, so a short batch can leave
			// a task's next event due: drain until a batch is empty. Failed
			// events were rescheduled and are not picked again; an error
			// that processed nothing waits for the next wakeup or tick.
			if processed == 0 || ctx.Err() != nil {
				break
			}
		}

		select {
		case <-ctx.Done():
			log.Println("Outbox publisher stopped")
			return
		case <-wake:
		case <-ticker.C:
		}
	}
}

// The task service serves the board activity route; without this method the
// route would not be registered.
var _ httpapi.BoardActivityService = (*task.Service)(nil)

// activityCleanupInterval is how often old activity history is deleted.
const activityCleanupInterval = 24 * time.Hour

// activityCleaner deletes task and board activity older than a cutoff.
type activityCleaner interface {
	DeleteActivityBefore(ctx context.Context, cutoff time.Time, batchSize int) (storage.ActivityCleanupResult, error)
}

// runActivityCleanup deletes task and board activity older than
// retentionDays, once at start and then every interval, until ctx is done.
// A retentionDays of 0 or less keeps the history forever: it returns at once.
func runActivityCleanup(
	ctx context.Context,
	cleaner activityCleaner,
	retentionDays int,
	interval time.Duration,
) {
	if retentionDays <= 0 {
		return
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	log.Printf("Activity cleanup started: retention=%d days", retentionDays)

	for {
		// AddDate cannot overflow the way a Duration of many days can, so
		// the cutoff always lies retentionDays in the past.
		cutoff := time.Now().AddDate(0, 0, -retentionDays)
		result, err := cleaner.DeleteActivityBefore(ctx, cutoff, storage.ActivityCleanupBatchSize)
		if err != nil {
			if ctx.Err() == nil {
				log.Printf("Activity cleanup error: %v", err)
			}
		} else if result.TaskActivity > 0 || result.BoardActivity > 0 {
			log.Printf("Old activity deleted: task=%d board=%d", result.TaskActivity, result.BoardActivity)
		}

		select {
		case <-ctx.Done():
			log.Println("Activity cleanup stopped")
			return
		case <-ticker.C:
		}
	}
}

func runSessionCleanup(
	ctx context.Context,
	repository identity.SessionCleanupRepository,
	interval time.Duration,
) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	log.Println("Expired session cleanup started")

	for {
		cleanupCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		deleted, err := repository.DeleteExpiredSessions(cleanupCtx)
		cancel()

		if err != nil {
			if ctx.Err() == nil {
				log.Printf("Expired session cleanup error: %v", err)
			}
		} else if deleted > 0 {
			log.Printf("Expired sessions deleted: %d", deleted)
		}

		select {
		case <-ctx.Done():
			log.Println("Expired session cleanup stopped")
			return
		case <-ticker.C:
		}
	}
}
