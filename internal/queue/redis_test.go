package queue

import (
	"context"
	"encoding/json"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

func TestRedisConnection(t *testing.T) {
	if os.Getenv("REDIS_INTEGRATION") != "1" {
		t.Skip("set REDIS_INTEGRATION=1 to run Redis integration test")
	}

	addr := os.Getenv("REDIS_ADDR")
	if addr == "" {
		addr = "localhost:6379"
	}

	redisClient, err := NewRedisClient(addr)
	if err != nil {
		t.Fatalf("failed to connect to Redis: %v", err)
	}
	defer redisClient.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	if err := redisClient.client.Ping(ctx).Err(); err != nil {
		t.Fatalf("Redis PING failed: %v", err)
	}
}

func TestRedisPublish(t *testing.T) {
	if os.Getenv("REDIS_INTEGRATION") != "1" {
		t.Skip("set REDIS_INTEGRATION=1 to run Redis integration test")
	}

	addr := os.Getenv("REDIS_ADDR")
	if addr == "" {
		addr = "localhost:6379"
	}

	redisClient, err := NewRedisClient(addr)
	if err != nil {
		t.Fatalf("connect to Redis: %v", err)
	}
	defer redisClient.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	stream := "test:outbox:events"
	eventID := int64(time.Now().UnixNano())
	eventType := "task.created"
	payload := []byte(`{"id":123,"name":"integration-test-task"}`)

	entryID, err := redisClient.Publish(ctx, stream, eventID, eventType, payload)
	if err != nil {
		t.Fatalf("publish event: %v", err)
	}

	if entryID == "" {
		t.Fatal("expected Redis Stream entry ID")
	}

	entries, err := redisClient.client.XRange(ctx, stream, entryID, entryID).Result()
	if err != nil {
		t.Fatalf("read Redis Stream entry: %v", err)
	}

	if len(entries) != 1 {
		t.Fatalf("expected 1 stream entry, got %d", len(entries))
	}

	values := entries[0].Values

	gotEventID, ok := values["event_id"].(string)
	if !ok {
		t.Fatalf("event_id has unexpected type: %T", values["event_id"])
	}

	if gotEventID != strconv.FormatInt(eventID, 10) {
		t.Errorf("event_id = %q, want %d", gotEventID, eventID)
	}

	if got := values["event_type"]; got != eventType {
		t.Errorf("event_type = %v, want %q", got, eventType)
	}

	if got := values["payload"]; got != string(payload) {
		t.Errorf("payload = %v, want %s", got, payload)
	}

	if err := redisClient.client.XDel(ctx, stream, entryID).Err(); err != nil {
		t.Errorf("delete test stream entry: %v", err)
	}
}

func TestRedisConsumerGroup(t *testing.T) {
	if os.Getenv("REDIS_INTEGRATION") != "1" {
		t.Skip("set REDIS_INTEGRATION=1 to run Redis integration test")
	}

	addr := os.Getenv("REDIS_ADDR")
	if addr == "" {
		addr = "localhost:6379"
	}

	redisClient, err := NewRedisClient(addr)
	if err != nil {
		t.Fatalf("connect to Redis: %v", err)
	}
	defer redisClient.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	suffix := strconv.FormatInt(time.Now().UnixNano(), 10)
	stream := "test:consumer:events:" + suffix
	group := "test-workers-" + suffix
	defer redisClient.client.Del(context.Background(), stream)

	eventID := time.Now().UnixNano()
	eventType := "task.created"
	payload := []byte(`{"id":123,"name":"consumer-test"}`)

	if _, err := redisClient.Publish(ctx, stream, eventID, eventType, payload); err != nil {
		t.Fatalf("publish event: %v", err)
	}

	if err := redisClient.CreateConsumerGroup(ctx, stream, group); err != nil {
		t.Fatalf("create consumer group: %v", err)
	}

	if err := redisClient.CreateConsumerGroup(ctx, stream, group); err != nil {
		t.Fatalf("create existing consumer group: %v", err)
	}

	messages, err := redisClient.ReadGroup(ctx, stream, group, "consumer-1", 10, time.Second)
	if err != nil {
		t.Fatalf("read consumer group: %v", err)
	}

	if len(messages) != 1 {
		t.Fatalf("expected 1 message, got %d", len(messages))
	}

	message := messages[0]

	if message.EventID != eventID {
		t.Errorf("event ID = %d, want %d", message.EventID, eventID)
	}

	if message.EventType != eventType {
		t.Errorf("event type = %q, want %q", message.EventType, eventType)
	}

	if string(message.Payload) != string(payload) {
		t.Errorf("payload = %s, want %s", message.Payload, payload)
	}

	if err := redisClient.Ack(ctx, stream, group, message.ID); err != nil {
		t.Fatalf("acknowledge message: %v", err)
	}
}

func TestRedisClaimPending(t *testing.T) {
	if os.Getenv("REDIS_INTEGRATION") != "1" {
		t.Skip("set REDIS_INTEGRATION=1 to run Redis integration test")
	}

	addr := os.Getenv("REDIS_ADDR")
	if addr == "" {
		addr = "localhost:6379"
	}

	redisClient, err := NewRedisClient(addr)
	if err != nil {
		t.Fatalf("connect to Redis: %v", err)
	}
	defer redisClient.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	suffix := strconv.FormatInt(time.Now().UnixNano(), 10)
	stream := "test:claim:events:" + suffix
	group := "test-claim-workers-" + suffix
	defer redisClient.client.Del(context.Background(), stream)

	eventID := time.Now().UnixNano()
	eventType := "task.created"
	payload := []byte(`{"id":456,"name":"claim-test"}`)

	if _, err := redisClient.Publish(ctx, stream, eventID, eventType, payload); err != nil {
		t.Fatalf("publish event: %v", err)
	}

	if err := redisClient.CreateConsumerGroup(ctx, stream, group); err != nil {
		t.Fatalf("create consumer group: %v", err)
	}

	originalMessages, err := redisClient.ReadGroup(
		ctx, stream, group, "consumer-1", 10, time.Second,
	)
	if err != nil {
		t.Fatalf("read message with consumer-1: %v", err)
	}

	if len(originalMessages) != 1 {
		t.Fatalf("expected 1 original message, got %d", len(originalMessages))
	}

	time.Sleep(100 * time.Millisecond)

	claimedMessages, _, err := redisClient.ClaimPending(
		ctx, stream, group, "consumer-2", 50*time.Millisecond, "0-0", 10,
	)
	if err != nil {
		t.Fatalf("claim pending message: %v", err)
	}

	if len(claimedMessages) != 1 {
		t.Fatalf("expected 1 claimed message, got %d", len(claimedMessages))
	}

	claimed := claimedMessages[0]

	if claimed.ID != originalMessages[0].ID {
		t.Errorf("claimed message ID = %q, want %q", claimed.ID, originalMessages[0].ID)
	}

	if claimed.EventID != eventID {
		t.Errorf("claimed event ID = %d, want %d", claimed.EventID, eventID)
	}

	if err := redisClient.Ack(ctx, stream, group, claimed.ID); err != nil {
		t.Fatalf("acknowledge claimed message: %v", err)
	}
}

func TestRedisMoveToDeadLetter(t *testing.T) {
	if os.Getenv("REDIS_INTEGRATION") != "1" {
		t.Skip("set REDIS_INTEGRATION=1 to run Redis integration test")
	}

	addr := os.Getenv("REDIS_ADDR")
	if addr == "" {
		addr = "localhost:6379"
	}

	redisClient, err := NewRedisClient(addr)
	if err != nil {
		t.Fatalf("connect to Redis: %v", err)
	}
	defer redisClient.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	suffix := strconv.FormatInt(time.Now().UnixNano(), 10)
	stream := "test:dlq:events:" + suffix
	deadLetterStream := "test:dlq:dead:" + suffix
	group := "test-dlq-workers-" + suffix

	defer redisClient.client.Del(context.Background(), stream, deadLetterStream)

	eventID := time.Now().UnixNano()
	eventType := "task.created"
	payload := []byte(`{"id":789,"name":"dead-letter-test"}`)

	messageID, err := redisClient.Publish(ctx, stream, eventID, eventType, payload)
	if err != nil {
		t.Fatalf("publish event: %v", err)
	}

	if err := redisClient.CreateConsumerGroup(ctx, stream, group); err != nil {
		t.Fatalf("create consumer group: %v", err)
	}

	messages, err := redisClient.ReadGroup(ctx, stream, group, "consumer-1", 10, time.Second)
	if err != nil {
		t.Fatalf("read message: %v", err)
	}

	if len(messages) != 1 {
		t.Fatalf("expected 1 message, got %d", len(messages))
	}

	message := messages[0]

	if message.ID != messageID {
		t.Fatalf("message ID = %q, want %q", message.ID, messageID)
	}

	attempts, err := redisClient.GetDeliveryCount(ctx, stream, group, message.ID)
	if err != nil {
		t.Fatalf("get initial delivery count: %v", err)
	}

	if attempts != 1 {
		t.Fatalf("initial delivery count = %d, want 1", attempts)
	}

	moved, err := redisClient.MoveToDeadLetter(
		ctx,
		stream,
		group,
		deadLetterStream,
		message,
		2,
		"simulated processing failure",
	)
	if err != nil {
		t.Fatalf("check dead letter threshold: %v", err)
	}

	if moved {
		t.Fatal("message moved to dead letter before reaching the attempt limit")
	}

	attempts, err = redisClient.GetDeliveryCount(ctx, stream, group, message.ID)
	if err != nil {
		t.Fatalf("get delivery count after first check: %v", err)
	}

	if attempts != 1 {
		t.Fatalf("delivery count = %d, want 1", attempts)
	}

	claimed, _, err := redisClient.ClaimPending(
		ctx,
		stream,
		group,
		"consumer-2",
		0,
		"0-0",
		10,
	)
	if err != nil {
		t.Fatalf("claim pending message: %v", err)
	}

	if len(claimed) != 1 {
		t.Fatalf("expected 1 claimed message, got %d", len(claimed))
	}

	attempts, err = redisClient.GetDeliveryCount(ctx, stream, group, message.ID)
	if err != nil {
		t.Fatalf("get delivery count after claim: %v", err)
	}

	if attempts != 2 {
		t.Fatalf("delivery count after claim = %d, want 2", attempts)
	}

	moved, err = redisClient.MoveToDeadLetter(
		ctx,
		stream,
		group,
		deadLetterStream,
		claimed[0],
		2,
		"simulated processing failure",
	)
	if err != nil {
		t.Fatalf("move message to dead letter: %v", err)
	}

	if !moved {
		t.Fatal("expected message to be moved to dead letter")
	}

	pending, err := redisClient.client.XPendingExt(ctx, &redis.XPendingExtArgs{
		Stream: stream,
		Group:  group,
		Start:  message.ID,
		End:    message.ID,
		Count:  1,
	}).Result()
	if err != nil {
		t.Fatalf("check original pending message: %v", err)
	}

	if len(pending) != 0 {
		t.Fatalf("expected original message to be acknowledged, got %d pending entries", len(pending))
	}

	deadMessages, err := redisClient.client.XRange(ctx, deadLetterStream, "-", "+").Result()
	if err != nil {
		t.Fatalf("read dead letter stream: %v", err)
	}

	if len(deadMessages) != 1 {
		t.Fatalf("expected 1 dead letter message, got %d", len(deadMessages))
	}

	values := deadMessages[0].Values

	if got := values["original_message_id"]; got != message.ID {
		t.Errorf("original_message_id = %v, want %q", got, message.ID)
	}

	if got := values["event_id"]; got != strconv.FormatInt(eventID, 10) {
		t.Errorf("event_id = %v, want %d", got, eventID)
	}

	if got := values["event_type"]; got != eventType {
		t.Errorf("event_type = %v, want %q", got, eventType)
	}

	if got := values["payload"]; got != string(payload) {
		t.Errorf("payload = %v, want %s", got, payload)
	}

	if got := values["attempts"]; got != "2" {
		t.Errorf("attempts = %v, want 2", got)
	}

	if got := values["reason"]; got != "simulated processing failure" {
		t.Errorf("reason = %v, want simulated processing failure", got)
	}
}

func TestRedisIncrementWithTTL(t *testing.T) {
	if os.Getenv("REDIS_INTEGRATION") != "1" {
		t.Skip("set REDIS_INTEGRATION=1 to run Redis integration test")
	}

	addr := os.Getenv("REDIS_ADDR")
	if addr == "" {
		addr = "localhost:6379"
	}

	redisClient, err := NewRedisClient(addr)
	if err != nil {
		t.Fatalf("connect to Redis: %v", err)
	}
	defer redisClient.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	key := "test:rate-limit:" + strconv.FormatInt(time.Now().UnixNano(), 10)
	defer redisClient.client.Del(context.Background(), key)

	window := 5 * time.Second

	firstCount, firstTTL, err := redisClient.IncrementWithTTL(ctx, key, window)
	if err != nil {
		t.Fatalf("first increment: %v", err)
	}

	if firstCount != 1 {
		t.Fatalf("first count = %d, want 1", firstCount)
	}

	if firstTTL <= 0 || firstTTL > window {
		t.Fatalf("first TTL = %v, want a positive duration no greater than %v", firstTTL, window)
	}

	secondCount, secondTTL, err := redisClient.IncrementWithTTL(ctx, key, window)
	if err != nil {
		t.Fatalf("second increment: %v", err)
	}

	if secondCount != 2 {
		t.Fatalf("second count = %d, want 2", secondCount)
	}

	if secondTTL <= 0 || secondTTL > firstTTL {
		t.Fatalf("second TTL = %v, want a positive duration no greater than first TTL %v", secondTTL, firstTTL)
	}
}

func TestRedisPublishNotification(t *testing.T) {
	if os.Getenv("REDIS_INTEGRATION") != "1" {
		t.Skip("set REDIS_INTEGRATION=1 to run Redis integration test")
	}

	addr := os.Getenv("REDIS_ADDR")
	if addr == "" {
		addr = "localhost:6379"
	}

	redisClient, err := NewRedisClient(addr)
	if err != nil {
		t.Fatalf("connect to Redis: %v", err)
	}
	defer redisClient.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	suffix := strconv.FormatInt(time.Now().UnixNano(), 10)
	channel := "test:status:notifications:" + suffix

	pubsub := redisClient.client.Subscribe(ctx, channel)
	defer pubsub.Close()

	if _, err := pubsub.Receive(ctx); err != nil {
		t.Fatalf("subscribe to Redis channel: %v", err)
	}

	eventID := int64(time.Now().UnixNano())
	eventType := "task.status_changed"
	payload := []byte(`{"id":123,"old_status":"pending","new_status":"completed"}`)

	if err := redisClient.PublishNotification(
		ctx,
		channel,
		eventID,
		eventType,
		payload,
	); err != nil {
		t.Fatalf("publish notification: %v", err)
	}

	message, err := pubsub.ReceiveMessage(ctx)
	if err != nil {
		t.Fatalf("receive notification: %v", err)
	}

	if message.Channel != channel {
		t.Errorf("channel = %q, want %q", message.Channel, channel)
	}

	var envelope notificationEnvelope
	if err := json.Unmarshal([]byte(message.Payload), &envelope); err != nil {
		t.Fatalf("unmarshal notification envelope: %v", err)
	}

	if envelope.EventID != eventID {
		t.Errorf("event ID = %d, want %d", envelope.EventID, eventID)
	}

	if envelope.EventType != eventType {
		t.Errorf("event type = %q, want %q", envelope.EventType, eventType)
	}

	var gotPayload map[string]any
	if err := json.Unmarshal(envelope.Payload, &gotPayload); err != nil {
		t.Fatalf("unmarshal notification payload: %v", err)
	}

	var wantPayload map[string]any
	if err := json.Unmarshal(payload, &wantPayload); err != nil {
		t.Fatalf("unmarshal expected payload: %v", err)
	}

	if gotPayload["id"] != wantPayload["id"] ||
		gotPayload["old_status"] != wantPayload["old_status"] ||
		gotPayload["new_status"] != wantPayload["new_status"] {
		t.Errorf("payload = %v, want %v", gotPayload, wantPayload)
	}
}
