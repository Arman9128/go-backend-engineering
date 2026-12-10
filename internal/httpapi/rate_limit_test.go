package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type mockRateLimitStore struct {
	count int64
	ttl   time.Duration
	err   error

	key    string
	window time.Duration
	calls  int
}

func (m *mockRateLimitStore) IncrementWithTTL(
	_ context.Context,
	key string,
	window time.Duration,
) (int64, time.Duration, error) {
	m.calls++
	m.key = key
	m.window = window
	return m.count, m.ttl, m.err
}

func TestRateLimit(t *testing.T) {
	t.Run("allows request within limit", func(t *testing.T) {
		store := &mockRateLimitStore{
			count: 2,
			ttl:   time.Minute,
		}
		nextCalled := false

		next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			nextCalled = true
			w.WriteHeader(http.StatusNoContent)
		})

		handler := rateLimit(store, TrustedProxies{}, "login", 10, 15*time.Minute, next)
		request := newTestRequest(http.MethodPost, "/auth/login", nil)
		recorder := httptest.NewRecorder()

		handler.ServeHTTP(recorder, request)

		if recorder.Code != http.StatusNoContent {
			t.Fatalf("status = %d, want %d", recorder.Code, http.StatusNoContent)
		}
		if !nextCalled {
			t.Fatal("next handler was not called")
		}
		if store.calls != 1 {
			t.Fatalf("store calls = %d, want 1", store.calls)
		}
		if !strings.Contains(store.key, "rate-limit:auth:login:") {
			t.Fatalf("unexpected Redis key: %q", store.key)
		}
		if strings.Contains(store.key, "192.0.2.1") {
			t.Fatalf("Redis key contains raw client IP: %q", store.key)
		}
		if store.window != 15*time.Minute {
			t.Fatalf("window = %v, want 15m", store.window)
		}
	})

	t.Run("rejects request over limit", func(t *testing.T) {
		store := &mockRateLimitStore{
			count: 3,
			ttl:   1500 * time.Millisecond,
		}
		nextCalled := false

		next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			nextCalled = true
		})

		handler := rateLimit(store, TrustedProxies{}, "login", 2, time.Minute, next)
		request := newTestRequest(http.MethodPost, "/auth/login", nil)
		recorder := httptest.NewRecorder()

		handler.ServeHTTP(recorder, request)

		if recorder.Code != http.StatusTooManyRequests {
			t.Fatalf("status = %d, want %d", recorder.Code, http.StatusTooManyRequests)
		}
		if nextCalled {
			t.Fatal("next handler was called after the limit was exceeded")
		}
		if got := recorder.Header().Get("Retry-After"); got != "2" {
			t.Fatalf("Retry-After = %q, want %q", got, "2")
		}
		if !strings.Contains(recorder.Body.String(), "too many requests") {
			t.Fatalf("unexpected response body: %s", recorder.Body.String())
		}
	})

	t.Run("fails closed when Redis returns an error", func(t *testing.T) {
		store := &mockRateLimitStore{
			err: errors.New("Redis unavailable"),
		}
		nextCalled := false

		next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			nextCalled = true
		})

		handler := rateLimit(store, TrustedProxies{}, "register", 5, time.Hour, next)
		request := newTestRequest(http.MethodPost, "/auth/register", nil)
		recorder := httptest.NewRecorder()

		handler.ServeHTTP(recorder, request)

		if recorder.Code != http.StatusServiceUnavailable {
			t.Fatalf("status = %d, want %d", recorder.Code, http.StatusServiceUnavailable)
		}
		if nextCalled {
			t.Fatal("next handler was called after Redis failure")
		}
	})

	t.Run("rejects invalid client address", func(t *testing.T) {
		store := &mockRateLimitStore{}
		nextCalled := false

		next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			nextCalled = true
		})

		handler := rateLimit(store, TrustedProxies{}, "login", 10, time.Minute, next)
		request := newTestRequest(http.MethodPost, "/auth/login", nil)
		request.RemoteAddr = "invalid-address"
		recorder := httptest.NewRecorder()

		handler.ServeHTTP(recorder, request)

		if recorder.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want %d", recorder.Code, http.StatusBadRequest)
		}
		if nextCalled {
			t.Fatal("next handler was called with an invalid client address")
		}
		if store.calls != 0 {
			t.Fatalf("store calls = %d, want 0", store.calls)
		}
	})
}

func TestIdentityRoutesRateLimits(t *testing.T) {
	t.Run("login limit", func(t *testing.T) {
		service := newMockIdentityService()
		store := &mockRateLimitStore{
			count: 11,
			ttl:   10 * time.Minute,
		}

		handler := newTestIdentityHandler(service, false)
		handler.SetRateLimitStore(store)

		request := newTestRequest(
			http.MethodPost,
			"/auth/login",
			strings.NewReader(`{"email":"user@example.com","password":"strong-password"}`),
		)
		recorder := httptest.NewRecorder()

		handler.Routes().ServeHTTP(recorder, request)

		if recorder.Code != http.StatusTooManyRequests {
			t.Fatalf("status = %d, want %d", recorder.Code, http.StatusTooManyRequests)
		}
		if service.loginCalls != 0 {
			t.Fatalf("login calls = %d, want 0", service.loginCalls)
		}
		if !strings.Contains(store.key, ":login:") {
			t.Fatalf("unexpected Redis key: %q", store.key)
		}
		if store.window != 15*time.Minute {
			t.Fatalf("window = %v, want 15m", store.window)
		}
	})

	t.Run("register limit", func(t *testing.T) {
		service := newMockIdentityService()
		store := &mockRateLimitStore{
			count: 6,
			ttl:   30 * time.Minute,
		}

		handler := newTestIdentityHandler(service, false)
		handler.SetRateLimitStore(store)

		request := newTestRequest(
			http.MethodPost,
			"/auth/register",
			strings.NewReader(`{"email":"user@example.com","name":"Test User","password":"strong-password"}`),
		)
		recorder := httptest.NewRecorder()

		handler.Routes().ServeHTTP(recorder, request)

		if recorder.Code != http.StatusTooManyRequests {
			t.Fatalf("status = %d, want %d", recorder.Code, http.StatusTooManyRequests)
		}
		if service.registerCalls != 0 {
			t.Fatalf("register calls = %d, want 0", service.registerCalls)
		}
		if !strings.Contains(store.key, ":register:") {
			t.Fatalf("unexpected Redis key: %q", store.key)
		}
		if store.window != time.Hour {
			t.Fatalf("window = %v, want 1h", store.window)
		}
	})
}

func TestRateLimitWithoutStore(t *testing.T) {
	nextCalled := false

	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		nextCalled = true
	})

	handler := rateLimit(nil, TrustedProxies{}, "login", 10, 15*time.Minute, next)
	request := newTestRequest(http.MethodPost, "/auth/login", nil)
	recorder := httptest.NewRecorder()

	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusServiceUnavailable)
	}
	if nextCalled {
		t.Fatal("next handler was called without a rate limit store")
	}
}
