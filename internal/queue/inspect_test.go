package queue

import (
	"context"
	"os"
	"strconv"
	"testing"
	"time"
)

func TestRedisStreamStatsAndDeadLetters(t *testing.T) {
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

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	suffix := strconv.FormatInt(time.Now().UnixNano(), 10)
	stream := "test:inspect:events:" + suffix
	dead := stream + ":dead"
	group := "test-inspect-" + suffix
	defer redisClient.client.Del(context.Background(), stream, dead)

	// A missing stream is reported as empty, not as an error.
	stats, err := redisClient.StreamStats(ctx, stream, group)
	if err != nil {
		t.Fatalf("stats of missing stream: %v", err)
	}
	if stats.Length != 0 || stats.GroupExists {
		t.Fatalf("missing stream stats = %+v", stats)
	}

	for i := int64(1); i <= 3; i++ {
		if _, err := redisClient.Publish(ctx, stream, i, "task.created", []byte(`{"id":1}`)); err != nil {
			t.Fatalf("publish: %v", err)
		}
	}

	stats, err = redisClient.StreamStats(ctx, stream, group)
	if err != nil {
		t.Fatalf("stats without group: %v", err)
	}
	if stats.Length != 3 || stats.GroupExists {
		t.Fatalf("stats without group = %+v", stats)
	}

	if err := redisClient.client.XGroupCreate(ctx, stream, group, "0").Err(); err != nil {
		t.Fatalf("create group: %v", err)
	}
	messages, err := redisClient.ReadGroup(ctx, stream, group, "consumer-1", 2, time.Second)
	if err != nil || len(messages) != 2 {
		t.Fatalf("read group: %d messages, %v", len(messages), err)
	}

	stats, err = redisClient.StreamStats(ctx, stream, group)
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	if !stats.GroupExists || stats.Length != 3 || stats.Pending != 2 || stats.Lag != 1 {
		t.Fatalf("stats = %+v, want length 3, pending 2, lag 1", stats)
	}
	if len(stats.Consumers) != 1 || stats.Consumers[0].Name != "consumer-1" || stats.Consumers[0].Pending != 2 {
		t.Fatalf("consumers = %+v", stats.Consumers)
	}

	moved, err := redisClient.MoveToDeadLetter(ctx, stream, group, dead, messages[0], 1, "processing failed")
	if err != nil || !moved {
		t.Fatalf("move to dead letter: %v, %v", moved, err)
	}

	length, letters, err := redisClient.RecentDeadLetters(ctx, dead, 10)
	if err != nil {
		t.Fatalf("dead letters: %v", err)
	}
	if length != 1 || len(letters) != 1 {
		t.Fatalf("dead letters: length %d, %d entries", length, len(letters))
	}
	letter := letters[0]
	if letter.EventID != messages[0].EventID || letter.EventType != "task.created" ||
		letter.Reason != "processing failed" || letter.Attempts != 1 ||
		letter.OriginalMessageID != messages[0].ID || letter.FailedAt.IsZero() {
		t.Fatalf("dead letter = %+v", letter)
	}

	// A missing dead-letter stream is empty.
	length, letters, err = redisClient.RecentDeadLetters(ctx, dead+":none", 10)
	if err != nil || length != 0 || len(letters) != 0 {
		t.Fatalf("missing dead letters: %d, %v, %v", length, letters, err)
	}
}
