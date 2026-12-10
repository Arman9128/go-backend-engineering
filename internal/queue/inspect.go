package queue

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

// StreamStats describes a stream and one of its consumer groups, for
// monitoring.
type StreamStats struct {
	Stream string
	Length int64
	// GroupExists is false until the workers create the group.
	GroupExists bool
	Group       string
	// Pending counts messages delivered to a consumer but not acknowledged.
	Pending int64
	// Lag counts messages not yet delivered to the group; -1 when Redis
	// cannot tell, for example after entries were deleted.
	Lag             int64
	LastDeliveredID string
	// OldestPendingIdle is how long the oldest pending message has waited
	// since its last delivery.
	OldestPendingIdle time.Duration
	Consumers         []ConsumerStats
}

// ConsumerStats describes one consumer of a group. Idle is the time since
// its last read attempt; a consumer blocked on XREADGROUP stays near zero.
type ConsumerStats struct {
	Name     string
	Pending  int64
	Idle     time.Duration
	Inactive time.Duration
}

// DeadLetter is one entry of a dead-letter stream, as MoveToDeadLetter
// writes it.
type DeadLetter struct {
	ID                string
	OriginalMessageID string
	EventID           int64
	EventType         string
	Attempts          int64
	Reason            string
	FailedAt          time.Time
}

// StreamStats reads the stream's length, the group's counters and its
// consumers. A missing stream or group is reported, not an error.
func (r *RedisClient) StreamStats(ctx context.Context, stream, group string) (StreamStats, error) {
	if stream == "" || group == "" {
		return StreamStats{}, fmt.Errorf("read stream stats: stream and group are required")
	}
	stats := StreamStats{Stream: stream, Group: group, Lag: -1, Consumers: []ConsumerStats{}}

	length, err := r.client.XLen(ctx, stream).Result()
	if err != nil {
		return StreamStats{}, fmt.Errorf("read stream length: %w", err)
	}
	stats.Length = length

	groups, err := r.client.XInfoGroups(ctx, stream).Result()
	if err != nil {
		if isNoSuchKey(err) {
			return stats, nil
		}
		return StreamStats{}, fmt.Errorf("read stream groups: %w", err)
	}
	for _, info := range groups {
		if info.Name != group {
			continue
		}
		stats.GroupExists = true
		stats.Pending = info.Pending
		stats.Lag = info.Lag
		stats.LastDeliveredID = info.LastDeliveredID
	}
	if !stats.GroupExists {
		return stats, nil
	}

	consumers, err := r.client.XInfoConsumers(ctx, stream, group).Result()
	if err != nil {
		return StreamStats{}, fmt.Errorf("read stream consumers: %w", err)
	}
	for _, consumer := range consumers {
		stats.Consumers = append(stats.Consumers, ConsumerStats{
			Name:     consumer.Name,
			Pending:  consumer.Pending,
			Idle:     consumer.Idle,
			Inactive: consumer.Inactive,
		})
	}

	if stats.Pending > 0 {
		oldest, err := r.client.XPendingExt(ctx, &redis.XPendingExtArgs{
			Stream: stream,
			Group:  group,
			Start:  "-",
			End:    "+",
			Count:  1,
		}).Result()
		if err != nil {
			return StreamStats{}, fmt.Errorf("read oldest pending message: %w", err)
		}
		if len(oldest) > 0 {
			stats.OldestPendingIdle = oldest[0].Idle
		}
	}

	return stats, nil
}

