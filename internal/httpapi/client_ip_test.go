package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func mustTrustedProxies(t *testing.T, value string) TrustedProxies {
	t.Helper()

	proxies, err := ParseTrustedProxies(value)
	if err != nil {
		t.Fatalf("ParseTrustedProxies(%q): %v", value, err)
	}
	return proxies
}

func TestTrustedProxiesClientIP(t *testing.T) {
	loopback := "127.0.0.0/8,::1"

	tests := []struct {
		name       string
		trusted    string
		remoteAddr string
		forwarded  []string
		want       string
	}{
		{
			name:       "untrusted peer ignores the header",
			trusted:    loopback,
			remoteAddr: "203.0.113.7:51000",
			forwarded:  []string{"198.51.100.1"},
			want:       "203.0.113.7",
		},
		{
			name:       "no trusted proxies ignores the header",
			trusted:    "",
			remoteAddr: "127.0.0.1:51000",
			forwarded:  []string{"198.51.100.1"},
			want:       "127.0.0.1",
		},
		{
			name:       "trusted peer without header",
			trusted:    loopback,
			remoteAddr: "127.0.0.1:51000",
			want:       "127.0.0.1",
		},
		{
			name:       "trusted peer forwards the client",
			trusted:    loopback,
			remoteAddr: "127.0.0.1:51000",
			forwarded:  []string{"198.51.100.1"},
			want:       "198.51.100.1",
		},
		{
			name:       "spoofed entries left of the real client are ignored",
			trusted:    loopback + ",10.0.0.0/8",
			remoteAddr: "127.0.0.1:51000",
			forwarded:  []string{"1.2.3.4, 198.51.100.1, 10.0.0.5"},
			want:       "198.51.100.1",
		},
		{
			name:       "chain split over header lines",
			trusted:    loopback + ",10.0.0.0/8",
			remoteAddr: "127.0.0.1:51000",
			forwarded:  []string{"1.2.3.4, 198.51.100.1", "10.0.0.5"},
			want:       "198.51.100.1",
		},
		{
			name:       "only trusted hops yields the leftmost",
			trusted:    loopback + ",10.0.0.0/8",
			remoteAddr: "127.0.0.1:51000",
			forwarded:  []string{"10.0.0.9, 10.0.0.5"},
			want:       "10.0.0.9",
		},
		{
			name:       "malformed entry stops at the last trusted hop",
			trusted:    loopback + ",10.0.0.0/8",
			remoteAddr: "127.0.0.1:51000",
			forwarded:  []string{"not-an-ip, 10.0.0.5"},
			want:       "10.0.0.5",
		},
		{
			name:       "IPv4-mapped addresses are normalized",
			trusted:    loopback,
			remoteAddr: "[::ffff:127.0.0.1]:51000",
			forwarded:  []string{"::ffff:198.51.100.1"},
			want:       "198.51.100.1",
		},
		{
			name:       "IPv6 loopback peer",
			trusted:    loopback,
			remoteAddr: "[::1]:51000",
			forwarded:  []string{"2001:db8::1"},
			want:       "2001:db8::1",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			proxies := mustTrustedProxies(t, test.trusted)
			request := httptest.NewRequest(http.MethodPost, "/auth/login", nil)
			request.RemoteAddr = test.remoteAddr
			for _, value := range test.forwarded {
				request.Header.Add("X-Forwarded-For", value)
			}

			got, ok := proxies.ClientIP(request)
			if !ok {
				t.Fatal("ClientIP returned !ok")
			}
			if got.String() != test.want {
				t.Fatalf("ClientIP = %s, want %s", got, test.want)
			}
		})
	}
}

func TestTrustedProxiesClientIPRejectsInvalidPeer(t *testing.T) {
	request := httptest.NewRequest(http.MethodPost, "/auth/login", nil)
	request.RemoteAddr = "invalid-address"

	if _, ok := mustTrustedProxies(t, "127.0.0.1").ClientIP(request); ok {
		t.Fatal("ClientIP accepted an invalid peer address")
	}
}

