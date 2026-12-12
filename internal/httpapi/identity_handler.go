package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/Arman9128/go-backend-engineering/internal/identity"
)

const sessionCookieName = "session"

type IdentityService interface {
	Register(ctx context.Context, email, name, password string) (identity.AuthResult, error)
	Login(ctx context.Context, email, password string) (identity.AuthResult, error)
	Authenticate(ctx context.Context, token string) (identity.User, error)
	Logout(ctx context.Context, token string) error
}

type IdentityHandler struct {
	service        IdentityService
	cookieSecure   bool
	rateLimitStore RateLimitStore
	proxies        TrustedProxies
	allowedOrigin  string
	mutations      *userRateLimiter
}

const (
	loginAttemptsPerIP      = 10
	loginAttemptsPerAccount = 10
	loginAttemptWindow      = 15 * time.Minute
)

func NewIdentityHandler(service IdentityService, cookieSecure bool) *IdentityHandler {
	return &IdentityHandler{
		service:      service,
		cookieSecure: cookieSecure,
		mutations:    newUserRateLimiter(DefaultMutationRate, DefaultMutationBurst),
	}
}

// SetMutationRateLimit sets how many changes per second, in bursts of up to
// burst, each authenticated user may make; a rate of 0 removes the limit.
func (h *IdentityHandler) SetMutationRateLimit(rate float64, burst int) {
	if rate <= 0 || burst < 1 {
		h.mutations = nil
		return
	}
	h.mutations = newUserRateLimiter(rate, burst)
}

func (h *IdentityHandler) SetRateLimitStore(store RateLimitStore) {
	h.rateLimitStore = store
}

// SetTrustedProxies sets the proxies whose X-Forwarded-For header is used
// to find the client IP address for rate limiting.
func (h *IdentityHandler) SetTrustedProxies(proxies TrustedProxies) {
	h.proxies = proxies
}

func (h *IdentityHandler) SetAllowedOrigin(origin string) {
	h.allowedOrigin = origin
}

type authRequest struct {
	Email    string `json:"email"`
	Name     string `json:"name,omitempty"`
	Password string `json:"password"`
}

type identityUserResponse struct {
	ID              string     `json:"id"`
	Email           string     `json:"email"`
	Name            string     `json:"name"`
	Role            string     `json:"role"`
	EmailVerifiedAt *time.Time `json:"email_verified_at,omitempty"`
}

type identityAuthResponse struct {
	User      identityUserResponse `json:"user"`
	ExpiresAt time.Time            `json:"expires_at"`
}

func (h *IdentityHandler) Routes() http.Handler {
	mux := http.NewServeMux()

	mux.Handle("POST /auth/register", validateOrigin(h.allowedOrigin, rateLimit(
		h.rateLimitStore,
		h.proxies,
		"register",
		5,
		time.Hour,
		http.HandlerFunc(h.register),
	)))
	mux.Handle("POST /auth/login", validateOrigin(h.allowedOrigin, rateLimit(
		h.rateLimitStore,
		h.proxies,
		"login",
		loginAttemptsPerIP,
		loginAttemptWindow,
		http.HandlerFunc(h.login),
	)))
	mux.HandleFunc("GET /auth/me", h.me)
	mux.Handle("POST /auth/logout", validateOrigin(h.allowedOrigin, http.HandlerFunc(h.logout)))
	if invitationService, ok := h.service.(InvitationIdentityService); ok {
		h.registerInvitationRoutes(mux, invitationService)
	}

	return mux
}

func (h *IdentityHandler) register(w http.ResponseWriter, r *http.Request) {
	var request authRequest
	if !decodeAuthRequest(w, r, &request) {
		return
	}

	result, err := h.service.Register(
		r.Context(),
		request.Email,
		request.Name,
		request.Password,
	)
	if err != nil {
		switch {
		case errors.Is(err, identity.ErrEmailAlreadyUsed):
			writeJSON(w, http.StatusConflict, errorResponse{
				Error: "email already registered",
			})
		case errors.Is(err, identity.ErrInvalidRegistration):
			writeJSON(w, http.StatusBadRequest, errorResponse{
				Error: "invalid registration data",
			})
		case errors.Is(err, identity.ErrBusy):
			writeBusy(w)
		default:
			writeJSON(w, http.StatusInternalServerError, errorResponse{
				Error: "failed to register user",
			})
		}
		return
	}
	h.setSessionCookie(w, result.Token, result.ExpiresAt)

	writeJSON(w, http.StatusCreated, identityAuthResponse{
		User:      newIdentityUserResponse(result.User),
		ExpiresAt: result.ExpiresAt,
	})
}

