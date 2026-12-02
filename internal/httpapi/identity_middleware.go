package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/Arman9128/go-backend-engineering/internal/identity"
)

type identityContextKey struct{}

func AuthenticatedUser(ctx context.Context) (identity.User, bool) {
	user, ok := ctx.Value(identityContextKey{}).(identity.User)
	return user, ok
}

func (h *IdentityHandler) RequireAuthentication(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(sessionCookieName)
		if err != nil {
			writeJSON(w, http.StatusUnauthorized, errorResponse{
				Error: "authentication required",
			})
			return
		}

		user, err := h.service.Authenticate(r.Context(), cookie.Value)
		if err != nil {
			if errors.Is(err, identity.ErrInvalidSession) {
				h.clearSessionCookie(w)
				writeJSON(w, http.StatusUnauthorized, errorResponse{
					Error: "invalid or expired session",
				})
				return
			}

			writeJSON(w, http.StatusInternalServerError, errorResponse{
				Error: "failed to authenticate",
			})
			return
		}

		ctx := context.WithValue(r.Context(), identityContextKey{}, user)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
