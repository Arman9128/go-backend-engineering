package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestValidateOrigin(t *testing.T) {
	tests := []struct {
		name       string
		origin     string
		wantStatus int
	}{
		{
			name:       "allows configured origin",
			origin:     "http://localhost:8080",
			wantStatus: http.StatusNoContent,
		},
		{
			name:       "rejects foreign origin",
			origin:     "https://attacker.example",
			wantStatus: http.StatusForbidden,
		},
		{
			name:       "rejects missing origin",
			origin:     "",
			wantStatus: http.StatusForbidden,
		},
		{
			name:       "rejects null origin",
			origin:     "null",
			wantStatus: http.StatusForbidden,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			nextCalled := false

			next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				nextCalled = true
				w.WriteHeader(http.StatusNoContent)
			})

			handler := validateOrigin("http://localhost:8080", next)
			request := httptest.NewRequest(http.MethodPost, "/auth/logout", nil)

			if test.origin != "" {
				request.Header.Set("Origin", test.origin)
			}

			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, request)

			if recorder.Code != test.wantStatus {
				t.Fatalf("status = %d, want %d", recorder.Code, test.wantStatus)
			}

			if nextCalled != (test.wantStatus == http.StatusNoContent) {
				t.Fatalf("next handler called = %v, want %v",
					nextCalled, test.wantStatus == http.StatusNoContent)
			}
		})
	}
}

func TestValidateOriginWithoutConfiguration(t *testing.T) {
	nextCalled := false

	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		nextCalled = true
	})

	handler := validateOrigin("", next)
	request := httptest.NewRequest(http.MethodPost, "/auth/logout", nil)
	request.Header.Set("Origin", "http://localhost:8080")

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusServiceUnavailable)
	}

	if nextCalled {
		t.Fatal("next handler was called without configured origin")
	}
}

func TestIdentityRoutesRejectInvalidOriginBeforeRateLimit(t *testing.T) {
	service := newMockIdentityService()
	store := &mockRateLimitStore{}

	handler := newTestIdentityHandler(service, false)
	handler.SetRateLimitStore(store)

	request := httptest.NewRequest(
		http.MethodPost,
		"/auth/login",
		nil,
	)
	request.Header.Add("Origin", "http://localhost:8080")
	request.Header.Add("Origin", "https://attacker.example")

	recorder := httptest.NewRecorder()
	handler.Routes().ServeHTTP(recorder, request)

	if recorder.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusForbidden)
	}

	if store.calls != 0 {
		t.Fatalf("rate limit store calls = %d, want 0", store.calls)
	}

	if service.loginCalls != 0 {
		t.Fatalf("login calls = %d, want 0", service.loginCalls)
	}
}