// writeBusy answers a request that found no turn to hash its password.
func writeBusy(w http.ResponseWriter) {
	w.Header().Set("Retry-After", "2")
	writeJSON(w, http.StatusServiceUnavailable, errorResponse{
		Error: "too many sign-ins at once, try again in a few seconds",
	})
}

func (h *IdentityHandler) login(w http.ResponseWriter, r *http.Request) {
	var request authRequest
	if !decodeAuthRequest(w, r, &request) {
		return
	}

	// Limit attempts per account as well as per IP address, so changing or
	// spoofing the client address does not allow guessing one account's
	// password faster.
	account := strings.ToLower(strings.TrimSpace(request.Email))
	if !allowRequest(w, r, h.rateLimitStore, rateLimitKey("login-account", account),
		loginAttemptsPerAccount, loginAttemptWindow) {
		return
	}

	result, err := h.service.Login(
		r.Context(),
		request.Email,
		request.Password,
	)
	if err != nil {
		switch {
		case errors.Is(err, identity.ErrInvalidCredentials):
			writeJSON(w, http.StatusUnauthorized, errorResponse{
				Error: "invalid email or password",
			})
		case errors.Is(err, identity.ErrBusy):
			writeBusy(w)
		default:
			writeJSON(w, http.StatusInternalServerError, errorResponse{
				Error: "failed to log in",
			})
		}
		return
	}

	h.setSessionCookie(w, result.Token, result.ExpiresAt)

	writeJSON(w, http.StatusOK, identityAuthResponse{
		User:      newIdentityUserResponse(result.User),
		ExpiresAt: result.ExpiresAt,
	})
}

func (h *IdentityHandler) me(w http.ResponseWriter, r *http.Request) {
	user, ok := h.sessionUser(w, r)
	if !ok {
		return
	}

	writeJSON(w, http.StatusOK, newIdentityUserResponse(user))
}

func (h *IdentityHandler) logout(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie(sessionCookieName)
	if err == nil {
		if err := h.service.Logout(r.Context(), cookie.Value); err != nil &&
			!errors.Is(err, identity.ErrInvalidSession) {
			writeJSON(w, http.StatusInternalServerError, errorResponse{
				Error: "failed to log out",
			})
			return
		}
	}

	h.clearSessionCookie(w)
	w.WriteHeader(http.StatusNoContent)
}

func (h *IdentityHandler) setSessionCookie(
	w http.ResponseWriter,
	token string,
	expiresAt time.Time,
) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/",
		Expires:  expiresAt,
		MaxAge:   int(time.Until(expiresAt).Seconds()),
		HttpOnly: true,
		Secure:   h.cookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
}

func (h *IdentityHandler) clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		Expires:  time.Unix(1, 0),
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   h.cookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
}

func decodeAuthRequest(w http.ResponseWriter, r *http.Request, destination *authRequest) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodyBytes)

	decoder := json.NewDecoder(r.Body)

	var raw json.RawMessage
	if err := decoder.Decode(&raw); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{
			Error: "invalid JSON request body",
		})
		return false
	}

	if len(raw) == 0 || raw[0] != '{' {
		writeJSON(w, http.StatusBadRequest, errorResponse{
			Error: "request body must be a JSON object",
		})
		return false
	}

	objectDecoder := json.NewDecoder(bytes.NewReader(raw))
	objectDecoder.DisallowUnknownFields()

	if err := objectDecoder.Decode(destination); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{
			Error: "invalid JSON request body",
		})
		return false
	}

	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		writeJSON(w, http.StatusBadRequest, errorResponse{
			Error: "request body must contain a single JSON object",
		})
		return false
	}

	return true
}

func newIdentityUserResponse(user identity.User) identityUserResponse {
	return identityUserResponse{
		ID:              user.ID.String(),
		Email:           user.Email,
		Name:            user.Name,
		Role:            user.Role,
		EmailVerifiedAt: user.EmailVerifiedAt,
	}
}
