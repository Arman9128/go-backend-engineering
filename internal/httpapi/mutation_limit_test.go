package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestUserRateLimiterRefillsAtTheRate(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	limiter := newUserRateLimiter(2, 3)
	limiter.now = func() time.Time { return now }
	user := uuid.New()

	for i := range 3 {
		if ok, _ := limiter.allow(user); !ok {
			t.Fatalf("request %d of the burst was refused", i+1)
		}
	}
	ok, wait := limiter.allow(user)
	if ok || wait != 500*time.Millisecond {
		t.Fatalf("request past the burst = (%t, %v), want refused for 500ms", ok, wait)
	}

	// Another user has a bucket of its own.
	if ok, _ := limiter.allow(uuid.New()); !ok {
		t.Fatal("another user was refused")
	}

	now = now.Add(500 * time.Millisecond)
	if ok, _ := limiter.allow(user); !ok {
		t.Fatal("request after one token refilled was refused")
	}
	if ok, _ := limiter.allow(user); ok {
		t.Fatal("second request after one token refilled was allowed")
	}
}

func TestUserRateLimiterDropsRefilledBuckets(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	limiter := newUserRateLimiter(1, 5)
	limiter.now = func() time.Time { return now }

	idle, busy := uuid.New(), uuid.New()
	limiter.allow(idle)
	now = now.Add(mutationSweepInterval - time.Second)
	limiter.allow(busy)

	// The idle bucket refilled long ago; the busy one is still refilling.
	now = now.Add(time.Second)
	limiter.allow(uuid.New())
	if _, ok := limiter.buckets[idle]; ok {
		t.Error("refilled bucket was kept")
	}
	if _, ok := limiter.buckets[busy]; !ok {
		t.Error("bucket still refilling was dropped")
	}
}

func TestRequireAuthenticationLimitsChangesPerUser(t *testing.T) {
	service := newMockIdentityService()
	handler := newTestIdentityHandler(service, false)
	handler.SetMutationRateLimit(1, 2)

	protected := handler.RequireAuthentication(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	serve := func(method string) *httptest.ResponseRecorder {
		request := newTestRequest(method, "/boards/1/tasks", nil)
		request.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "valid-session-token"})
		recorder := httptest.NewRecorder()
		protected.ServeHTTP(recorder, request)
		return recorder
	}

	for i := range 2 {
		if code := serve(http.MethodPost).Code; code != http.StatusNoContent {
			t.Fatalf("change %d status = %d, want 204", i+1, code)
		}
	}
	limited := serve(http.MethodPatch)
	if limited.Code != http.StatusTooManyRequests || limited.Header().Get("Retry-After") != "1" {
		t.Fatalf("change past the burst = %d with Retry-After %q, want 429 with 1",
			limited.Code, limited.Header().Get("Retry-After"))
	}

	// Reads are not limited.
	if code := serve(http.MethodGet).Code; code != http.StatusNoContent {
		t.Fatalf("read status = %d, want 204", code)
	}

	handler.SetMutationRateLimit(0, 0)
	if code := serve(http.MethodDelete).Code; code != http.StatusNoContent {
		t.Fatalf("change without a limit status = %d, want 204", code)
	}
}