// RecentDeadLetters returns the dead-letter stream's length and its newest
// entries, newest first.
func (r *RedisClient) RecentDeadLetters(ctx context.Context, stream string, count int64) (int64, []DeadLetter, error) {
	if stream == "" || count <= 0 {
		return 0, nil, fmt.Errorf("read dead letters: stream and a positive count are required")
	}
	length, err := r.client.XLen(ctx, stream).Result()
	if err != nil {
		return 0, nil, fmt.Errorf("read dead-letter length: %w", err)
	}
	entries, err := r.client.XRevRangeN(ctx, stream, "+", "-", count).Result()
	if err != nil {
		return 0, nil, fmt.Errorf("read dead letters: %w", err)
	}

	letters := make([]DeadLetter, 0, len(entries))
	for _, entry := range entries {
		letter := DeadLetter{
			ID:                entry.ID,
			OriginalMessageID: stringValue(entry.Values["original_message_id"]),
			EventType:         stringValue(entry.Values["event_type"]),
			Reason:            stringValue(entry.Values["reason"]),
		}
		// Malformed fields are shown empty rather than hiding the entry.
		letter.EventID, _ = strconv.ParseInt(stringValue(entry.Values["event_id"]), 10, 64)
		letter.Attempts, _ = strconv.ParseInt(stringValue(entry.Values["attempts"]), 10, 64)
		letter.FailedAt, _ = time.Parse(time.RFC3339Nano, stringValue(entry.Values["failed_at"]))
		letters = append(letters, letter)
	}
	return length, letters, nil
}

func stringValue(value interface{}) string {
	switch typed := value.(type) {
	case string:
		return typed
	case nil:
		return ""
	default:
		return fmt.Sprint(typed)
	}
}

func isNoSuchKey(err error) bool {
	var redisErr redis.Error
	return errors.As(err, &redisErr) && strings.Contains(strings.ToLower(redisErr.Error()), "no such key")
}

// ErrDeadLetterNotFound means the dead-letter stream has no entry with the
// given ID, for example because it was already replayed or discarded.
var ErrDeadLetterNotFound = errors.New("dead letter not found")

// replayDeadLetter moves one dead-letter entry back to the stream as a new
// message with the original event fields, in one atomic step.
var replayDeadLetter = redis.NewScript(`
	local entries = redis.call('XRANGE', KEYS[1], ARGV[1], ARGV[1])
	if #entries == 0 then
		return 0
	end

	local fields = entries[1][2]
	local values = {}
	for i = 1, #fields, 2 do
		values[fields[i]] = fields[i + 1]
	end
	if not values['event_id'] or not values['event_type'] or not values['payload'] then
		return redis.error_reply('dead letter is missing event fields')
	end

	local id = redis.call(
		'XADD', KEYS[2], '*',
		'event_id', values['event_id'],
		'event_type', values['event_type'],
		'payload', values['payload']
	)
	redis.call('XDEL', KEYS[1], ARGV[1])
	return id
`)

// ReplayDeadLetter moves the dead-letter entry back to stream, where the
// consumer group delivers it again, and returns the new message ID.
func (r *RedisClient) ReplayDeadLetter(ctx context.Context, deadLetterStream, stream, entryID string) (string, error) {
	if deadLetterStream == "" || stream == "" || !validEntryID(entryID) {
		return "", fmt.Errorf("replay dead letter: streams and a valid entry ID are required")
	}
	result, err := replayDeadLetter.Run(ctx, r.client, []string{deadLetterStream, stream}, entryID).Result()
	if err != nil {
		return "", fmt.Errorf("replay dead letter %s: %w", entryID, err)
	}
	messageID, ok := result.(string)
	if !ok {
		return "", ErrDeadLetterNotFound
	}
	return messageID, nil
}

// DiscardDeadLetter deletes the dead-letter entry.
func (r *RedisClient) DiscardDeadLetter(ctx context.Context, deadLetterStream, entryID string) error {
	if deadLetterStream == "" || !validEntryID(entryID) {
		return fmt.Errorf("discard dead letter: stream and a valid entry ID are required")
	}
	deleted, err := r.client.XDel(ctx, deadLetterStream, entryID).Result()
	if err != nil {
		return fmt.Errorf("discard dead letter %s: %w", entryID, err)
	}
	if deleted == 0 {
		return ErrDeadLetterNotFound
	}
	return nil
}

// validEntryID accepts a complete stream entry ID: milliseconds, a dash
// and a sequence number.
func validEntryID(id string) bool {
	milliseconds, sequence, found := strings.Cut(id, "-")
	if !found {
		return false
	}
	_, msErr := strconv.ParseUint(milliseconds, 10, 64)
	_, seqErr := strconv.ParseUint(sequence, 10, 64)
	return msErr == nil && seqErr == nil
}
