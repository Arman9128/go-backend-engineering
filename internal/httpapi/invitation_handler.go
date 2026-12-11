package httpapi

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/Arman9128/go-backend-engineering/internal/identity"
)

// InvitationIdentityService reads and accepts board invitations; the
// identity service implements it.
type InvitationIdentityService interface {
	GetInvitation(ctx context.Context, token string) (identity.Invitation, error)
	AcceptInvitation(ctx context.Context, token, name, password string) (identity.AuthResult, identity.Invitation, error)
}

type invitationDetailsResponse struct {
	Email       string    `json:"email"`
	BoardID     int64     `json:"board_id"`
	BoardName   string    `json:"board_name"`
	Role        string    `json:"role"`
	InviterName string    `json:"inviter_name"`
	ExpiresAt   time.Time `json:"expires_at"`
}

type acceptInvitationRequest struct {
	Name     string `json:"name"`
	Password string `json:"password"`
}

type acceptInvitationResponse struct {
	User      identityUserResponse `json:"user"`
	BoardID   int64                `json:"board_id"`
	ExpiresAt time.Time            `json:"expires_at"`
}

func newInvitationDetailsResponse(invitation identity.Invitation) invitationDetailsResponse {
	return invitationDetailsResponse{
		Email:       invitation.Email,
		BoardID:     invitation.BoardID,
		BoardName:   invitation.BoardName,
		Role:        invitation.Role,
		InviterName: invitation.InviterName,
		ExpiresAt:   invitation.ExpiresAt,
	}
}

// registerInvitationRoutes adds the invitation link's endpoints. They are
// public: the token in the path is the credential. Lookups are rate
// limited like logins, acceptance like registration.
func (h *IdentityHandler) registerInvitationRoutes(mux *http.ServeMux, service InvitationIdentityService) {
	mux.Handle("GET /auth/invitations/{token}", rateLimit(
		h.rateLimitStore, h.proxies, "invitation", loginAttemptsPerIP, loginAttemptWindow,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			invitation, err := service.GetInvitation(r.Context(), r.PathValue("token"))
			if err != nil {
				writeInvitationError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, newInvitationDetailsResponse(invitation))
		}),
	))
	mux.Handle("POST /auth/invitations/{token}/accept", validateOrigin(h.allowedOrigin, rateLimit(
		h.rateLimitStore, h.proxies, "register", 5, time.Hour,
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h.acceptInvitation(w, r, service)
		}),
	)))
}

func (h *IdentityHandler) acceptInvitation(w http.ResponseWriter, r *http.Request, service InvitationIdentityService) {
	var request acceptInvitationRequest
	if !decodeSingleJSON(w, r, &request) {
		return
	}
	result, invitation, err := service.AcceptInvitation(r.Context(), r.PathValue("token"), request.Name, request.Password)
	if err != nil {
		writeInvitationError(w, err)
		return
	}
	h.setSessionCookie(w, result.Token, result.ExpiresAt)
	writeJSON(w, http.StatusCreated, acceptInvitationResponse{
		User:      newIdentityUserResponse(result.User),
		BoardID:   invitation.BoardID,
		ExpiresAt: result.ExpiresAt,
	})
}

func writeInvitationError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, identity.ErrInvitationNotFound):
		writeJSON(w, http.StatusNotFound, errorResponse{
			Error: "this invitation link is invalid, expired or already used",
		})
	case errors.Is(err, identity.ErrEmailAlreadyUsed):
		writeJSON(w, http.StatusConflict, errorResponse{
			Error: "an account with this email already exists: sign in and ask the board owner to add you",
		})
	case errors.Is(err, identity.ErrInvalidRegistration):
		// The detail is the service's own validation message.
		detail := strings.TrimPrefix(err.Error(), identity.ErrInvalidRegistration.Error()+": ")
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: detail})
	case errors.Is(err, identity.ErrBusy):
		writeBusy(w)
	default:
		log.Printf("invitation request failed: %v", err)
		writeJSON(w, http.StatusInternalServerError, errorResponse{Error: "failed to process the invitation"})
	}
}
