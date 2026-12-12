package httpapi

import (
	"math"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Each user may change data at DefaultMutationRate requests a second, with
// bursts of up to DefaultMutationBurst: far above what a person dragging
// cards produces, low enough that one client cannot take a small server's
// CPU from everyone else.
const (
	DefaultMutationRate  = 5
	DefaultMutationBurst = 30
)

// mutationSweepInterval is how often buckets that refilled are dropped.
const mutationSweepInterval = time.Minute

// userRateLimiter is a token bucket per user, kept in process memory: it
// costs no Redis round trip on every change, and each API instance limits
// on its own, which is enough to keep one user from hogging an instance.
type userRateLimiter struct {
	mu        sync.Mutex
	rate      float64
	burst     float64
	buckets   map[uuid.UUID]*tokenBucket
	lastSweep time.Time
	now       func() time.Time
}

type tokenBucket struct {
	tokens float64
	last   time.Time
}

func newUserRateLimiter(rate float64, burst int) *userRateLimiter {
	return &userRateLimiter{
		rate:    rate,
		burst:   float64(burst),
		buckets: make(map[uuid.UUID]*tokenBucket),
		now:     time.Now,
	}
}

// allow takes one token from the user's bucket. When the bucket is empty it
// returns false and how long until a token is available.
func (l *userRateLimiter) allow(userID uuid.UUID) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	if now.Sub(l.lastSweep) >= mutationSweepInterval {
		l.sweep(now)
	}

	bucket, ok := l.buckets[userID]
	if !ok {
		bucket = &tokenBucket{tokens: l.burst, last: now}
		l.buckets[userID] = bucket
	}
	bucket.tokens = math.Min(l.burst, bucket.tokens+now.Sub(bucket.last).Seconds()*l.rate)
	bucket.last = now

	if bucket.tokens < 1 {
		wait := time.Duration((1 - bucket.tokens) / l.rate * float64(time.Second))
		return false, wait
	}
	bucket.tokens--
	return true, 0
}

// sweep drops the buckets that have refilled, which behave like new ones.
func (l *userRateLimiter) sweep(now time.Time) {
	full := time.Duration(l.burst / l.rate * float64(time.Second))
	for userID, bucket := range l.buckets {
		if now.Sub(bucket.last) >= full {
			delete(l.buckets, userID)
		}
	}
	l.lastSweep = now
}

// isMutation reports whether a request changes data.
func isMutation(r *http.Request) bool {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	}
	return true
}

// allowMutation answers 429 with Retry-After and returns false when the
// user changes data faster than the limit allows.
func (h *IdentityHandler) allowMutation(w http.ResponseWriter, r *http.Request, userID uuid.UUID) bool {
	if h.mutations == nil || !isMutation(r) {
		return true
	}
	ok, wait := h.mutations.allow(userID)
	if ok {
		return true
	}
	retryAfter := int64(math.Ceil(wait.Seconds()))
	if retryAfter < 1 {
		retryAfter = 1
	}
	w.Header().Set("Retry-After", strconv.FormatInt(retryAfter, 10))
	writeJSON(w, http.StatusTooManyRequests, errorResponse{Error: "too many changes, slow down"})
	return false
}