func TestParseTrustedProxiesRejectsInvalidEntries(t *testing.T) {
	for _, value := range []string{"localhost", "10.0.0.0/33", "300.1.1.1", "10.0.0.1, nope"} {
		if _, err := ParseTrustedProxies(value); err == nil {
			t.Errorf("ParseTrustedProxies(%q) succeeded, want error", value)
		}
	}
}

// countingRateLimitStore counts requests per key, like the Redis store.
type countingRateLimitStore struct {
	mu     sync.Mutex
	counts map[string]int64
}

func newCountingRateLimitStore() *countingRateLimitStore {
	return &countingRateLimitStore{counts: map[string]int64{}}
}

func (s *countingRateLimitStore) IncrementWithTTL(_ context.Context, key string, _ time.Duration) (int64, time.Duration, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.counts[key]++
	return s.counts[key], time.Minute, nil
}

func newLoginRequest(email, clientIP string) *http.Request {
	request := newTestRequest(
		http.MethodPost,
		"/auth/login",
		strings.NewReader(fmt.Sprintf(`{"email":%q,"password":"strong-password"}`, email)),
	)
	request.RemoteAddr = "127.0.0.1:51000"
	request.Header.Set("X-Forwarded-For", clientIP)
	return request
}

func TestLoginRateLimitSeparatesClientsBehindTrustedProxy(t *testing.T) {
	service := newMockIdentityService()
	handler := newTestIdentityHandler(service, false)
	handler.SetRateLimitStore(newCountingRateLimitStore())
	handler.SetTrustedProxies(mustTrustedProxies(t, "127.0.0.0/8"))
	routes := handler.Routes()

	// One client uses up its limit through the shared proxy...
	for i := range loginAttemptsPerIP {
		recorder := httptest.NewRecorder()
		routes.ServeHTTP(recorder, newLoginRequest(fmt.Sprintf("user%d@example.com", i), "198.51.100.1"))
		if recorder.Code == http.StatusTooManyRequests {
			t.Fatalf("attempt %d was rate limited too early", i+1)
		}
	}
	recorder := httptest.NewRecorder()
	routes.ServeHTTP(recorder, newLoginRequest("another@example.com", "198.51.100.1"))
	if recorder.Code != http.StatusTooManyRequests {
		t.Fatalf("over-limit status = %d, want %d", recorder.Code, http.StatusTooManyRequests)
	}

	// ...and another client behind the same proxy can still sign in.
	recorder = httptest.NewRecorder()
	routes.ServeHTTP(recorder, newLoginRequest("other@example.com", "198.51.100.2"))
	if recorder.Code == http.StatusTooManyRequests {
		t.Fatal("a different client behind the same proxy was rate limited")
	}
}

func TestLoginRateLimitPerAccountSurvivesChangingIPs(t *testing.T) {
	service := newMockIdentityService()
	handler := newTestIdentityHandler(service, false)
	handler.SetRateLimitStore(newCountingRateLimitStore())
	handler.SetTrustedProxies(mustTrustedProxies(t, "127.0.0.0/8"))
	routes := handler.Routes()

	// Every attempt comes from a new address, as if the client spoofed
	// X-Forwarded-For; the account limit still applies, and the email's
	// case and surrounding spaces do not reset it.
	emails := []string{"victim@example.com", " Victim@Example.com "}
	for i := range loginAttemptsPerAccount {
		recorder := httptest.NewRecorder()
		routes.ServeHTTP(recorder, newLoginRequest(emails[i%2], fmt.Sprintf("198.51.100.%d", i+1)))
		if recorder.Code == http.StatusTooManyRequests {
			t.Fatalf("attempt %d was rate limited too early", i+1)
		}
	}

	recorder := httptest.NewRecorder()
	routes.ServeHTTP(recorder, newLoginRequest("victim@example.com", "203.0.113.99"))
	if recorder.Code != http.StatusTooManyRequests {
		t.Fatalf("over-limit status = %d, want %d", recorder.Code, http.StatusTooManyRequests)
	}
	if recorder.Header().Get("Retry-After") == "" {
		t.Error("over-limit response has no Retry-After header")
	}
	if service.loginCalls != loginAttemptsPerAccount {
		t.Fatalf("login calls = %d, want %d", service.loginCalls, loginAttemptsPerAccount)
	}
}
