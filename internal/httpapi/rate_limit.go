package httpapi

import (
	"context"
	"crypto/sha256"
	"fmt"
	"math"
	"net"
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

func rateLimit(
	store RateLimitStore,
	scope string,
	limit int64,
	window time.Duration,
	next http.Handler,
) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if store == nil {
			writeJSON(w, http.StatusServiceUnavailable, errorResponse{
				Error: "authentication temporarily unavailable",
			})
			return
		}

		ip, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil || ip == "" {
			writeJSON(w, http.StatusBadRequest, errorResponse{
				Error: "invalid client address",
			})
			return
		}

		ipHash := sha256.Sum256([]byte(ip))
		key := fmt.Sprintf("rate-limit:auth:%s:%x", scope, ipHash)

		count, ttl, err := store.IncrementWithTTL(r.Context(), key, window)
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, errorResponse{
				Error: "authentication temporarily unavailable",
			})
			return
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
			return
		}

		next.ServeHTTP(w, r)
	})
}
