package httpapi

import (
	"context"
	"crypto/sha256"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"time"
)

type RateLimitStore interface {
	IncrementWithTTL(
		ctx context.Context,
		key string,
		window time.Duration,
	) (int64, time.Duration, error)
}

// rateLimit limits requests per client IP address. The address comes from
// proxies.ClientIP, so a request forwarded by a trusted proxy is counted
// against the original client rather than the proxy.
func rateLimit(
	store RateLimitStore,
	proxies TrustedProxies,
	scope string,
	limit int64,
	window time.Duration,
	next http.Handler,
) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip, ok := proxies.ClientIP(r)
		if !ok {
			writeJSON(w, http.StatusBadRequest, errorResponse{
				Error: "invalid client address",
			})
			return
		}

		if !allowRequest(w, r, store, rateLimitKey(scope, ip.String()), limit, window) {
			return
		}

		next.ServeHTTP(w, r)
	})
}

// rateLimitKey builds a Redis key that does not store the raw subject, such
// as an IP address or an email address.
func rateLimitKey(scope, subject string) string {
	return fmt.Sprintf("rate-limit:auth:%s:%x", scope, sha256.Sum256([]byte(subject)))
}

// allowRequest counts one request against key. When the request is not
// allowed it writes the response itself: 429 with Retry-After over the
// limit, and 503 when the counter is unavailable, so authentication fails
// closed.
func allowRequest(
	w http.ResponseWriter,
	r *http.Request,
	store RateLimitStore,
	key string,
	limit int64,
	window time.Duration,
) bool {
	if store == nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{
			Error: "authentication temporarily unavailable",
		})
		return false
	}

	count, ttl, err := store.IncrementWithTTL(r.Context(), key, window)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{
			Error: "authentication temporarily unavailable",
		})
		return false
	}

	if count > limit {
		retryAfter := int64(math.Ceil(ttl.Seconds()))
		if retryAfter < 1 {
			retryAfter = 1
		}

		w.Header().Set("Retry-After", strconv.FormatInt(retryAfter, 10))
		writeJSON(w, http.StatusTooManyRequests, errorResponse{
			Error: "too many requests",
		})
		return false
	}

	return true
}
